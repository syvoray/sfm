// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import 'legacy_material_scope.dart';
import 'text_preview.dart';

/// Past this many characters Markdown shows as plain text: MarkdownBody builds and lays out the
/// whole document at once on the UI thread (128 KiB took seconds in a debug build, 1 MiB minutes).
const markdownLimit = 65536;

/// Markdown rendered, selectable, inside the legacy Material scope flutter_markdown_plus needs.
class MarkdownPreview extends StatelessWidget {
  const MarkdownPreview({super.key, required this.file});

  final SfmFile file;

  @override
  Widget build(BuildContext context) => PreviewTextLoader(
    file: file,
    builder: (context, text, {required truncated}) => text.length > markdownLimit
        ? PlainTextView(key: const Key('preview.markdown'), text: text, truncated: truncated)
        : ListView(
            key: const Key('preview.markdown'),
            padding: const EdgeInsets.all(SfmTokens.space4),
            children: [
              if (truncated) ...[const TruncatedNotice(), const SizedBox(height: SfmTokens.space3)],
              LegacyMaterialScope(child: MarkdownBody(data: text, selectable: true)),
            ],
          ),
  );
}
