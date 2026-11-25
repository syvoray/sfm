// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_core/platform.dart';
import 'package:sfm_platform/sfm_platform.dart';

/// The macOS app's services: drops on the window, the File menu, folders, Finder.
class MacosPlatformServices extends DesktopPlatformServices {
  /// Touches no platform channel: main builds it before runSfm initializes the binding.
  MacosPlatformServices({DesktopComponents? components})
    : super(SfmPlatform.macos, components ?? DesktopComponents.live(SfmPlatform.macos));
}
