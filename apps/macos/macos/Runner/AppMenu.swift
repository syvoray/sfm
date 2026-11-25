// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import Cocoa

/// The File menu: Upload Files (Cmd+O) and Upload Folder (Shift+Cmd+O), which go to Dart as
/// commands, and Close Window (Cmd+W), which goes up the responder chain.
final class AppMenu: NSObject {
  static let uploadFiles = "upload_files"
  static let uploadFolder = "upload_folder"
  static let identifier = NSUserInterfaceItemIdentifier("com.syvoray.sfm.menu.file")

  var onCommand: ((String) -> Void)?

  /// Inserts the File menu right after the application menu, once.
  func install(into mainMenu: NSMenu) {
    guard !mainMenu.items.contains(where: { $0.identifier == AppMenu.identifier }) else { return }
    let menu = NSMenu(title: NSLocalizedString("menu.file", comment: "The File menu"))
    menu.addItem(item(AppMenu.uploadFiles, title: "menu.upload_files", modifiers: [.command]))
    menu.addItem(
      item(AppMenu.uploadFolder, title: "menu.upload_folder", modifiers: [.command, .shift]))
    menu.addItem(.separator())
    // No target: the key window closes, wherever the responder chain finds it.
    menu.addItem(
      NSMenuItem(
        title: NSLocalizedString("menu.close_window", comment: "File menu entry"),
        action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w"))
    let holder = NSMenuItem(title: menu.title, action: nil, keyEquivalent: "")
    holder.identifier = AppMenu.identifier
    holder.submenu = menu
    mainMenu.insertItem(holder, at: min(1, mainMenu.numberOfItems))
  }

  private func item(_ command: String, title key: String, modifiers: NSEvent.ModifierFlags)
    -> NSMenuItem
  {
    let item = NSMenuItem(
      title: NSLocalizedString(key, comment: "File menu entry"), action: #selector(choose(_:)),
      keyEquivalent: "o")
    item.keyEquivalentModifierMask = modifiers
    item.target = self
    item.representedObject = command
    return item
  }

  @objc private func choose(_ sender: NSMenuItem) {
    if let command = sender.representedObject as? String {
      onCommand?(command)
    }
  }
}
