// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
//
// The inbox the share extension writes and the app drains, in the app group's container. Only
// Foundation and UniformTypeIdentifiers: it compiles into the app, into the extension and into a
// command-line test.

import Foundation
import UniformTypeIdentifiers

/// What the extension takes from one item provider.
enum ShareSource: Equatable {
  /// A web link, kept as its text, or a file URL alone, whose file is copied.
  case url
  /// A text snippet.
  case text
  /// The provider's file of this type.
  case file(type: String)
}

/// What manifest.json of a batch holds.
struct ShareBatch: Codable, Equatable {
  struct Item: Codable, Equatable {
    var kind: String  // "file" or "text"
    var file: String?  // path of the staged file inside the batch directory: <index>/<name>
    var name: String?  // name to show and to upload with
    var mime: String?
    var text: String?
  }

  var id: String
  var createdAt: Date
  var items: [Item]
}

/// Batches of shared items, one directory each: <root>/<id>/ holds the copied files, each in a
/// folder named after its position (<root>/<id>/<index>/<name>), and, once committed,
/// manifest.json; a drained batch's manifest becomes delivered.json.
final class ShareInbox {
  static let appGroup = "group.com.syvoray.sfm"
  static let retention: TimeInterval = 7 * 24 * 3600
  /// The longest file name of APFS, in UTF-8 bytes.
  static let maxNameBytes = 255

  private static let manifest = "manifest.json"
  private static let delivered = "delivered.json"

  let root: URL

  init(root: URL) {
    self.root = root
  }

  /// <app group container>/ShareInbox; nil when the app group entitlement is missing.
  static func shared() -> ShareInbox? {
    guard
      let container = FileManager.default.containerURL(
        forSecurityApplicationGroupIdentifier: appGroup)
    else { return nil }
    return ShareInbox(root: container.appendingPathComponent("ShareInbox", isDirectory: true))
  }

  func newBatch() throws -> BatchWriter {
    let id = UUID().uuidString.lowercased()
    let directory = root.appendingPathComponent(id, isDirectory: true)
    try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
    return BatchWriter(id: id, directory: directory)
  }

  /// Committed, undelivered batches, oldest first, in the channel format; marks them delivered.
  func drain() -> [[String: Any]] {
    let files = FileManager.default
    var batches: [(batch: ShareBatch, directory: URL)] = []
    for id in (try? files.contentsOfDirectory(atPath: root.path)) ?? [] {
      // Built from root: the enumerator would resolve /var to /private/var.
      let directory = root.appendingPathComponent(id, isDirectory: true)
      let manifest = directory.appendingPathComponent(Self.manifest)
      guard let data = try? Data(contentsOf: manifest),
        let batch = try? Self.decoder.decode(ShareBatch.self, from: data)
      else { continue }
      batches.append((batch, directory))
    }
    batches.sort { $0.batch.createdAt < $1.batch.createdAt }

    var drained: [[String: Any]] = []
    for (batch, directory) in batches {
      // A batch whose manifest cannot be renamed is handed over anyway, and again on the next
      // drain: the Dart side drops a batch id it has seen, while a stuck batch would be lost.
      try? files.moveItem(
        at: directory.appendingPathComponent(Self.manifest),
        to: directory.appendingPathComponent(Self.delivered))
      let items = batch.items.compactMap { Self.channelItem($0, in: directory) }
      if !items.isEmpty {
        drained.append(["id": batch.id, "items": items])
      }
    }
    return drained
  }

  /// Deletes batch directories older than the retention, delivered or not.
  func sweep(now: Date = Date()) {
    let files = FileManager.default
    for id in (try? files.contentsOfDirectory(atPath: root.path)) ?? [] {
      let directory = root.appendingPathComponent(id, isDirectory: true)
      guard let created = (try? files.attributesOfItem(atPath: directory.path))?[.creationDate]
        as? Date,
        now.timeIntervalSince(created) > Self.retention
      else { continue }
      try? files.removeItem(at: directory)
    }
  }

  /// A name that stays inside its folder: /, : and NUL become _, spaces around it go, an empty
  /// name, . or .. becomes file, and a name over 255 UTF-8 bytes is cut at a whole character,
  /// keeping a short extension.
  static func sanitize(_ name: String) -> String {
    let replaced = name.replacingOccurrences(of: "/", with: "_")
      .replacingOccurrences(of: ":", with: "_")
      .replacingOccurrences(of: "\0", with: "_")
      .trimmingCharacters(in: .whitespacesAndNewlines)
    if ["", ".", ".."].contains(replaced) {
      return "file"
    }
    guard replaced.utf8.count > maxNameBytes else { return replaced }
    let pathExtension = (replaced as NSString).pathExtension
    let suffix = !pathExtension.isEmpty && pathExtension.count < 16 ? "." + pathExtension : ""
    var budget = maxNameBytes - suffix.utf8.count
    var cut = ""
    for character in replaced.dropLast(suffix.count) {
      let bytes = String(character).utf8.count
      if bytes > budget {
        break
      }
      cut.append(character)
      budget -= bytes
    }
    return cut + suffix
  }

  /// What to take from a provider with these types (best first) and this suggested name. A file
  /// first: a document with a name, even a text one (.txt, .md, .csv, source code), is the file
  /// it is, and a file URL is the file it points to, never the URL's text. A link stays a link,
  /// and a text without a name is a snippet. Nil when there is nothing to take.
  static func source(types: [String], suggestedName: String?) -> ShareSource? {
    func conforms(_ identifier: String, to type: UTType) -> Bool {
      UTType(identifier)?.conforms(to: type) ?? false
    }
    let file = types.first { !conforms($0, to: .url) }
    if let file, types.contains(where: { conforms($0, to: .fileURL) }) {
      return .file(type: file)
    }
    if types.contains(where: { conforms($0, to: .url) }) {
      return .url
    }
    if let file, let suggestedName, !suggestedName.isEmpty {
      return .file(type: file)
    }
    if types.contains(where: { conforms($0, to: .plainText) }) {
      return .text
    }
    return file.map { .file(type: $0) }
  }

  /// One item in the channel format; nil for a file that is no longer there.
  private static func channelItem(_ item: ShareBatch.Item, in directory: URL) -> [String: Any]? {
    switch item.kind {
    case "text":
      guard let text = item.text, !text.isEmpty else { return nil }
      return ["kind": "text", "text": text]
    case "file":
      guard let file = item.file else { return nil }
      let path = directory.appendingPathComponent(file).path
      guard let attributes = try? FileManager.default.attributesOfItem(atPath: path) else {
        return nil
      }
      let size = (attributes[.size] as? NSNumber)?.int64Value ?? 0
      let modified = (attributes[.modificationDate] as? Date) ?? Date()
      return [
        "kind": "file",
        "path": path,
        "name": item.name ?? file,
        "mime": item.mime ?? "",
        "size": size,
        "modified_ms": Int64((modified.timeIntervalSince1970 * 1000).rounded()),
      ]
    default:
      return nil
    }
  }

  fileprivate static let encoder: JSONEncoder = {
    let encoder = JSONEncoder()
    encoder.dateEncodingStrategy = .millisecondsSince1970
    return encoder
  }()

  private static let decoder: JSONDecoder = {
    let decoder = JSONDecoder()
    decoder.dateDecodingStrategy = .millisecondsSince1970
    return decoder
  }()

  /// Fills one batch directory; nothing of it is visible to drain() before commit(). Safe to use
  /// from any thread: the item list is guarded by a lock (the extension adds files from the item
  /// providers' completion handlers).
  final class BatchWriter: @unchecked Sendable {
    let id: String
    let directory: URL
    private let lock = NSLock()
    private var items: [ShareBatch.Item] = []

    var isEmpty: Bool {
      lock.lock()
      defer { lock.unlock() }
      return items.isEmpty
    }

    fileprivate init(id: String, directory: URL) {
      self.id = id
      self.directory = directory
    }

    /// Copies the file now: the provider's temporary file is gone when its completion handler
    /// returns. Each file has a folder named after its position, so equal names do not collide
    /// and the longest name still fits.
    func addFile(copying source: URL, name: String?, mime: String?) throws {
      lock.lock()
      defer { lock.unlock() }
      let shown = ShareInbox.sanitize(name ?? source.lastPathComponent)
      let index = String(items.count)
      let folder = directory.appendingPathComponent(index, isDirectory: true)
      do {
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        try FileManager.default.copyItem(at: source, to: folder.appendingPathComponent(shown))
      } catch {
        try? FileManager.default.removeItem(at: folder)
        throw error
      }
      items.append(
        ShareBatch.Item(kind: "file", file: "\(index)/\(shown)", name: shown, mime: mime))
    }

    /// Empty text adds nothing.
    func addText(_ text: String) {
      guard !text.isEmpty else { return }
      lock.lock()
      defer { lock.unlock() }
      items.append(ShareBatch.Item(kind: "text", text: text))
    }

    /// Writes manifest.json last and atomically; only then can drain() see the batch.
    func commit(now: Date = Date()) throws {
      lock.lock()
      defer { lock.unlock() }
      let batch = ShareBatch(id: id, createdAt: now, items: items)
      try ShareInbox.encoder.encode(batch).write(
        to: directory.appendingPathComponent(ShareInbox.manifest), options: .atomic)
    }
  }
}
