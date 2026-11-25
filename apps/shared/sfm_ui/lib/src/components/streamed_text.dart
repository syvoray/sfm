// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/foundation.dart';
import 'package:material_ui/material_ui.dart';

/// The citation grammar of POST /v1/ask (P07 Task 3).
const String sfmCitationPattern = r'\[(\d{1,3}(?:\s*,\s*\d{1,3})*)\]';

/// A piece of an answer: plain text or a citation marker.
sealed class SfmTextPiece {
  const SfmTextPiece();
}

final class SfmPlainPiece extends SfmTextPiece {
  const SfmPlainPiece(this.text);

  final String text;

  @override
  bool operator ==(Object other) => other is SfmPlainPiece && other.text == text;

  @override
  int get hashCode => text.hashCode;

  @override
  String toString() => 'SfmPlainPiece($text)';
}

final class SfmCitationPiece extends SfmTextPiece {
  const SfmCitationPiece(this.numbers);

  final List<int> numbers;

  @override
  bool operator ==(Object other) => other is SfmCitationPiece && listEquals(other.numbers, numbers);

  @override
  int get hashCode => Object.hashAll(numbers);

  @override
  String toString() => 'SfmCitationPiece($numbers)';
}

final _citation = RegExp(sfmCitationPattern);

/// A marker becomes a citation piece only when every number in it is in citations; anything else
/// stays text, adjacent text merged.
List<SfmTextPiece> splitCitations(String text, Set<int> citations) {
  final pieces = <SfmTextPiece>[];
  final plain = StringBuffer();
  var from = 0;
  for (final match in _citation.allMatches(text)) {
    final numbers = [for (final n in match.group(1)!.split(',')) int.parse(n)];
    if (!numbers.every(citations.contains)) {
      continue;
    }
    plain.write(text.substring(from, match.start));
    if (plain.isNotEmpty) {
      pieces.add(SfmPlainPiece(plain.toString()));
      plain.clear();
    }
    pieces.add(SfmCitationPiece(numbers));
    from = match.end;
  }
  plain.write(text.substring(from));
  if (plain.isNotEmpty) {
    pieces.add(SfmPlainPiece(plain.toString()));
  }
  return pieces;
}

/// The answer as selectable rich text, citation pieces drawn by citationBuilder (one widget per
/// number); while streaming, a static caret "▍" ends the text (no animation: discreet motion and
/// stable images).
class SfmStreamedText extends StatelessWidget {
  const SfmStreamedText({
    super.key,
    required this.text,
    this.streaming = false,
    this.citations = const {},
    required this.citationBuilder,
    this.style,
  });

  final String text;
  final bool streaming;
  final Set<int> citations;
  final Widget Function(BuildContext context, int number) citationBuilder;
  final TextStyle? style;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return SelectionArea(
      child: Text.rich(
        TextSpan(
          style: style ?? theme.textTheme.bodyLarge,
          children: [
            for (final piece in splitCitations(text, citations))
              ...switch (piece) {
                SfmPlainPiece(:final text) => [TextSpan(text: text)],
                SfmCitationPiece(:final numbers) => [
                  for (final number in numbers)
                    WidgetSpan(
                      alignment: PlaceholderAlignment.middle,
                      child: Padding(
                        padding: const EdgeInsets.symmetric(horizontal: 2),
                        child: citationBuilder(context, number),
                      ),
                    ),
                ],
              },
            if (streaming)
              TextSpan(
                text: '▍',
                style: TextStyle(color: theme.colorScheme.primary),
              ),
          ],
        ),
      ),
    );
  }
}
