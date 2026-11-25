// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_core/platform.dart';
import 'package:sfm_platform/sfm_platform.dart';

/// The iOS app's services: share extension in, background transfers, the system's document
/// picker.
class IosPlatformServices extends MobilePlatformServices {
  /// Touches no platform channel: main builds it before runSfm initializes the binding.
  ///
  /// file_selector_ios opens the document picker with asCopy: the system copies each chosen
  /// document into the app's tmp folder, so the picks are copies to delete after their upload.
  IosPlatformServices({MobileComponents? components})
    : super(SfmPlatform.ios, components ?? MobileComponents.live(picksAreCopies: true));
}
