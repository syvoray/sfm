// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';

import 'audio_preview.dart';
import 'code_preview.dart';
import 'image_preview.dart';
import 'markdown_preview.dart';
import 'other_preview.dart';
import 'pdf_preview.dart';
import 'preview_spec.dart';
import 'text_preview.dart';
import 'video_preview.dart';

/// What the route asks of a preview.
class PreviewRequest {
  const PreviewRequest({this.page, this.position, this.language});

  final int? page; // from the route, PDF only
  final Duration? position; // from the route, audio and video
  final String? language;
}

typedef PreviewBuilder = Widget Function(
  BuildContext context,
  SfmFile file,
  PreviewRequest request,
);

/// One builder per kind. Tests replace the plugin-backed ones (PDF, audio, video).
final previewBuildersProvider = Provider<Map<PreviewKind, PreviewBuilder>>(
  (ref) => {
    PreviewKind.image: (context, file, request) => ImagePreview(file: file),
    PreviewKind.pdf: (context, file, request) => PdfPreview(file: file, page: request.page),
    PreviewKind.audio: (context, file, request) =>
        AudioPreview(file: file, position: request.position),
    PreviewKind.video: (context, file, request) =>
        VideoPreview(file: file, position: request.position),
    PreviewKind.text: (context, file, request) => TextPreview(file: file),
    PreviewKind.markdown: (context, file, request) => MarkdownPreview(file: file),
    PreviewKind.code: (context, file, request) =>
        CodePreview(file: file, language: request.language ?? 'plaintext'),
    PreviewKind.none: (context, file, request) => OtherPreview(file: file),
  },
);
