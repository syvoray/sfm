// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// The AI features of the Dart client against a running stack, where fakeai serves the five
/// roles; make smoke runs it as one of its steps. It reads SFM_SMOKE_URL, SFM_SMOKE_EMAIL,
/// SFM_SMOKE_PASSWORD (from the environment only, never printed), SFM_SMOKE_QUERY and
/// SFM_SMOKE_FILE, and prints `dart ai smoke ok`, or `dart ai smoke failed: <step>: <error>` and
/// exits with 1.
library;

import 'dart:async';
import 'dart:io';

import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/wav.dart';

Future<void> main() async {
  final env = Platform.environment;
  final url = env['SFM_SMOKE_URL'];
  final email = env['SFM_SMOKE_EMAIL'];
  final password = env['SFM_SMOKE_PASSWORD'];
  final query = env['SFM_SMOKE_QUERY'];
  final fileName = env['SFM_SMOKE_FILE'];
  if (url == null || email == null || password == null || query == null || fileName == null) {
    stderr.writeln(
      'dart ai smoke failed: setup: SFM_SMOKE_URL, SFM_SMOKE_EMAIL, SFM_SMOKE_PASSWORD, '
      'SFM_SMOKE_QUERY and SFM_SMOKE_FILE are needed',
    );
    exit(1);
  }
  final temp = await Directory.systemTemp.createTemp('sfm-ai-smoke');
  var step = 'features';
  try {
    await _smoke(Uri.parse(url), email, password, query, fileName, temp, (name) => step = name);
    stdout.writeln('dart ai smoke ok');
    exitCode = 0;
  } on Object catch (e) {
    stderr.writeln('dart ai smoke failed: $step: $e');
    exitCode = 1;
  } finally {
    temp.deleteSync(recursive: true);
  }
  exit(exitCode); // open sockets would keep the process alive
}

Future<void> _smoke(
  Uri base,
  String email,
  String password,
  String query,
  String fileName,
  Directory temp,
  void Function(String) step,
) async {
  final info = await SfmApi.probe(base);
  for (final feature in ['ai', 'ingestion', 'search', 'ask']) {
    _check(info.features.contains(feature), '$feature is not among ${info.features}');
  }

  step('login');
  final api = SfmApi(baseUrl: base, tokens: MemoryTokenStore());
  try {
    await api.auth.login(
      email: email,
      password: password,
      deviceName: 'dart-ai-smoke',
      platform: ApiPlatform.cli,
    );

    step('ai-status');
    final status = await api.ai.status();
    _check(status.roles.length == 5, '${status.roles.length} roles instead of 5');
    for (final role in status.roles) {
      _check(
        role.bound && role.available && role.locality.toString() == 'local',
        '${role.role} is not bound, available and local',
      );
    }

    step('admin');
    _check(
      (await api.ai.presets()).any((p) => p.id == 'openai-compatible'),
      'no openai-compatible preset',
    );
    _check((await api.ai.roles()).length == 5, 'not five roles');
    await api.ai.settings();
    final today = DateTime.now().toUtc();
    await api.ai.usage(from: today.subtract(const Duration(days: 6)), to: today);

    step('file');
    final found = await api.search.suggest(fileName.substring(0, 4));
    final file = found.where((f) => f.name == fileName).firstOrNull;
    _check(file != null, '$fileName is not among the suggestions');
    final id = file!.id;
    await _until(
      () async {
        final f = await api.files.file(id);
        return f.pipeline?.status.toString() == 'ready' && f.analysis != null;
      },
      'the file was not analysed',
      every: const Duration(seconds: 2),
      within: const Duration(seconds: 120),
    );

    step('text-note');
    final stamp = DateTime.now().toUtc().toIso8601String();
    final text = await api.notes.addText(id, 'dart ai smoke $stamp');
    _check((await api.notes.list(id)).any((n) => n.id == text.id), 'the note is not in the list');
    await api.notes.update(text.id, 'dart ai smoke $stamp, corrected');
    await api.notes.delete(text.id);

    step('voice-note');
    final bytes = sineWav();
    final wav = File('${temp.path}/voice.wav')..writeAsBytesSync(bytes);
    final events = api.events();
    final transcribed = <String>{};
    final listening = events.events.listen((e) {
      if (e.type == 'note.updated' && e.data['transcript_status'] == 'done') {
        transcribed.add('${e.data['note_id']}');
      }
    });
    events.start();
    try {
      await _until(
        () async => events.connected,
        'the event stream did not connect',
        within: const Duration(seconds: 10),
      );
      final voice = await api.notes.addVoice(id, wav.path, language: 'en');
      _check(voice.transcriptStatus.toString() == 'pending', 'the voice note is not pending');
      await _until(
        () async => transcribed.contains(voice.id),
        'no note.updated with the transcript',
        within: const Duration(seconds: 60),
      );
      final listed = (await api.notes.list(id)).firstWhere((n) => n.id == voice.id);
      _check(listed.text.trim().isNotEmpty, 'the transcript is empty');
      final copy = File('${temp.path}/voice-copy.wav');
      await api.files.downloadTo(api.notes.audioUri(listed), copy.path);
      _check(_same(copy.readAsBytesSync(), bytes), 'the recording came back different');
      await api.notes.delete(voice.id);
    } finally {
      await listening.cancel();
      await events.stop();
    }

    step('search');
    final result = await api.search.search(ApiSearchRequest(query: query));
    _check(
      result.hits.any((h) => h.file.id == id && h.matches.isNotEmpty),
      'the file is not found with a passage',
    );

    step('similar');
    await api.search.similar(id);

    step('ask');
    final stream = await api.ask.ask(ApiAskRequest(question: query));
    final received = await stream.toList();
    _check(received.isNotEmpty && received.first is AskSources, 'the sources did not come first');
    final numbers = {for (final s in (received.first as AskSources).sources) s.number};
    final done = received.whereType<AskDone>().singleOrNull;
    _check(done != null, 'the answer did not end with done');
    _check(
      ['answered', 'no_sources'].contains(done!.done.outcome.toString()),
      'outcome ${done.done.outcome}',
    );
    _check(numbers.containsAll(done.done.citations), 'a citation is not among the sources');

    step('index');
    final index = await api.search.indexStatus();
    _check(
      ['ready', 'backfilling'].contains(index.state.toString()),
      'the index is ${index.state}',
    );

    step('queue-taxonomy');
    await api.admin.queueStats();
    _check((await api.ai.taxonomy()).categories.isNotEmpty, 'no category');
  } finally {
    api.close();
  }
}

void _check(bool ok, String problem) {
  if (!ok) {
    throw StateError(problem);
  }
}

bool _same(List<int> a, List<int> b) {
  if (a.length != b.length) {
    return false;
  }
  for (var i = 0; i < a.length; i++) {
    if (a[i] != b[i]) {
      return false;
    }
  }
  return true;
}

/// Asks [done] every [every] until it holds, for up to [within].
Future<void> _until(
  Future<bool> Function() done,
  String problem, {
  Duration every = const Duration(milliseconds: 200),
  required Duration within,
}) async {
  final end = DateTime.now().add(within);
  while (!await done()) {
    if (DateTime.now().isAfter(end)) {
      throw StateError('$problem in ${within.inSeconds} s');
    }
    await Future<void>.delayed(every);
  }
}
