// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:audioplayers/audioplayers.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';
import 'other_preview.dart';

/// Plays the audio from its signed URL, starting at [position] when the route names one; the
/// player is let go with the preview.
class AudioPreview extends StatefulWidget {
  const AudioPreview({super.key, required this.file, this.position});

  final SfmFile file;
  final Duration? position;

  @override
  State<AudioPreview> createState() => _AudioPreviewState();
}

class _AudioPreviewState extends State<AudioPreview> {
  final _player = AudioPlayer();
  final _subscriptions = <StreamSubscription<Object?>>[];
  var _position = Duration.zero;
  var _duration = Duration.zero;
  var _playing = false;
  var _failed = false;

  @override
  void initState() {
    super.initState();
    // A source the device cannot play also comes as an error on the player's events: the
    // preview says so once (_load), the streams have nothing more to report.
    void ignore(Object _) {}
    _subscriptions.addAll([
      _player.onPositionChanged.listen((p) => setState(() => _position = p), onError: ignore),
      _player.onDurationChanged.listen((d) => setState(() => _duration = d), onError: ignore),
      _player.onPlayerStateChanged.listen(
        (s) => setState(() => _playing = s == PlayerState.playing),
        onError: ignore,
      ),
    ]);
    unawaited(_load());
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    // The shell keeps every destination built: audio left behind on a hidden one stops.
    if (!TickerMode.valuesOf(context).enabled && _playing) {
      unawaited(_player.pause());
    }
  }

  Future<void> _load() async {
    try {
      await _player.setSourceUrl(widget.file.contentUrl.toString());
      final start = widget.position;
      if (start != null) {
        await _player.seek(start);
        if (mounted) {
          setState(() => _position = start);
        }
      }
    } on Object {
      // A format or a codec the device cannot play, or a file it cannot reach.
      if (mounted) {
        setState(() => _failed = true);
      }
    }
  }

  @override
  void dispose() {
    for (final s in _subscriptions) {
      unawaited(s.cancel());
    }
    unawaited(_player.dispose());
    super.dispose();
  }

  String _clock(Duration d) {
    final s = d.inSeconds;
    final hours = s ~/ 3600;
    final mm = ((s % 3600) ~/ 60).toString().padLeft(hours > 0 ? 2 : 1, '0');
    final ss = (s % 60).toString().padLeft(2, '0');
    return hours > 0 ? '$hours:$mm:$ss' : '$mm:$ss';
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    if (_failed) {
      return OtherPreview(file: widget.file, message: l10n.previewCannotPlay);
    }
    final theme = Theme.of(context);
    final max = _duration.inMilliseconds.toDouble();
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(SfmTokens.space6),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.audiotrack_outlined, size: 72, color: theme.colorScheme.primary),
            const SizedBox(height: SfmTokens.space4),
            Text(widget.file.name, style: theme.textTheme.titleMedium),
            Slider(
              max: max > 0 ? max : 1,
              value: max > 0 ? _position.inMilliseconds.clamp(0, max).toDouble() : 0,
              onChanged: max > 0
                  ? (ms) => unawaited(_player.seek(Duration(milliseconds: ms.round())))
                  : null,
            ),
            Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                Text(_clock(_position)),
                const SizedBox(width: SfmTokens.space4),
                IconButton.filled(
                  tooltip: _playing ? l10n.actionPause : l10n.actionPlay,
                  icon: Icon(_playing ? Icons.pause : Icons.play_arrow),
                  onPressed: () => unawaited(_playing ? _player.pause() : _player.resume()),
                ),
                const SizedBox(width: SfmTokens.space4),
                Text(_clock(_duration)),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
