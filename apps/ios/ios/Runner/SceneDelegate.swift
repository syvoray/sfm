// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
import Flutter
import UIKit

class SceneDelegate: FlutterSceneDelegate {
  override func sceneDidBecomeActive(_ scene: UIScene) {
    super.sceneDidBecomeActive(scene)
    SfmNativePlugin.notifySharesAvailable()
  }

  override func scene(_ scene: UIScene, openURLContexts URLContexts: Set<UIOpenURLContext>) {
    super.scene(scene, openURLContexts: URLContexts)
    SfmNativePlugin.notifySharesAvailable()
  }
}
