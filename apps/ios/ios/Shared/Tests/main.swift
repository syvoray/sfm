// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
//
// Command-line tests for ShareInbox.swift. Run with ios/tool/test-share-inbox.sh.

import Foundation

var failures = 0

func expect(_ condition: @autoclosure () -> Bool, _ message: String, line: Int = #line) {
  if !condition() {
    failures += 1
    print("FAIL line \(line): \(message)")
  }
}

func temporaryInbox() -> ShareInbox {
  let root = FileManager.default.temporaryDirectory
    .appendingPathComponent("share-inbox-test-\(UUID().uuidString)", isDirectory: true)
  try! FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
  return ShareInbox(root: root)
}

func sourceFile(_ name: String, _ content: String) -> URL {
  let directory = FileManager.default.temporaryDirectory
    .appendingPathComponent("share-source-\(UUID().uuidString)", isDirectory: true)
  try! FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
  let url = directory.appendingPathComponent(name)
  try! content.data(using: .utf8)!.write(to: url)
  return url
}

func items(_ batch: [String: Any]) -> [[String: Any]] { batch["items"] as! [[String: Any]] }

func testCommitThenDrainReturnsFilesAndText() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  try! writer.addFile(
    copying: sourceFile("report.pdf", "12345"), name: nil, mime: "application/pdf")
  writer.addText("see page 3")
  try! writer.commit()

  let drained = inbox.drain()
  expect(drained.count == 1, "one batch, got \(drained.count)")
  guard let batch = drained.first else { return }
  expect(batch["id"] as? String == writer.id, "batch id")
  let got = items(batch)
  expect(got.count == 2, "two items, got \(got.count)")
  expect(got[0]["kind"] as? String == "file", "first item is the file")
  expect(got[0]["name"] as? String == "report.pdf", "name = \(String(describing: got[0]["name"]))")
  expect(got[0]["mime"] as? String == "application/pdf", "mime")
  expect((got[0]["size"] as? Int64) == 5, "size = \(String(describing: got[0]["size"]))")
  expect((got[0]["modified_ms"] as? Int64 ?? 0) > 0, "modified_ms is set")
  let path = got[0]["path"] as? String ?? ""
  expect(path.hasPrefix(inbox.root.path), "path is inside the inbox: \(path)")
  expect((try? String(contentsOfFile: path, encoding: .utf8)) == "12345", "staged content")
  expect(
    got[1]["kind"] as? String == "text" && got[1]["text"] as? String == "see page 3", "text item")
}

func testDrainDeliversEachBatchOnce() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  writer.addText("hello")
  try! writer.commit()
  expect(inbox.drain().count == 1, "first drain delivers the batch")
  expect(inbox.drain().isEmpty, "second drain must be empty")
}

func testUncommittedBatchIsInvisible() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  try! writer.addFile(copying: sourceFile("a.txt", "a"), name: nil, mime: nil)
  expect(inbox.drain().isEmpty, "a batch without a manifest must not be delivered")
  try! writer.commit()
  expect(inbox.drain().count == 1, "it is delivered once committed")
}

func testSameNameTwiceKeepsBothFiles() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  try! writer.addFile(copying: sourceFile("IMG_0001.JPG", "first"), name: nil, mime: "image/jpeg")
  try! writer.addFile(copying: sourceFile("IMG_0001.JPG", "second!"), name: nil, mime: "image/jpeg")
  try! writer.commit()
  let got = items(inbox.drain()[0])
  expect(got.count == 2, "both files are kept")
  expect(
    got[0]["name"] as? String == "IMG_0001.JPG" && got[1]["name"] as? String == "IMG_0001.JPG",
    "names are preserved")
  expect(got[0]["path"] as? String != got[1]["path"] as? String, "staged paths differ")
  expect((got[1]["size"] as? Int64) == 7, "second file content is its own")
}

func testNameWithSeparatorsIsSanitized() {
  expect(ShareInbox.sanitize("a/b:c.txt") == "a_b_c.txt", "separators become underscores")
  expect(ShareInbox.sanitize("a\0b") == "a_b", "NUL becomes an underscore")
  expect(ShareInbox.sanitize("  ") == "file", "blank becomes file")
  expect(ShareInbox.sanitize(".") == "file", "dot becomes file")
  expect(ShareInbox.sanitize("..") == "file", "dot-dot becomes file")
}

func testLongNamesAreCutAtWholeCharacters() {
  // 2 bytes per letter: under 255 bytes, keeping the extension.
  let cut = ShareInbox.sanitize(String(repeating: "\u{e9}", count: 200) + ".pdf")
  expect(cut.utf8.count <= 255 && cut.utf8.count >= 253, "cut to \(cut.utf8.count) bytes")
  expect(cut.hasSuffix(".pdf") && cut.hasPrefix("\u{e9}\u{e9}"), "extension kept: \(cut)")
  // 4 bytes per character: never half of one.
  let emoji = ShareInbox.sanitize(String(repeating: "\u{1F600}", count: 100))
  expect(emoji == String(repeating: "\u{1F600}", count: 63), "whole characters, \(emoji.count)")
  // A long tail after the last dot is no extension.
  expect(ShareInbox.sanitize("a." + String(repeating: "b", count: 300)).utf8.count == 255, "tail")
}

func testLongestNameKeepsItsNameInAFolderOfItsOwn() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  let longest = String(repeating: "n", count: 251) + ".pdf"
  try! writer.addFile(copying: sourceFile("a.pdf", "pdf"), name: longest, mime: "application/pdf")
  try! writer.commit()
  let got = items(inbox.drain()[0])
  expect(got.count == 1, "the file is kept, got \(got.count) items")
  guard let path = got.first?["path"] as? String else { return }
  let url = URL(fileURLWithPath: path)
  expect(url.lastPathComponent == longest, "staged under its own name")
  expect(url.deletingLastPathComponent().lastPathComponent == "0", "in the folder of its position")
  expect(got[0]["name"] as? String == longest, "name")
}

func testAFileThatCannotBeCopiedLeavesNothing() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  let missing = FileManager.default.temporaryDirectory.appendingPathComponent("missing-\(UUID())")
  expect((try? writer.addFile(copying: missing, name: "a.txt", mime: nil)) == nil, "it throws")
  expect(writer.isEmpty, "no item")
  let left = (try? FileManager.default.contentsOfDirectory(atPath: writer.directory.path)) ?? []
  expect(left.isEmpty, "no folder left: \(left)")
}

func testWhatIsTakenFromAProvider() {
  let cases: [([String], String?, ShareSource?)] = [
    // A document is its file, even a text one; a text without a name is a snippet.
    (["public.plain-text"], "notes.txt", .file(type: "public.plain-text")),
    (["public.swift-source"], "main.swift", .file(type: "public.swift-source")),
    (["public.delimited-values-text"], "a.csv", .file(type: "public.delimited-values-text")),
    (["public.plain-text"], nil, .text),
    (["public.utf8-plain-text"], "", .text),
    // A file URL is the file it points to: a better representation when there is one.
    (["public.file-url", "public.jpeg"], "IMG_0001", .file(type: "public.jpeg")),
    (["public.file-url"], "a.md", .url),
    // A link stays a link, even with a name.
    (["public.url"], "A page", .url),
    (["public.url", "public.plain-text"], nil, .url),
    (["public.url", "public.plain-text"], "A page", .url),
    (["public.jpeg"], nil, .file(type: "public.jpeg")),
    ([], nil, nil),
  ]
  for (types, name, expected) in cases {
    let got = ShareInbox.source(types: types, suggestedName: name)
    expect(got == expected, "\(types) named \(name ?? "nil"): \(String(describing: got))")
  }
}

func testOldestBatchComesFirst() {
  let inbox = temporaryInbox()
  let newer = try! inbox.newBatch()
  newer.addText("newer")
  try! newer.commit(now: Date(timeIntervalSince1970: 2_000))
  let older = try! inbox.newBatch()
  older.addText("older")
  try! older.commit(now: Date(timeIntervalSince1970: 1_000))
  let drained = inbox.drain()
  expect(drained.count == 2, "two batches")
  expect(items(drained[0])[0]["text"] as? String == "older", "oldest first")
}

func testSweepRemovesOnlyExpiredBatches() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  writer.addText("x")
  try! writer.commit()
  _ = inbox.drain()
  inbox.sweep(now: Date().addingTimeInterval(6 * 24 * 3600))
  expect(FileManager.default.fileExists(atPath: writer.directory.path), "kept before 7 days")
  inbox.sweep(now: Date().addingTimeInterval(8 * 24 * 3600))
  expect(!FileManager.default.fileExists(atPath: writer.directory.path), "removed after 7 days")
}

func testEmptyTextIsIgnored() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  writer.addText("")
  expect(writer.isEmpty, "empty text adds no item")
  try! writer.commit()
  expect(inbox.drain().isEmpty, "a batch without items is not delivered")
}

testCommitThenDrainReturnsFilesAndText()
testDrainDeliversEachBatchOnce()
testUncommittedBatchIsInvisible()
testSameNameTwiceKeepsBothFiles()
testNameWithSeparatorsIsSanitized()
testLongNamesAreCutAtWholeCharacters()
testLongestNameKeepsItsNameInAFolderOfItsOwn()
testAFileThatCannotBeCopiedLeavesNothing()
testWhatIsTakenFromAProvider()
testOldestBatchComesFirst()
testSweepRemovesOnlyExpiredBatches()
testEmptyTextIsIgnored()

if failures > 0 {
  print("FAILED: \(failures) expectation(s)")
  exit(1)
}
print("PASS")
