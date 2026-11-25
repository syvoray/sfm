// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import Cocoa

/// A window that accepts files and folders dragged from Finder. The window itself is the
/// drag destination, so no view is laid over Flutter and every click still reaches it.
class DropWindow: NSWindow, NSDraggingDestination {
  private var onDrop: (([String]) -> Void)?

  /// Starts accepting file drops; `handler` receives absolute paths.
  func acceptFileDrops(_ handler: @escaping ([String]) -> Void) {
    onDrop = handler
    registerForDraggedTypes([.fileURL])
  }

  func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation {
    return DropWindow.filePaths(on: sender.draggingPasteboard).isEmpty ? [] : .copy
  }

  func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
    let paths = DropWindow.filePaths(on: sender.draggingPasteboard)
    guard !paths.isEmpty, let onDrop = onDrop else { return false }
    onDrop(paths)
    return true
  }

  static func filePaths(on pasteboard: NSPasteboard) -> [String] {
    let options: [NSPasteboard.ReadingOptionKey: Any] = [.urlReadingFileURLsOnly: true]
    let urls = pasteboard.readObjects(forClasses: [NSURL.self], options: options) as? [URL] ?? []
    return urls.map { $0.path }
  }
}
