// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import AVFoundation
import Cocoa

/// What the native channel asks of macOS: the microphone permission and Finder.
enum SystemAccess {
  /// Answers true when recording is allowed, asking the user only while undetermined; an answer
  /// to the prompt comes back on the main queue.
  static func requestMicrophone(_ completion: @escaping (Bool) -> Void) {
    switch AVCaptureDevice.authorizationStatus(for: .audio) {
    case .authorized:
      completion(true)
    case .notDetermined:
      AVCaptureDevice.requestAccess(for: .audio) { granted in
        DispatchQueue.main.async { completion(granted) }
      }
    default:
      completion(false)
    }
  }

  /// Selects the file in Finder; false when it does not exist.
  static func reveal(path: String) -> Bool {
    guard FileManager.default.fileExists(atPath: path) else { return false }
    NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: path)])
    return true
  }
}
