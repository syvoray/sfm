// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import Cocoa
import FlutterMacOS

/// The macOS side of com.syvoray.sfm/native: the microphone and Finder for Dart, and for the
/// native side the files dropped on the window and the commands of the File menu.
final class NativeBridge: NSObject {
  private let channel: FlutterMethodChannel
  private let menu = AppMenu()
  private var launched: NSObjectProtocol?

  init(messenger: FlutterBinaryMessenger, window: DropWindow) {
    channel = FlutterMethodChannel(name: "com.syvoray.sfm/native", binaryMessenger: messenger)
    super.init()
    channel.setMethodCallHandler { [weak self] call, result in
      self?.handle(call, result: result)
    }
    window.acceptFileDrops { [weak self] paths in
      self?.channel.invokeMethod("filesDropped", arguments: ["paths": paths])
    }
    menu.onCommand = { [weak self] command in
      self?.channel.invokeMethod("menuCommand", arguments: ["command": command])
    }
    // The window may come before MainMenu.xib: install now if the menu is there, and again once
    // the app has launched (install adds the File menu once).
    if let mainMenu = NSApp.mainMenu {
      menu.install(into: mainMenu)
    }
    launched = NotificationCenter.default.addObserver(
      forName: NSApplication.didFinishLaunchingNotification, object: nil, queue: .main
    ) { [weak self] _ in
      guard let self, let mainMenu = NSApp.mainMenu else { return }
      self.menu.install(into: mainMenu)
    }
  }

  deinit {
    if let launched {
      NotificationCenter.default.removeObserver(launched)
    }
  }

  private func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "requestMicrophone":
      SystemAccess.requestMicrophone { result($0) }
    case "reveal":
      guard let path = (call.arguments as? [String: Any])?["path"] as? String else {
        result(FlutterError(code: "bad_arguments", message: "reveal needs a path", details: nil))
        return
      }
      result(SystemAccess.reveal(path: path))
    default:
      result(FlutterMethodNotImplemented)
    }
  }
}
