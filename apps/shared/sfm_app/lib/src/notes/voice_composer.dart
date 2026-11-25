// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:path/path.dart' as p;
import 'package:sfm_api/sfm_api.dart' show SfmApiException;
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../ai/labels.dart';
import '../l10n/sfm_localizations.dart';
import '../screens/error_messages.dart';
import 'pending_recordings.dart';

/// recording_too_long, audio_unreadable, audio_too_large, note_too_long and empty_note get their
/// own text; anything else messageForError.
String noteErrorText(SfmLocalizations l10n, Object error) => switch (error) {
  SfmApiException(code: 'recording_too_long') => l10n.errorRecordingTooLong,
  SfmApiException(code: 'audio_unreadable') => l10n.errorAudioUnreadable,
  SfmApiException(code: 'audio_too_large') => l10n.errorAudioTooLarge,
  SfmApiException(code: 'note_too_long') => l10n.errorNoteTooLong,
  SfmApiException(code: 'empty_note') => l10n.errorEmptyNote,
  _ => messageForError(l10n, error),
};

enum _Phase { idle, recording, sending }

/// How many recent levels the live waveform shows.
const _liveLevels = 64;

/// Recording state machine of one file: idle -> recording -> sending -> idle. A recording that
/// could not be sent is kept in pendingRecordingsProvider, offered to send again or discard, and
/// no other one starts until then. Beside the recorder, the text field of a typed note.
class VoiceComposer extends ConsumerStatefulWidget {
  const VoiceComposer({super.key, required this.fileId});

  final String fileId;

  @override
  ConsumerState<VoiceComposer> createState() => _VoiceComposerState();
}

class _VoiceComposerState extends ConsumerState<VoiceComposer> {
  final _text = TextEditingController();

  /// Made on the first recording, let go in dispose.
  VoiceRecorder? _recorder;
  StreamSubscription<double>? _levelsSubscription;
  Timer? _ticker;
  var _phase = _Phase.idle;
  var _starting = false; // a second tap while a start is awaited starts nothing
  var _elapsed = Duration.zero;
  var _levels = <double>[];
  double? _progress;
  String? _recording; // the WAV being recorded
  var _sendingText = false;

  @override
  void dispose() {
    _stopTicking();
    _text.dispose();
    unawaited(_recorder?.dispose());
    super.dispose();
  }

  void _stopTicking() {
    _ticker?.cancel();
    _ticker = null;
    unawaited(_levelsSubscription?.cancel());
    _levelsSubscription = null;
  }

  void _say(String message) =>
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(message)));

  Future<void> _refresh() => ref.read(fileNotesProvider(widget.fileId).notifier).refresh();

  Future<void> _sendText() async {
    final l10n = SfmLocalizations.of(context);
    final text = _text.text.trim();
    if (text.isEmpty) {
      _say(l10n.errorEmptyNote);
      return;
    }
    setState(() => _sendingText = true);
    try {
      await ref.read(notesRepositoryProvider).addText(widget.fileId, text);
      if (!mounted) {
        return;
      }
      _text.clear();
      await _refresh();
    } on Exception catch (e) {
      if (mounted) {
        _say(noteErrorText(l10n, e));
      }
    } finally {
      if (mounted) {
        setState(() => _sendingText = false);
      }
    }
  }

  Future<void> _start() async {
    if (_starting || _phase != _Phase.idle) {
      return;
    }
    _starting = true;
    try {
      await _record();
    } finally {
      _starting = false;
    }
  }

  Future<void> _record() async {
    final l10n = SfmLocalizations.of(context);
    if (!await ref.read(platformServicesProvider).ensureMicrophonePermission()) {
      if (mounted) {
        _say(l10n.notesMicDenied);
      }
      return;
    }
    final recorder = _recorder ??= ref.read(voiceRecorderFactoryProvider)();
    final directory = await ref.read(recordingsDirectoryProvider.future);
    final path = p.join(directory.path, 'voice-${newUuid()}.wav');
    // Before start: the levels are a broadcast stream, and what comes before a listener is lost.
    _levels = [];
    _levelsSubscription = recorder.levels.listen((level) {
      if (mounted) {
        setState(() {
          _levels = [..._levels, level];
          if (_levels.length > _liveLevels) {
            _levels = _levels.sublist(_levels.length - _liveLevels);
          }
        });
      }
    });
    try {
      await recorder.start(path);
    } on VoiceRecorderException catch (e) {
      _stopTicking();
      if (mounted) {
        _say(l10n.notesMicFailed(e.message));
      }
      return;
    }
    if (!mounted) {
      return;
    }
    final limit = voiceNoteLimit(ref.read(serverInfoProvider).value);
    var ticks = 0;
    setState(() {
      _phase = _Phase.recording;
      _elapsed = Duration.zero;
      _recording = path;
    });
    _ticker = Timer.periodic(const Duration(milliseconds: 100), (_) {
      ticks++;
      final elapsed = const Duration(milliseconds: 100) * ticks;
      if (elapsed >= limit) {
        _say(l10n.notesMaxReached(formatPosition(limit)));
        unawaited(_stop());
        return;
      }
      setState(() => _elapsed = elapsed);
    });
  }

  Future<void> _stop() async {
    final send = _sender();
    _stopTicking();
    setState(() {
      _phase = _Phase.sending;
      _progress = null;
    });
    final path = await _recorder?.stop() ?? _recording;
    _recording = null;
    if (path != null) {
      await send(path);
    } else if (mounted) {
      setState(() => _phase = _Phase.idle);
    }
  }

  Future<void> _sendAgain(PendingRecording recording) async {
    final send = _sender();
    setState(() {
      _phase = _Phase.sending;
      _progress = null;
    });
    await send(recording.path);
  }

  /// This file's key in pendingRecordingsProvider, for the account signed in.
  String _pendingKey(SessionState? session) =>
      pendingRecordingKey(session is SignedIn ? session.user.id : null, widget.fileId);

  /// Sends a recording as a voice note. What it needs is read now, so that the upload goes on if
  /// the tab is left; a failure keeps the recording as this file's pending one.
  Future<void> Function(String path) _sender() {
    final notes = ref.read(notesRepositoryProvider);
    final pending = ref.read(pendingRecordingsProvider.notifier);
    final key = _pendingKey(ref.read(sessionControllerProvider).value);
    final fileId = widget.fileId;
    return (path) async {
      try {
        await notes.addVoice(
          fileId,
          path,
          onProgress: (sent, total) {
            if (mounted && total > 0) {
              setState(() => _progress = sent / total);
            }
          },
        );
      } on Exception catch (e) {
        pending.keep(key, PendingRecording(path, e));
        if (mounted) {
          setState(() => _phase = _Phase.idle);
        }
        return;
      }
      // Sent: the repository keeps its own copy for playing.
      pending.forget(key);
      await _delete(path);
      if (mounted) {
        setState(() => _phase = _Phase.idle);
        await _refresh();
      }
    };
  }

  Future<void> _cancel() async {
    _stopTicking();
    await _recorder?.cancel();
    _recording = null;
    if (mounted) {
      setState(() => _phase = _Phase.idle);
    }
  }

  Future<void> _discard(PendingRecording recording) async {
    ref
        .read(pendingRecordingsProvider.notifier)
        .forget(_pendingKey(ref.read(sessionControllerProvider).value));
    await _delete(recording.path);
  }

  /// A recording already gone (the system cleaned its temporary files) is fine: checking first
  /// and deleting after would race with that cleaning.
  static Future<void> _delete(String path) async {
    try {
      await File(path).delete();
    } on PathNotFoundException {
      // Nothing left to delete.
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final pending = ref.watch(
      pendingRecordingsProvider,
    )[_pendingKey(ref.watch(sessionControllerProvider).value)];
    final recorder = SfmAudioRecorder(
      phase: switch (_phase) {
        _Phase.idle => SfmRecorderPhase.idle,
        _Phase.recording => SfmRecorderPhase.recording,
        _Phase.sending => SfmRecorderPhase.busy,
      },
      elapsedText: formatPosition(_elapsed),
      levels: _levels,
      progress: _progress,
      // A recording that could not be sent is sent again or discarded before another one starts.
      onStart: pending == null ? () => unawaited(_start()) : null,
      onStop: () => unawaited(_stop()),
      onCancel: () => unawaited(_cancel()),
      recordLabel: l10n.notesRecord,
      stopLabel: l10n.notesStopAndSend,
      cancelLabel: l10n.notesDiscardRecording,
    );
    final failed = _phase == _Phase.idle ? pending : null;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (_phase == _Phase.recording || _phase == _Phase.sending)
          recorder
        else
          Row(
            children: [
              recorder,
              const SizedBox(width: SfmTokens.space2),
              Expanded(
                child: TextField(
                  key: const Key('notes.text'),
                  controller: _text,
                  enabled: !_sendingText,
                  minLines: 1,
                  maxLines: 4,
                  textInputAction: TextInputAction.newline,
                  decoration: InputDecoration(hintText: l10n.notesTextHint),
                ),
              ),
              IconButton(
                key: const Key('notes.send'),
                tooltip: l10n.notesSend,
                onPressed: _sendingText ? null : () => unawaited(_sendText()),
                icon: const Icon(Icons.send),
              ),
            ],
          ),
        if (failed != null) ...[
          const SizedBox(height: SfmTokens.space2),
          SfmBanner(
            message: l10n.notesSendFailed(noteErrorText(l10n, failed.error)),
            tone: SfmTone.danger,
            icon: Icons.error_outline,
            actions: [
              TextButton(
                key: const Key('notes.discard'),
                onPressed: () => unawaited(_discard(failed)),
                child: Text(l10n.notesDiscardRecording),
              ),
              TextButton(
                key: const Key('notes.retry'),
                onPressed: () => unawaited(_sendAgain(failed)),
                child: Text(l10n.notesSendAgain),
              ),
            ],
          ),
        ],
      ],
    );
  }
}
