// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:file_picker/file_picker.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_platform/sfm_platform.dart';

/// The Android app's services: share sheet in, background transfers, file_picker's copies.
class AndroidPlatformServices extends MobilePlatformServices {
  /// Touches no platform channel: main builds it before runSfm initializes the binding.
  AndroidPlatformServices({MobileComponents? components})
    : super(
        SfmPlatform.android,
        components ?? MobileComponents.live(pickers: androidFilePickers(), picksAreCopies: true),
      );
}

/// The Android picker over file_picker 13.4.1 (the one P08 chose): it copies the chosen document
/// into the app's cache with a 64 KiB stream and returns a real path, while file_selector_android
/// reads the whole file into memory first. Picks it could not copy (no path) are dropped. pickMany
/// and pickOne stand in for FilePicker.pickFiles() and FilePicker.pickFile(), reduced to their
/// paths, in tests.
FilePickers androidFilePickers({
  Future<List<String?>> Function()? pickMany,
  Future<String?> Function()? pickOne,
}) {
  final many = pickMany ?? () async => [for (final file in await FilePicker.pickFiles()) file.path];
  final one = pickOne ?? () async => (await FilePicker.pickFile())?.path;
  // Size and modified time come from the copy, through FilePickers' describeFile.
  return FilePickers(
    openFiles: () async => [for (final path in await many()) ?path],
    openFile: one,
  );
}
