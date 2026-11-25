// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import '../tokens.dart';
import 'waveform.dart';

enum SfmRecorderPhase { idle, recording, busy }

/// One tap to record (idle: a microphone button with recordLabel as tooltip,
/// Key('sfm.recorder.record')); recording: a red dot, elapsedText, a live SfmWaveform and the stop
/// (Key('sfm.recorder.stop')) and cancel (Key('sfm.recorder.cancel')) buttons; busy: in place of
/// the buttons, a determinate LinearProgressIndicator with progress (0..1), or a static
/// Icons.hourglass_top without it. Nothing here animates forever, so pumpAndSettle ends.
class SfmAudioRecorder extends StatelessWidget {
  const SfmAudioRecorder({
    super.key,
    required this.phase,
    required this.elapsedText,
    required this.levels,
    this.progress,
    this.onStart,
    this.onStop,
    this.onCancel,
    required this.recordLabel,
    required this.stopLabel,
    required this.cancelLabel,
  });

  final SfmRecorderPhase phase;
  final String elapsedText;
  final List<double> levels;
  final double? progress;
  final VoidCallback? onStart;
  final VoidCallback? onStop;
  final VoidCallback? onCancel;
  final String recordLabel;
  final String stopLabel;
  final String cancelLabel;

  /// The waveform's width when the recorder is given an unbounded one (in a Row, for one).
  static const double _looseWaveformWidth = 160;

  /// What the two buttons take, kept in the busy phase so that nothing jumps.
  static const double _actionsWidth = 96;

  @override
  Widget build(BuildContext context) {
    if (phase == SfmRecorderPhase.idle) {
      return IconButton.filledTonal(
        key: const Key('sfm.recorder.record'),
        tooltip: recordLabel,
        onPressed: onStart,
        icon: const Icon(Icons.mic_none),
      );
    }
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final recording = phase == SfmRecorderPhase.recording;
    final progress = this.progress;
    // The levels recorded so far, all drawn as played; the elapsed text already says the time.
    final waveform = ExcludeSemantics(child: SfmWaveform(levels: levels, progress: 1));
    return DecoratedBox(
      decoration: ShapeDecoration(color: scheme.surfaceContainerHigh, shape: const StadiumBorder()),
      child: Padding(
        padding: const EdgeInsetsDirectional.only(start: SfmTokens.space4, end: SfmTokens.space1),
        child: LayoutBuilder(
          builder: (context, constraints) {
            final bounded = constraints.hasBoundedWidth;
            return Row(
              children: [
                if (recording) ...[
                  DecoratedBox(
                    decoration: ShapeDecoration(color: scheme.error, shape: const CircleBorder()),
                    child: const SizedBox.square(dimension: 10),
                  ),
                  const SizedBox(width: SfmTokens.space2),
                ],
                Text(
                  elapsedText,
                  style: theme.textTheme.labelLarge?.copyWith(
                    color: recording ? scheme.onSurface : scheme.onSurfaceVariant,
                    fontFeatures: const [FontFeature.tabularFigures()],
                  ),
                ),
                const SizedBox(width: SfmTokens.space3),
                if (bounded)
                  Expanded(child: waveform)
                else
                  SizedBox(width: _looseWaveformWidth, child: waveform),
                const SizedBox(width: SfmTokens.space2),
                if (recording) ...[
                  IconButton(
                    key: const Key('sfm.recorder.cancel'),
                    tooltip: cancelLabel,
                    onPressed: onCancel,
                    icon: const Icon(Icons.delete_outline),
                  ),
                  IconButton.filled(
                    key: const Key('sfm.recorder.stop'),
                    tooltip: stopLabel,
                    onPressed: onStop,
                    icon: const Icon(Icons.stop),
                  ),
                ] else
                  SizedBox(
                    width: _actionsWidth,
                    height: 48,
                    child: Center(
                      child: progress == null
                          ? Icon(Icons.hourglass_top, color: scheme.onSurfaceVariant)
                          : Padding(
                              padding: const EdgeInsetsDirectional.only(end: SfmTokens.space3),
                              child: LinearProgressIndicator(
                                value: progress,
                                borderRadius: BorderRadius.circular(SfmTokens.radiusSmall),
                              ),
                            ),
                    ),
                  ),
              ],
            );
          },
        ),
      ),
    );
  }
}
