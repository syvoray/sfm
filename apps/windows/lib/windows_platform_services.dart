// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_core/platform.dart';
import 'package:sfm_platform/sfm_platform.dart';

/// The Windows app's services: drops on the window, Ctrl+O, folders, Explorer.
class WindowsPlatformServices extends DesktopPlatformServices {
  /// Touches no platform channel: main builds it before runSfm initializes the binding.
  WindowsPlatformServices({DesktopComponents? components})
    : super(SfmPlatform.windows, components ?? DesktopComponents.live(SfmPlatform.windows));
}
