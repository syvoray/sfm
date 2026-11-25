// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../ai/labels.dart';
import '../formatting.dart';
import '../l10n/sfm_localizations.dart';
import 'voice_composer.dart';

/// The levels of a voice note's recording, from the copy on the device (downloaded once).
final _waveformProvider = FutureProvider.autoDispose.family<List<double>?, SfmNote>((
  ref,
  note,
) async {
  final notes = ref.watch(notesRepositoryProvider);
  return notes.waveform(await notes.localAudio(note));
});

/// A note: a typed one with its text; a voice one with play, its length, the waveform and the
/// transcript. Its author has a menu: edit a typed note, delete either. Highlighted, it has the
/// primaryContainer background and is brought into view after the first frame.
class NoteCard extends ConsumerStatefulWidget {
  const NoteCard({super.key, required this.note, this.highlighted = false});

  final SfmNote note;
  final bool highlighted;

  @override
  ConsumerState<NoteCard> createState() => _NoteCardState();
}

class _NoteCardState extends ConsumerState<NoteCard> {
  /// Made on the first tap on play, let go in dispose.
  VoicePlayer? _player;
  final _subscriptions = <StreamSubscription<Object?>>[];
  bool _playing = false;
  bool _opening = false;
  Duration? _duration;
  Duration _position = Duration.zero;

  @override
  void initState() {
    super.initState();
    if (widget.highlighted) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) {
          unawaited(Scrollable.ensureVisible(context, alignment: 0.2));
        }
      });
    }
  }

  @override
  void dispose() {
    for (final subscription in _subscriptions) {
      unawaited(subscription.cancel());
    }
    unawaited(_player?.dispose());
    super.dispose();
  }

  NotesRepository get _notes => ref.read(notesRepositoryProvider);

  Future<void> _refresh() => ref.read(fileNotesProvider(widget.note.nodeId).notifier).refresh();

  void _say(String message) =>
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(message)));

  Future<void> _toggle() async {
    final player = _player;
    if (player != null) {
      await (_playing ? player.pause() : player.play());
      if (mounted) {
        setState(() => _playing = !_playing);
      }
      return;
    }
    final l10n = SfmLocalizations.of(context);
    final created = ref.read(voicePlayerFactoryProvider)();
    _player = created;
    _subscriptions.addAll([
      created.positions.listen((position) {
        if (mounted) {
          setState(() => _position = position);
        }
      }),
      created.durations.listen((duration) {
        if (mounted) {
          setState(() => _duration = duration);
        }
      }),
      created.completions.listen((_) {
        if (mounted) {
          setState(() {
            _playing = false;
            _position = Duration.zero;
          });
        }
      }),
    ]);
    setState(() => _opening = true);
    try {
      await created.open(await _notes.localAudio(widget.note));
      await created.play();
      if (mounted) {
        setState(() => _playing = true);
      }
    } on Exception catch (e) {
      // A player without its recording cannot play: the next tap starts over with a new one.
      _player = null;
      for (final subscription in _subscriptions) {
        unawaited(subscription.cancel());
      }
      _subscriptions.clear();
      unawaited(created.dispose());
      if (mounted) {
        _say(noteErrorText(l10n, e));
      }
    } finally {
      if (mounted) {
        setState(() => _opening = false);
      }
    }
  }

  Future<void> _write(Future<void> Function() action) async {
    final l10n = SfmLocalizations.of(context);
    try {
      await action();
      await _refresh();
    } on Exception catch (e) {
      if (mounted) {
        _say(noteErrorText(l10n, e));
      }
      rethrow;
    }
  }

  Future<void> _edit() async {
    final l10n = SfmLocalizations.of(context);
    final text = await showDialog<String>(
      context: context,
      builder: (context) => _EditNoteDialog(text: widget.note.text),
    );
    if (text == null || text == widget.note.text) {
      return;
    }
    if (text.isEmpty) {
      _say(l10n.errorEmptyNote);
      return;
    }
    await _write(() => _notes.update(widget.note.id, text)).catchError((Object _) {});
  }

  Future<void> _delete() async {
    final l10n = SfmLocalizations.of(context);
    final sure = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        content: Text(l10n.notesDeleteConfirm),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(l10n.actionCancel),
          ),
          FilledButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(l10n.notesDelete),
          ),
        ],
      ),
    );
    if (sure == true) {
      await _write(() => _notes.delete(widget.note.id)).catchError((Object _) {});
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final note = widget.note;
    final locale = Localizations.localeOf(context).toLanguageTag();
    final session = ref.watch(sessionControllerProvider).value;
    final author = session is SignedIn && session.user.id == note.authorId;
    final voice = note.kind == SfmNoteKind.voice;
    return Card(
      color: widget.highlighted ? theme.colorScheme.primaryContainer : null,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(
          SfmTokens.space4,
          SfmTokens.space2,
          SfmTokens.space1,
          SfmTokens.space3,
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    formatDateTime(note.createdAt, locale),
                    style: theme.textTheme.labelMedium?.copyWith(
                      color: theme.colorScheme.onSurfaceVariant,
                    ),
                  ),
                ),
                if (author)
                  PopupMenuButton<String>(
                    key: Key('note.${note.id}.menu'),
                    onSelected: (choice) => unawaited(choice == 'edit' ? _edit() : _delete()),
                    itemBuilder: (context) => [
                      if (!voice) PopupMenuItem(value: 'edit', child: Text(l10n.notesEdit)),
                      PopupMenuItem(value: 'delete', child: Text(l10n.notesDelete)),
                    ],
                  )
                else
                  const SizedBox(height: 48),
              ],
            ),
            if (voice) ..._voice(l10n, note, author) else SelectableText(note.text),
          ],
        ),
      ),
    );
  }

  List<Widget> _voice(SfmLocalizations l10n, SfmNote note, bool author) {
    final duration = _duration ?? note.duration;
    final player = _player;
    final levels = ref.watch(_waveformProvider(note)).value ?? const <double>[];
    final status = note.transcriptStatus;
    final total = duration?.inMicroseconds ?? 0;
    return [
      Row(
        children: [
          IconButton(
            key: Key('note.${note.id}.play'),
            tooltip: _playing ? l10n.actionPause : l10n.actionPlay,
            onPressed: _opening ? null : () => unawaited(_toggle()),
            icon: Icon(_playing ? Icons.pause : Icons.play_arrow),
          ),
          if (duration != null) Text(formatPosition(duration)),
          const SizedBox(width: SfmTokens.space3),
          Expanded(
            child: SfmWaveform(
              key: Key('note.${note.id}.waveform'),
              levels: levels,
              progress: total == 0 ? null : _position.inMicroseconds / total,
              onSeek: player == null || duration == null
                  ? null
                  : (fraction) => unawaited(player.seek(duration * fraction)),
              semanticLabel: l10n.notesVoiceLabel(formatPosition(duration ?? Duration.zero)),
            ),
          ),
          const SizedBox(width: SfmTokens.space3),
        ],
      ),
      const SizedBox(height: SfmTokens.space2),
      SfmTranscriptView(
        text: status == SfmTranscriptStatus.done ? note.text : '',
        statusText: switch (status) {
          SfmTranscriptStatus.pending => l10n.notesTranscribing,
          SfmTranscriptStatus.noModel => l10n.notesNoTranscript,
          SfmTranscriptStatus.failed => l10n.notesTranscriptFailed,
          SfmTranscriptStatus.done || null => null,
        },
        busy: status == SfmTranscriptStatus.pending,
        onSave: author && status == SfmTranscriptStatus.done
            ? (text) => _write(() => _notes.update(note.id, text))
            : null,
        editLabel: l10n.notesEditTranscript,
        saveLabel: l10n.actionSave,
        cancelLabel: l10n.actionCancel,
      ),
    ];
  }
}

/// The text of a typed note, to change; pops with the trimmed text, or nothing on Cancel. Its
/// own state owns the field's controller, which the closing animation still uses.
class _EditNoteDialog extends StatefulWidget {
  const _EditNoteDialog({required this.text});

  final String text;

  @override
  State<_EditNoteDialog> createState() => _EditNoteDialogState();
}

class _EditNoteDialogState extends State<_EditNoteDialog> {
  late final _controller = TextEditingController(text: widget.text);

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    return AlertDialog(
      title: Text(l10n.notesEdit),
      content: TextField(
        key: const Key('note.editField'),
        controller: _controller,
        autofocus: true,
        minLines: 1,
        maxLines: 8,
      ),
      actions: [
        TextButton(onPressed: () => Navigator.of(context).pop(), child: Text(l10n.actionCancel)),
        FilledButton(
          onPressed: () => Navigator.of(context).pop(_controller.text.trim()),
          child: Text(l10n.actionSave),
        ),
      ],
    );
  }
}
