// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:material_ui/material_ui.dart';

/// Bars that fit: the max of each slice when there are more levels than bars; levels spread when
/// there are fewer.
List<double> resampleLevels(List<double> levels, int bars) {
  final n = levels.length;
  if (n == 0) {
    return List.filled(bars, 0.0);
  }
  if (n <= bars) {
    return [for (var i = 0; i < bars; i++) levels[i * n ~/ bars]];
  }
  // With n > bars every slice holds at least one level.
  return [
    for (var i = 0; i < bars; i++)
      levels.sublist(i * n ~/ bars, (i + 1) * n ~/ bars).reduce(math.max),
  ];
}

/// Bars of levels in 0..1 (a 2 px minimum); the played part (progress) in the primary color, the
/// rest in onSurfaceVariant. Tap or horizontal drag reports the position as a fraction through
/// onSeek. It takes the width it is given, so that width must be bounded.
class SfmWaveform extends StatelessWidget {
  const SfmWaveform({
    super.key,
    required this.levels,
    this.progress,
    this.height = 32,
    this.barWidth = 3,
    this.gap = 2,
    this.onSeek,
    this.semanticLabel,
  });

  final List<double> levels;
  final double? progress;
  final double height;
  final double barWidth;
  final double gap;
  final ValueChanged<double>? onSeek;
  final String? semanticLabel;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final progress = this.progress;
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth;
        final bars = (width + gap) ~/ (barWidth + gap);
        Widget child = CustomPaint(
          size: Size(width, height),
          painter: _WaveformPainter(
            levels: resampleLevels(levels, bars),
            progress: progress,
            barWidth: barWidth,
            gap: gap,
            played: scheme.primary,
            rest: scheme.onSurfaceVariant,
          ),
        );
        final onSeek = this.onSeek;
        if (onSeek != null) {
          void seek(Offset position) => onSeek((position.dx / width).clamp(0.0, 1.0));
          child = GestureDetector(
            behavior: HitTestBehavior.opaque,
            onTapDown: (details) => seek(details.localPosition),
            onHorizontalDragUpdate: (details) => seek(details.localPosition),
            child: child,
          );
        }
        return Semantics(
          label: semanticLabel,
          value: progress == null ? null : '${(progress.clamp(0.0, 1.0) * 100).round()}%',
          child: child,
        );
      },
    );
  }
}

class _WaveformPainter extends CustomPainter {
  _WaveformPainter({
    required this.levels,
    required this.progress,
    required this.barWidth,
    required this.gap,
    required this.played,
    required this.rest,
  });

  final List<double> levels;
  final double? progress;
  final double barWidth;
  final double gap;
  final Color played;
  final Color rest;

  @override
  void paint(Canvas canvas, Size size) {
    void bars(Color color, Rect clip) {
      canvas
        ..save()
        ..clipRect(clip);
      final paint = Paint()..color = color;
      for (final (i, level) in levels.indexed) {
        final h = math.max(2.0, level.clamp(0.0, 1.0) * size.height);
        final bar = Rect.fromLTWH(i * (barWidth + gap), (size.height - h) / 2, barWidth, h);
        canvas.drawRRect(RRect.fromRectAndRadius(bar, Radius.circular(barWidth / 2)), paint);
      }
      canvas.restore();
    }

    // A clip at the exact fraction, so that the played part moves smoothly inside a bar too.
    final split = (progress ?? 0).clamp(0.0, 1.0) * size.width;
    bars(rest, Rect.fromLTRB(split, 0, size.width, size.height));
    if (split > 0) {
      bars(played, Rect.fromLTRB(0, 0, split, size.height));
    }
  }

  @override
  bool shouldRepaint(_WaveformPainter old) =>
      !listEquals(old.levels, levels) ||
      old.progress != progress ||
      old.barWidth != barWidth ||
      old.gap != gap ||
      old.played != played ||
      old.rest != rest;
}
