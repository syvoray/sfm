// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:math';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../formatting.dart';
import '../l10n/sfm_localizations.dart';
import '../screens/error_messages.dart';

/// How much of a file the text, Markdown and code previews read.
const previewBytes = 1048576;

/// The start of a file as text, and whether it was cut there.
final previewTextProvider = FutureProvider.autoDispose
    .family<({String text, bool truncated}), SfmFile>(
      (ref, file) => ref.watch(filesRepositoryProvider).previewText(file, maxBytes: previewBytes),
    );

const monospace = TextStyle(
  fontFamily: 'monospace',
  fontFamilyFallback: ['Menlo', 'Consolas', 'DejaVu Sans Mono', 'Roboto Mono'],
);

/// The text of [file] once loaded, the error with a retry, or a spinner.
class PreviewTextLoader extends ConsumerWidget {
  const PreviewTextLoader({super.key, required this.file, required this.builder});

  final SfmFile file;
  final Widget Function(BuildContext context, String text, {required bool truncated}) builder;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    return switch (ref.watch(previewTextProvider(file))) {
      AsyncData(:final value) => builder(context, value.text, truncated: value.truncated),
      AsyncError(:final error) => SfmErrorView(
        title: messageForError(l10n, error),
        retryLabel: l10n.actionRetry,
        onRetry: () => ref.invalidate(previewTextProvider(file)),
      ),
      _ => const Center(child: CircularProgressIndicator()),
    };
  }
}

/// Says that only the start of the file shows.
class TruncatedNotice extends StatelessWidget {
  const TruncatedNotice({super.key});

  @override
  Widget build(BuildContext context) => SfmBanner(
    message: SfmLocalizations.of(
      context,
    ).previewTruncated(formatBytes(previewBytes, Localizations.localeOf(context).toLanguageTag())),
    icon: Icons.content_cut,
  );
}

/// [text] in pieces of whole lines of at most [size] characters (a longer line is cut too), so a
/// large file lays out only the pieces that show.
List<String> textPieces(String text, {int size = 4096}) {
  final pieces = <String>[];
  final piece = StringBuffer();
  void flush() {
    if (piece.isNotEmpty) {
      pieces.add(piece.toString());
      piece.clear();
    }
  }

  for (final line in text.split('\n')) {
    if (piece.isNotEmpty && piece.length + 1 + line.length > size) {
      flush();
    }
    if (line.length > size) {
      for (var i = 0; i < line.length; i += size) {
        pieces.add(line.substring(i, min(i + size, line.length)));
      }
      continue;
    }
    if (piece.isNotEmpty) {
      piece.write('\n');
    }
    piece.write(line);
  }
  flush();
  return pieces;
}

/// Monospaced text, selectable across its pieces, built as it scrolls into view.
class PlainTextView extends StatelessWidget {
  const PlainTextView({super.key, required this.text, required this.truncated});

  final String text;
  final bool truncated;

  @override
  Widget build(BuildContext context) {
    final pieces = textPieces(text);
    final first = truncated ? 1 : 0;
    return SelectionArea(
      child: ListView.builder(
        padding: const EdgeInsets.all(SfmTokens.space4),
        itemCount: pieces.length + first,
        itemBuilder: (context, i) => i < first
            ? const Padding(
                padding: EdgeInsets.only(bottom: SfmTokens.space3),
                child: TruncatedNotice(),
              )
            : Text(pieces[i - first], style: monospace),
      ),
    );
  }
}

/// Plain text: monospaced and selectable.
class TextPreview extends StatelessWidget {
  const TextPreview({super.key, required this.file});

  final SfmFile file;

  @override
  Widget build(BuildContext context) => PreviewTextLoader(
    file: file,
    builder: (context, text, {required truncated}) =>
        PlainTextView(key: const Key('preview.text'), text: text, truncated: truncated),
  );
}
