// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_api/wav.dart';
import 'package:test/test.dart';

import 'support.dart';

Map<String, Object?> analysisJson({String category = 'legal'}) => {
  'version_id': 'v1',
  'title': 'Contrato de locação',
  'summary': 'Aluguel do apartamento da praia.',
  'category': category,
  'doc_type': 'contrato',
  'language': 'pt-BR',
  'entities': {
    'people': ['Ana Souza'],
    'organizations': <Object?>[],
    'places': ['Santos'],
    'products': <Object?>[],
  },
  'key_dates': <Object?>[],
  'amounts': <Object?>[],
  'sensitivity': 'personal',
  'suggested_name': 'contrato-locacao.pdf',
  'confidence': 0.92,
  'model': 'fake-chat',
  'user_fields': <Object?>[],
  'updated_at': '2026-11-22T10:06:00Z',
};

void main() {
  late SfmFakeServer server;
  late FakeAccount admin;
  late SfmApi api;
  late Directory dir;
  setUp(() async {
    server = SfmFakeServer();
    admin = server.seedAdmin();
    api = apiFor(server, MemoryTokenStore());
    await signIn(api);
    dir = await Directory.systemTemp.createTemp('sfm-notes');
  });
  tearDown(() async {
    api.close();
    await server.close();
    await dir.delete(recursive: true);
  });

  String wavFile(String name, {Duration duration = const Duration(seconds: 2)}) =>
      (File('${dir.path}/$name')..writeAsBytesSync(sineWav(duration: duration))).path;

  test('the file carries its analysis and the folder listing its files', () async {
    final docs = server.seedFolder(admin, admin.rootId, 'Docs');
    final a = server.seedFile(admin, docs.id, 'contrato.pdf', [1], mime: 'application/pdf');
    server.setAnalysis(a.id, analysisJson());
    final file = await api.files.file(a.id);
    expect((file.analysis!.title, file.category), ('Contrato de locação', 'legal'));
    expect((await api.nodes.children(docs.id)).items.single.file!.analysis!.category, 'legal');
  });

  test('corrections become user fields and are checked against the taxonomy', () async {
    final a = server.seedFile(admin, admin.rootId, 'contrato.pdf', [1], mime: 'application/pdf');
    server.setAnalysis(a.id, analysisJson());
    final fixed = await api.ai.correctAnalysis(
      a.id,
      ApiAnalysisPatch(title: 'Meu contrato', category: 'home'),
    );
    expect((fixed.title, fixed.category), ('Meu contrato', 'home'));
    expect(fixed.userFields.map((f) => f.toString()), ['category', 'title']);
    expect((await api.files.file(a.id)).category, 'home');
    await expectLater(
      api.ai.correctAnalysis(a.id, ApiAnalysisPatch(category: 'nope')),
      throwsA(apiError(SfmErrorKind.invalid, 'unknown_category')),
    );
    final dismissed = await api.ai.correctAnalysis(a.id, ApiAnalysisPatch(suggestedName: ''));
    expect(dismissed.suggestedName, '');
    expect(dismissed.userFields.map((f) => f.toString()), ['category', 'suggested_name', 'title']);
  });

  test(
    'text and transcript are null until they exist, and reanalysis is asked with its scope',
    () async {
      final a = server.seedFile(admin, admin.rootId, 'reuniao.m4a', [1], mime: 'audio/mp4');
      expect((await api.ai.fileText(a.id), await api.ai.transcript(a.id)), (null, null));
      server.setTranscript(a.id, [(0, 12306, 'bom dia'), (761000, 790000, 'o reajuste anual')]);
      final t = (await api.ai.transcript(a.id))!;
      expect(t.language, 'pt');
      expect(t.segments.map((s) => (s.startMs, s.text)), [
        (0, 'bom dia'),
        (761000, 'o reajuste anual'),
      ]);
      server.setExtractedText(a.id, ['Página um', 'Página dois'], truncated: true);
      final text = (await api.ai.fileText(a.id))!;
      expect(text.pages.map((p) => p.page), [1, 2]);
      expect(text.truncated, isTrue);
      await api.ai.reanalyze(a.id);
      await api.ai.reanalyze(a.id, everything: true);
      expect(server.reanalyzed, ['${a.id}:analysis', '${a.id}:all']);
      expect(server.requests.lastWhere((r) => r.uri.path.endsWith('/reanalyze')).json(), {
        'scope': 'all',
      });
    },
  );

  test('everyone reads the taxonomy, admins replace it, and a repeated key is refused', () async {
    final taxonomy = await api.ai.taxonomy();
    expect(
      (taxonomy.categories.length, taxonomy.categories.first.key, taxonomy.categories.last.key),
      (13, 'finance', 'other'),
    );
    final stored = await api.ai.replaceTaxonomy(
      ApiTaxonomy(
        categories: [
          ApiTaxonomyCategory(key: 'finance', label: 'Money'),
          ApiTaxonomyCategory(key: 'other', label: 'Other'),
        ],
      ),
    );
    expect(stored.categories.map((c) => c.label), ['Money', 'Other']);
    await expectLater(
      api.ai.replaceTaxonomy(
        ApiTaxonomy(
          categories: [
            ApiTaxonomyCategory(key: 'a', label: 'A'),
            ApiTaxonomyCategory(key: 'a', label: 'B'),
          ],
        ),
      ),
      throwsA(apiError(SfmErrorKind.invalid, 'invalid_taxonomy')),
    );
  });

  test('text notes are listed oldest first, edited, deleted, and a blank one is refused', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final first = await api.notes.addText(a.id, 'primeira');
    server.advance(const Duration(seconds: 1));
    await api.notes.addText(a.id, 'segunda');
    expect((await api.notes.list(a.id)).map((n) => n.text), ['primeira', 'segunda']);
    expect((await api.notes.update(first.id, 'corrigida')).text, 'corrigida');
    expect((await api.files.file(a.id)).notesCount, 2);
    await api.notes.delete(first.id);
    expect((await api.notes.list(a.id)).map((n) => n.text), ['segunda']);
    expect((await api.files.file(a.id)).notesCount, 1);
    await expectLater(
      api.notes.addText(a.id, '   '),
      throwsA(apiError(SfmErrorKind.invalid, 'empty_note')),
    );
  });

  test('server-info announces the voice note limit together with ingestion', () async {
    expect((await api.serverInfo()).limits.containsKey('note_max_duration_ms'), isFalse);
    server
      ..features = ['files', 'ai', 'ingestion']
      ..maxNoteDurationMs = 120000;
    expect((await api.serverInfo()).limits['note_max_duration_ms'], 120000);
  });

  test('mass reanalysis is estimated with dry_run true, queued only with dry_run false, '
      'and only for admins', () async {
    final a = server.seedFile(admin, admin.rootId, 'contrato.pdf', [1], mime: 'application/pdf');
    server.seedFile(admin, admin.rootId, 'foto.jpg', [1], mime: 'image/jpeg');
    server.setAnalysis(a.id, analysisJson());
    final all = await api.ai.reanalyzeFiles(dryRun: true);
    expect(
      (all.files, all.calls, all.inputTokens, all.external_, all.queued),
      (2, 2, 4000, false, null),
    );
    expect(server.reanalyzed, isEmpty);
    final legal = await api.ai.reanalyzeFiles(category: 'legal', dryRun: false);
    expect((legal.files, legal.queued), (1, 1));
    expect(server.reanalyzed, ['${a.id}:analysis']);
    expect(server.requests.lastWhere((r) => r.uri.path == '/v1/admin/reanalyze').json(), {
      'category': 'legal',
      'dry_run': false,
    });
    server.seedUser(email: 'reader@example.com');
    final reader = apiFor(server, MemoryTokenStore());
    addTearDown(reader.close);
    await reader.auth.login(
      email: 'reader@example.com',
      password: SfmFakeServer.defaultPassword,
      deviceName: 'test',
      platform: ApiPlatform.linux,
    );
    await expectLater(
      reader.ai.reanalyzeFiles(dryRun: true),
      throwsA(apiError(SfmErrorKind.forbidden, 'forbidden')),
    );
  });

  test(
    'a mass reanalysis body without dry_run only estimates, as the contract defaults it to true',
    () async {
      server.seedFile(admin, admin.rootId, 'a.txt', [1]);
      final tokens = MemoryTokenStore();
      final second = apiFor(server, tokens);
      addTearDown(second.close);
      await signIn(second);
      final dio = Dio(BaseOptions(baseUrl: 'http://fake.test', validateStatus: (_) => true))
        ..httpClientAdapter = server.adapter();
      final res = await dio.post<Object?>(
        '/v1/admin/reanalyze',
        data: <String, Object?>{},
        options: Options(
          headers: {'Authorization': 'Bearer ${(await tokens.read())!.accessToken}'},
        ),
      );
      final body = res.data! as Map;
      expect((res.statusCode, body['files'], body.containsKey('queued')), (200, 1, false));
      expect(server.reanalyzed, isEmpty);
    },
  );

  test(
    'a voice note goes as multipart with the language first, and is transcribed later',
    () async {
      final a = server.seedFile(admin, admin.rootId, 'contrato.pdf', [1], mime: 'application/pdf');
      final path = wavFile('memo.wav');
      final progress = <int>[];
      final note = await api.notes.addVoice(
        a.id,
        path,
        language: 'pt-BR',
        onProgress: (sent, total) => progress.add(sent),
      );
      expect(
        (note.kind.toString(), note.transcriptStatus.toString(), note.durationMs),
        ('voice', 'pending', 2000),
      );
      expect(progress, isNotEmpty);
      final stored = server.note(note.id)!;
      expect((stored.language, stored.mime), ('pt-BR', 'audio/wav'));
      expect(stored.audio, File(path).readAsBytesSync());
      final body = latin1.decode(
        server.requests.lastWhere((r) => r.method == 'POST' && r.uri.path.endsWith('/notes')).body,
      );
      expect(body, contains('filename="note.wav"'));
      expect(body.indexOf('name="language"'), lessThan(body.indexOf('name="audio"')));
      server.finishTranscription(note.id, 'esse é o contrato do apartamento');
      final listed = (await api.notes.list(a.id)).single;
      expect(
        (listed.text, listed.transcriptStatus.toString()),
        ('esse é o contrato do apartamento', 'done'),
      );
    },
  );

  test('the recording is served by its signed URL, which opens no other note', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final path = wavFile('memo.wav');
    final one = await api.notes.addVoice(a.id, path);
    final two = await api.notes.addVoice(a.id, path);
    final url = api.notes.audioUri(one);
    expect(url.toString(), startsWith('http://fake.test/v1/notes/${one.id}/audio?t='));
    final anonymous = Dio(BaseOptions(validateStatus: (_) => true))
      ..httpClientAdapter = server.adapter();
    final res = await anonymous.getUri<List<int>>(
      url,
      options: Options(responseType: ResponseType.bytes),
    );
    expect(res.statusCode, 200);
    expect(res.data, File(path).readAsBytesSync());
    expect(
      (await anonymous.getUri<Object?>(url.replace(path: '/v1/notes/${two.id}/audio'))).statusCode,
      404,
    );
    expect(
      () => api.notes.audioUri(
        ApiNote.fromJson({...one.toJson(), 'kind': 'text', 'audio_url': null}),
      ),
      throwsStateError,
    );
  });

  test('recordings that are not WAV or too long are refused, '
      'and without asr a note waits for no model', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final junk = (File('${dir.path}/junk.wav')..writeAsBytesSync(List.filled(100, 7))).path;
    await expectLater(
      api.notes.addVoice(a.id, junk),
      throwsA(apiError(SfmErrorKind.invalid, 'audio_unreadable')),
    );
    server.maxNoteDurationMs = 1000;
    final long = wavFile('long.wav');
    await expectLater(
      api.notes.addVoice(a.id, long),
      throwsA(apiError(SfmErrorKind.invalid, 'recording_too_long')),
    );
    server
      ..maxNoteDurationMs = 600000
      ..asrBound = false;
    expect((await api.notes.addVoice(a.id, long)).transcriptStatus.toString(), 'no_model');
  });

  test('every page of notes is listed, and a voice note needs its recording', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    for (var i = 0; i < 55; i++) {
      await api.notes.addText(a.id, 'nota $i');
    }
    final notes = await api.notes.list(a.id);
    expect((notes.length, notes.first.text, notes.last.text), (55, 'nota 0', 'nota 54'));
    await expectLater(
      api.call(
        () => api.authed.post<Object?>(
          '/v1/files/${a.id}/notes',
          data: FormData.fromMap({'language': 'pt'}),
        ),
      ),
      throwsA(apiError(SfmErrorKind.invalid, 'missing_audio')),
    );
  });

  test(
    'a file that is not there is an error, not a missing text; an empty correction too',
    () async {
      await expectLater(
        api.ai.fileText('018f3b5e-7c1a-7000-8000-0000000000ff'),
        throwsA(apiError(SfmErrorKind.notFound, 'file_not_found')),
      );
      final a = server.seedFile(admin, admin.rootId, 'contrato.pdf', [1], mime: 'application/pdf');
      await expectLater(
        api.ai.correctAnalysis(a.id, ApiAnalysisPatch()),
        throwsA(apiError(SfmErrorKind.invalid, 'empty_correction')),
      );
    },
  );

  test('note changes reach the event stream as note.updated', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final stream = api.events()..start();
    addTearDown(stream.stop);
    await until(() => server.openEventStreams == 1);
    final next = stream.events.firstWhere((e) => e.type == 'note.updated');
    final note = await api.notes.addText(a.id, 'olá');
    expect((await next).data, {'node_id': a.id, 'note_id': note.id, 'transcript_status': ''});
  });
}
