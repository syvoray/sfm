// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
import Cocoa
import FlutterMacOS

class MainFlutterWindow: DropWindow {
  static let frameName = "SfmMainWindow"
  private var bridge: NativeBridge?

  override func awakeFromNib() {
    let flutterViewController = FlutterViewController()
    let windowFrame = self.frame
    self.contentViewController = flutterViewController
    self.setFrame(windowFrame, display: true)
    minSize = NSSize(width: 480, height: 360)
    // Restore the size and position of the previous run, then keep saving them.
    _ = setFrameUsingName(MainFlutterWindow.frameName)
    _ = setFrameAutosaveName(MainFlutterWindow.frameName)

    RegisterGeneratedPlugins(registry: flutterViewController)
    bridge = NativeBridge(messenger: flutterViewController.engine.binaryMessenger, window: self)

    super.awakeFromNib()
  }
}
