// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// The AI screens with real fonts, in Portuguese, over the sample collection of the mockups
/// (spec §14.3): written by make apps-reference-images, never compared (apps-test leaves the
/// reference tag out). They are what the owner compares with the mockups.
@Tags(['reference'])
library;

import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_api/wav.dart';
import 'package:sfm_app/sfm_app.dart';
import 'package:sfm_ui/testing.dart';

import '../support/harness.dart';

const _phone = Size(390, 844);
const _desktop = Size(1440, 900);

const Map<String, Object?> _ready = {
  'version_id': 'v1',
  'status': 'ready',
  'stages': <String, Object?>{},
};

Map<String, Object?> _analysis({
  required String title,
  required String summary,
  required String category,
  required String docType,
  List<String> people = const [],
  List<String> places = const [],
  List<Map<String, Object?>> keyDates = const [],
  List<Map<String, Object?>> amounts = const [],
}) => {
  'version_id': 'v1',
  'title': title,
  'summary': summary,
  'category': category,
  'doc_type': docType,
  'language': 'pt-BR',
  'entities': {
    'people': people,
    'organizations': <Object?>[],
    'places': places,
    'products': <Object?>[],
  },
  'key_dates': keyDates,
  'amounts': amounts,
  'sensitivity': 'personal',
  'suggested_name': '',
  'confidence': 0.92,
  'model': 'fake-chat',
  'user_fields': <Object?>[],
  'updated_at': '2026-11-22T10:06:00Z',
};

typedef _Sample = ({AppHarness h, FakeNode contract, FakeNode video, FakeNode meeting});

/// The collection of the mockups: the lease with its analysis, tags (aluguel and 2023 from the
/// user, reajuste from the AI), a text note and a 42 s voice note; the move-in video with the
/// clause read aloud at 12:41; the meeting still being analysed, with a note. Signed in as the
/// admin, every role bound locally unless [bound] is false, in Portuguese and in the theme asked
/// for.
Future<_Sample> _sample(WidgetTester tester, {bool dark = false, bool bound = true}) async {
  final h = await AppHarness.create(tester, features: aiFeatures);
  final server = h.server;
  if (bound) {
    server.bindAllRolesLocally();
  }
  final me = h.account!;
  final contract = server.seedFile(
    me,
    me.rootId,
    'contrato-aluguel.pdf',
    [37, 80, 68, 70],
    mime: 'application/pdf',
    pipeline: _ready,
  );
  final video = server.seedFile(
    me,
    me.rootId,
    'vistoria.mp4',
    [0, 0, 0, 24],
    mime: 'video/mp4',
    pipeline: _ready,
  );
  final meeting = server.seedFile(
    me,
    me.rootId,
    'reuniao-12-11.m4a',
    [0, 0, 0, 32],
    mime: 'audio/mp4',
    pipeline: {
      'version_id': 'v1',
      'status': 'processing',
      'stages': {
        'analyze': {'state': 'running', 'updated_at': '2026-11-22T12:00:00Z'},
      },
    },
  );
  server
    ..setAnalysis(
      contract.id,
      _analysis(
        title: 'Contrato de locação do apartamento',
        summary: 'Contrato de locação do apto da praia, com reajuste anual pelo IGP-M.',
        category: 'legal',
        docType: 'contrato',
        people: ['Ana Souza', 'Carlos Lima'],
        places: ['Santos'],
        keyDates: [
          {'date': '2023-02-01', 'label': 'início da locação'},
        ],
        amounts: [
          {'value': 2300.0, 'currency': 'BRL', 'label': 'aluguel mensal'},
        ],
      ),
    )
    ..setAnalysis(
      video.id,
      _analysis(
        title: 'Vistoria de entrada do apartamento',
        summary: 'Vídeo da vistoria de entrada, cômodo por cômodo.',
        category: 'home',
        docType: 'vistoria',
      ),
    )
    ..setAnalysis(
      meeting.id,
      _analysis(
        title: 'Reunião com a imobiliária',
        summary: 'Conversa sobre a renovação e a pintura.',
        category: 'work',
        docType: 'reunião',
      ),
    )
    ..setAiTags(contract.id, ['reajuste'])
    ..setChunks(contract.id, const [
      FakeChunk(
        kind: 'content',
        text:
            'Cláusula 5ª — Do reajuste: o aluguel será reajustado a cada 12 meses pelo IGP-M, '
            'a partir de 2023.',
        page: 3,
      ),
    ])
    ..setChunks(video.id, const [
      FakeChunk(
        kind: 'transcript',
        text: '…o reajuste anual será pelo IGP-M…',
        startMs: 761000,
        endMs: 790000,
      ),
    ])
    ..inferredFilters = {
      'date': {'field': 'created_at', 'from': '2023-01-01T00:00:00Z', 'to': '2023-12-31T23:59:59Z'},
    };
  await tester.runAsync(() async {
    final api = h.api();
    await api.tags.setFileTags(contract.id, [
      ApiTagInput(name: 'aluguel', source: ApiTagSource.user),
      ApiTagInput(name: '2023', source: ApiTagSource.user),
      ApiTagInput(name: 'reajuste', source: ApiTagSource.ai),
    ]);
    await api.notes.addText(contract.id, 'Pedir a vistoria de saída antes de devolver as chaves.');
    server.advance(const Duration(minutes: 1));
    final memo = File('${h.dir.path}/memo.wav')
      ..writeAsBytesSync(sineWav(duration: const Duration(seconds: 42)));
    final voice = await api.notes.addVoice(contract.id, memo.path);
    server.finishTranscription(voice.id, 'esse é o contrato do apartamento da praia');
    await api.notes.addText(meeting.id, 'lembrar de renegociar o reajuste em março');
    await h.cache.putSetting('settings.locale', 'pt');
    await h.cache.putSetting('settings.theme', dark ? 'dark' : 'light');
  });
  return (h: h, contract: contract, video: video, meeting: meeting);
}

Future<void> _shot(WidgetTester tester, String name) =>
    expectLater(find.byType(SfmApp), matchesGoldenFile('$name.png'));

/// A reference test with real shadows from its first frame: flutter_test draws them as solid
/// outlines so that compared images stay stable, and these are looked at, not compared. The
/// default comes back before the test ends, as the binding checks.
void _reference(String description, Future<void> Function(WidgetTester tester) body) =>
    testWidgets(description, (tester) async {
      debugDisableShadows = false;
      try {
        await body(tester);
      } finally {
        debugDisableShadows = true;
      }
    });

void main() {
  setUpAll(loadReferenceFonts);

  _reference('home on a phone, with where the AI runs', (tester) async {
    final s = await _sample(tester);
    await s.h.pump(tester, size: _phone);
    await _shot(tester, 'ai_home_phone_light');
  });

  _reference('search results on a phone, with an inferred filter', (tester) async {
    final s = await _sample(tester);
    await s.h.pump(
      tester,
      location: Uri(
        path: '/search',
        queryParameters: {'q': 'onde falo do reajuste do aluguel em 2023'},
      ).toString(),
      size: _phone,
    );
    await _shot(tester, 'ai_search_phone_light');
  });

  _reference('the insights of a file on a desktop', (tester) async {
    final s = await _sample(tester);
    await s.h.pump(tester, location: '/file/${s.contract.id}?tab=insights', size: _desktop);
    await _shot(tester, 'ai_file_insights_desktop_light');
  });

  _reference('the notes of a file on a desktop, dark', (tester) async {
    final s = await _sample(tester, dark: true);
    await s.h.pump(tester, location: '/file/${s.contract.id}?tab=notes', size: _desktop);
    await _shot(tester, 'ai_file_notes_desktop_dark');
  });

  _reference('the AI setup on a desktop: the reference recipe at step 3, tested', (tester) async {
    final s = await _sample(tester, bound: false);
    await s.h.pump(tester, location: '/admin/ai/setup', size: _desktop);
    Future<void> tapKey(String key) async {
      await tester.ensureVisible(find.byKey(Key(key)));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(Key(key)));
      await tester.pumpAndSettle();
    }

    await tapKey('wizard.recipe.reference');
    await tapKey('wizard.next');
    for (var n = 0; n < 4; n++) {
      await tapKey('wizard.slot.$n.connect');
    }
    await tapKey('wizard.next');
    await tapKey('wizard.bind');
    // Back to the top: tapping the button scrolled the connections out of sight.
    final list = find.ancestor(
      of: find.byKey(const Key('wizard.bind')),
      matching: find.byType(Scrollable),
    );
    tester.state<ScrollableState>(list.first).position.jumpTo(0);
    await tester.pumpAndSettle();
    await _shot(tester, 'ai_setup_desktop_light');
  });

  _reference('an answer with two citations on a phone, dark', (tester) async {
    final s = await _sample(tester, dark: true);
    final note = s.h.server.notesOf(s.meeting.id).single;
    s.h.server.askScript = FakeAskScript(
      sources: [
        {
          'number': 1,
          'node_id': s.contract.id,
          'chunk_id': '${s.contract.id}:c0',
          'file_name': 'contrato-aluguel.pdf',
          'kind': 'content',
          'text':
              'Cláusula 5ª — Do reajuste: o aluguel será reajustado a cada 12 meses pelo IGP-M.',
          'locator': {'page': 3},
        },
        {
          'number': 2,
          'node_id': s.video.id,
          'chunk_id': '${s.video.id}:c0',
          'file_name': 'vistoria.mp4',
          'kind': 'transcript',
          'text': '…o reajuste anual será pelo IGP-M…',
          'locator': {'start_ms': 761000, 'end_ms': 790000},
        },
        {
          'number': 3,
          'node_id': s.meeting.id,
          'chunk_id': 'note:${note.id}',
          'file_name': 'reuniao-12-11.m4a',
          'kind': 'note',
          'text': note.text,
          'locator': {'note_id': note.id},
        },
      ],
      deltas: [
        'O aluguel é reajustado uma vez por ano, pelo IGP-M, ',
        'como diz a cláusula 5ª do contrato [1]. ',
        'Na vistoria de entrada isso foi lido em voz alta [2].',
      ],
      citations: [1, 2],
    );
    await s.h.pump(
      tester,
      location: Uri(
        path: '/ask',
        queryParameters: {'q': 'como é o reajuste do aluguel?'},
      ).toString(),
      size: _phone,
    );
    await tester.pumpAndSettle();
    await _shot(tester, 'ai_ask_phone_dark');
  });
}
