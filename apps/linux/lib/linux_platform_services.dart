// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_core/platform.dart';
import 'package:sfm_platform/sfm_platform.dart';

/// The Linux app's services: drops on the window, Ctrl+O, folders, the file manager over D-Bus.
class LinuxPlatformServices extends DesktopPlatformServices {
  /// Touches no platform channel: main builds it before runSfm initializes the binding.
  LinuxPlatformServices({DesktopComponents? components})
    : super(SfmPlatform.linux, components ?? DesktopComponents.live(SfmPlatform.linux));
}
