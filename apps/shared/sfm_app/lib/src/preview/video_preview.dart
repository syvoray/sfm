// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';
import 'package:video_player/video_player.dart';

import '../l10n/sfm_localizations.dart';
import 'legacy_material_scope.dart';
import 'other_preview.dart';

/// Plays the video from its signed URL, starting at [position] when the route names one. On Linux
/// no player fits the licence rule: it says so and offers Open with.
class VideoPreview extends StatelessWidget {
  const VideoPreview({super.key, required this.file, this.position});

  final SfmFile file;
  final Duration? position;

  @override
  Widget build(BuildContext context) => defaultTargetPlatform == TargetPlatform.linux
      ? OtherPreview(file: file, message: SfmLocalizations.of(context).previewUnavailableOnPlatform)
      : _VideoPlayer(file: file, position: position);
}

class _VideoPlayer extends StatefulWidget {
  const _VideoPlayer({required this.file, this.position});

  final SfmFile file;
  final Duration? position;

  @override
  State<_VideoPlayer> createState() => _VideoPlayerState();
}

class _VideoPlayerState extends State<_VideoPlayer> {
  late final _controller = VideoPlayerController.networkUrl(widget.file.contentUrl);
  var _failed = false;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    // The shell keeps every destination built: a video left behind on a hidden one stops.
    if (!TickerMode.valuesOf(context).enabled && _controller.value.isPlaying) {
      unawaited(_controller.pause());
    }
  }

  Future<void> _load() async {
    try {
      await _controller.initialize();
      final start = widget.position;
      if (start != null) {
        await _controller.seekTo(start);
      }
    } on Object {
      _failed = true; // a format or a codec the device cannot play, or a file it cannot reach
    }
    if (mounted) {
      setState(() {});
    }
  }

  @override
  void dispose() {
    unawaited(_controller.dispose());
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final value = _controller.value;
    if (_failed) {
      return OtherPreview(file: widget.file, message: l10n.previewCannotPlay);
    }
    if (!value.isInitialized) {
      return const Center(child: CircularProgressIndicator());
    }
    return LegacyMaterialScope(
      child: Column(
        children: [
          Expanded(
            child: Center(
              child: AspectRatio(aspectRatio: value.aspectRatio, child: VideoPlayer(_controller)),
            ),
          ),
          VideoProgressIndicator(_controller, allowScrubbing: true),
          Padding(
            padding: const EdgeInsets.all(SfmTokens.space2),
            child: ValueListenableBuilder(
              valueListenable: _controller,
              builder: (context, value, _) => IconButton.filled(
                tooltip: value.isPlaying ? l10n.actionPause : l10n.actionPlay,
                icon: Icon(value.isPlaying ? Icons.pause : Icons.play_arrow),
                onPressed: () =>
                    unawaited(value.isPlaying ? _controller.pause() : _controller.play()),
              ),
            ),
          ),
        ],
      ),
    );
  }
}
