// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';

/// The kind a MIME type suggests, for files the server has not probed yet.
SfmMediaKind? kindFromMime(String mime) => switch (mime.split('/').first) {
  'image' => SfmMediaKind.image,
  'audio' => SfmMediaKind.audio,
  'video' => SfmMediaKind.video,
  'text' => SfmMediaKind.document,
  _ when mime == 'application/pdf' => SfmMediaKind.document,
  _ => null,
};

IconData iconForFile({required bool isFolder, SfmMediaKind? mediaKind, required String mime}) {
  if (isFolder) {
    return Icons.folder_outlined;
  }
  return switch (mediaKind ?? kindFromMime(mime)) {
    SfmMediaKind.document when mime == 'application/pdf' => Icons.picture_as_pdf_outlined,
    SfmMediaKind.document => Icons.description_outlined,
    SfmMediaKind.image => Icons.photo_outlined,
    SfmMediaKind.audio => Icons.audiotrack_outlined,
    SfmMediaKind.video => Icons.movie_outlined,
    SfmMediaKind.archive => Icons.folder_zip_outlined,
    SfmMediaKind.code => Icons.code,
    SfmMediaKind.data => Icons.table_chart_outlined,
    SfmMediaKind.other || null => Icons.insert_drive_file_outlined,
  };
}
