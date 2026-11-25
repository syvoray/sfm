// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// The binding is not initialized here on purpose: main.dart builds the services before runSfm.

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_platform/sfm_platform.dart';

void main() {
  test('the live mobile services can be built before the binding exists', () {
    expect(
      () => MobilePlatformServices(SfmPlatform.android, MobileComponents.live()),
      returnsNormally,
    );
    expect(
      () => MobilePlatformServices(
        SfmPlatform.android,
        MobileComponents.live(pickers: FilePickers()),
      ),
      returnsNormally,
    );
  });

  test('the live desktop services can be built before the binding exists', () {
    for (final platform in [SfmPlatform.macos, SfmPlatform.windows, SfmPlatform.linux]) {
      expect(
        () => DesktopPlatformServices(platform, DesktopComponents.live(platform)),
        returnsNormally,
        reason: '$platform',
      );
    }
  });

  test('Linux reveals over D-Bus, the others natively; only macOS goes without shortcuts', () {
    final linux = DesktopComponents.live(SfmPlatform.linux);
    final macos = DesktopComponents.live(SfmPlatform.macos);
    final windows = DesktopComponents.live(SfmPlatform.windows);
    expect([linux.revealer, macos.revealer, windows.revealer].map((r) => r.runtimeType), [
      LinuxRevealer,
      ChannelRevealer,
      ChannelRevealer,
    ]);
    expect([linux.shortcuts, macos.shortcuts, windows.shortcuts].map((s) => s != null), [
      true,
      false,
      true,
    ]);
  });
}
