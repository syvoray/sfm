// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import AVFoundation
import Flutter
import UIKit

/// The iOS side of com.syvoray.sfm/native: requestMicrophone, and drainShares, which hands over
/// what the share extension left in the app group's inbox.
final class SfmNativePlugin: NSObject, FlutterPlugin {
  /// The registered instance, for notifySharesAvailable.
  private static var instance: SfmNativePlugin?

  private let channel: FlutterMethodChannel

  private init(channel: FlutterMethodChannel) {
    self.channel = channel
  }

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(
      name: "com.syvoray.sfm/native", binaryMessenger: registrar.messenger())
    let plugin = SfmNativePlugin(channel: channel)
    registrar.addMethodCallDelegate(plugin, channel: channel)
    instance = plugin
  }

  /// Tells Dart that the share extension may have left items (called by SceneDelegate, Task 9).
  static func notifySharesAvailable() {
    instance?.channel.invokeMethod("sharesAvailable", arguments: nil)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "requestMicrophone":
      requestMicrophone(result)
    case "drainShares":
      // No inbox without the app group entitlement: nothing was shared.
      guard let inbox = ShareInbox.shared() else {
        result([])
        return
      }
      inbox.sweep()
      result(inbox.drain())
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  /// Answers true when recording is allowed, asking the user only while undetermined; the answer
  /// goes back on the main queue.
  private func requestMicrophone(_ result: @escaping FlutterResult) {
    let answer: (Bool) -> Void = { granted in
      DispatchQueue.main.async { result(granted) }
    }
    if #available(iOS 17.0, *) {
      switch AVAudioApplication.shared.recordPermission {
      case .granted: answer(true)
      case .denied: answer(false)
      default: AVAudioApplication.requestRecordPermission(completionHandler: answer)
      }
    } else {
      let session = AVAudioSession.sharedInstance()
      switch session.recordPermission {
      case .granted: answer(true)
      case .denied: answer(false)
      default: session.requestRecordPermission(answer)
      }
    }
  }
}
