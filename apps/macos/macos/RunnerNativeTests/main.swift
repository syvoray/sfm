// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
//
// Command-line tests for the Flutter-free native files. Run with macos/tool/test-native.sh.

import Cocoa

// NSMenu and NSWindow need the application object.
_ = NSApplication.shared

var failures = 0

func expect(_ condition: @autoclosure () -> Bool, _ message: String, line: Int = #line) {
  if !condition() {
    failures += 1
    print("FAIL line \(line): \(message)")
  }
}

/// The parts of a drag that DropWindow reads; everything else is inert.
final class FakeDrag: NSObject, NSDraggingInfo {
  let draggingPasteboard: NSPasteboard
  init(_ pasteboard: NSPasteboard) { draggingPasteboard = pasteboard }
  var draggingDestinationWindow: NSWindow? { nil }
  var draggingSourceOperationMask: NSDragOperation { .copy }
  var draggingLocation: NSPoint { .zero }
  var draggedImageLocation: NSPoint { .zero }
  var draggedImage: NSImage? { nil }
  var draggingSource: Any? { nil }
  var draggingSequenceNumber: Int { 1 }
  func slideDraggedImage(to screenPoint: NSPoint) {}
  var draggingFormation: NSDraggingFormation = .default
  var animatesToDestination = false
  var numberOfValidItemsForDrop = 0
  func enumerateDraggingItems(
    options enumOpts: NSDraggingItemEnumerationOptions = [], for view: NSView?,
    classes classArray: [AnyClass], searchOptions: [NSPasteboard.ReadingOptionKey: Any] = [:],
    using block: (NSDraggingItem, Int, UnsafeMutablePointer<ObjCBool>) -> Void
  ) {}
  var springLoadingHighlight: NSSpringLoadingHighlight { .none }
  func resetSpringLoading() {}
}

/// Calls the drag methods through the Objective-C runtime, as AppKit does, so the test
/// fails if they are not exposed to it.
func objcDraggingEntered(_ window: NSWindow, _ info: NSDraggingInfo) -> NSDragOperation {
  typealias Entered = @convention(c) (AnyObject, Selector, NSDraggingInfo) -> UInt
  let selector = #selector(NSDraggingDestination.draggingEntered(_:))
  let call = unsafeBitCast(window.method(for: selector), to: Entered.self)
  return NSDragOperation(rawValue: call(window, selector, info))
}

func objcPerformDrag(_ window: NSWindow, _ info: NSDraggingInfo) -> Bool {
  typealias Perform = @convention(c) (AnyObject, Selector, NSDraggingInfo) -> Bool
  let selector = #selector(NSDraggingDestination.performDragOperation(_:))
  let call = unsafeBitCast(window.method(for: selector), to: Perform.self)
  return call(window, selector, info)
}

func pasteboard(_ objects: [NSPasteboardWriting]) -> NSPasteboard {
  let board = NSPasteboard(name: NSPasteboard.Name("sfm-test-\(UUID().uuidString)"))
  board.clearContents()
  _ = board.writeObjects(objects)
  return board
}

func testFileMenuIsInsertedAfterTheApplicationMenu() {
  let main = NSMenu(title: "Main Menu")
  main.addItem(NSMenuItem(title: "SFM", action: nil, keyEquivalent: ""))
  main.addItem(NSMenuItem(title: "Edit", action: nil, keyEquivalent: ""))

  let menu = AppMenu()
  var received: [String] = []
  menu.onCommand = { received.append($0) }
  menu.install(into: main)
  menu.install(into: main)  // a second call must not add a second File menu

  expect(main.numberOfItems == 3, "three top-level menus, got \(main.numberOfItems)")
  guard let file = main.item(at: 1)?.submenu else {
    expect(false, "the File menu must be at index 1")
    return
  }
  expect(file.numberOfItems == 4, "File has 4 entries, got \(file.numberOfItems)")
  let files = file.item(at: 0)!
  expect(
    files.keyEquivalent == "o" && files.keyEquivalentModifierMask == [.command],
    "Upload Files is Cmd+O")
  let folder = file.item(at: 1)!
  expect(
    folder.keyEquivalent == "o" && folder.keyEquivalentModifierMask == [.command, .shift],
    "Upload Folder is Shift+Cmd+O")
  expect(file.item(at: 2)!.isSeparatorItem, "separator before Close Window")
  expect(file.item(at: 3)!.keyEquivalent == "w", "Close Window is Cmd+W")

  file.performActionForItem(at: 0)
  file.performActionForItem(at: 1)
  expect(received == [AppMenu.uploadFiles, AppMenu.uploadFolder], "commands = \(received)")
}

func testWindowAcceptsFilesAndFolders() {
  let window = DropWindow(
    contentRect: NSRect(x: 0, y: 0, width: 200, height: 200), styleMask: [.titled],
    backing: .buffered, defer: true)
  var dropped: [[String]] = []
  window.acceptFileDrops { dropped.append($0) }

  let board = pasteboard([
    URL(fileURLWithPath: "/tmp/some folder", isDirectory: true) as NSURL,
    URL(fileURLWithPath: "/tmp/a.txt") as NSURL,
    URL(string: "https://example.org/x")! as NSURL,
  ])
  defer { board.releaseGlobally() }
  expect(objcDraggingEntered(window, FakeDrag(board)) == .copy, "a file drag is accepted as a copy")
  expect(objcPerformDrag(window, FakeDrag(board)), "the drop is performed")
  expect(dropped == [["/tmp/some folder", "/tmp/a.txt"]], "dropped = \(dropped)")
}

func testWindowRefusesText() {
  let window = DropWindow(
    contentRect: NSRect(x: 0, y: 0, width: 200, height: 200), styleMask: [.titled],
    backing: .buffered, defer: true)
  var dropped = 0
  window.acceptFileDrops { _ in dropped += 1 }
  let board = NSPasteboard(name: NSPasteboard.Name("sfm-test-\(UUID().uuidString)"))
  defer { board.releaseGlobally() }
  board.clearContents()
  board.setString("just text", forType: .string)
  expect(objcDraggingEntered(window, FakeDrag(board)) == [], "text is not accepted")
  expect(!objcPerformDrag(window, FakeDrag(board)), "text drop is refused")
  expect(dropped == 0, "handler not called")
}

func testRevealRefusesMissingFile() {
  expect(
    !SystemAccess.reveal(path: "/nonexistent/\(UUID().uuidString)"),
    "missing file must answer false")
}

testFileMenuIsInsertedAfterTheApplicationMenu()
testWindowAcceptsFilesAndFolders()
testWindowRefusesText()
testRevealRefusesMissingFile()

if failures > 0 {
  print("FAILED: \(failures) expectation(s)")
  exit(1)
}
print("PASS")
