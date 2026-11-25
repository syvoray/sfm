// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_app/src/ai/file_location.dart';
import 'package:sfm_app/src/ai/labels.dart';
import 'package:sfm_app/src/l10n/sfm_localizations.dart';
import 'package:sfm_core/sfm_core.dart';

void main() {
  final en = lookupSfmLocalizations(const Locale('en'));
  final pt = lookupSfmLocalizations(const Locale('pt'));

  test('categories: the default keys are translated, others use the taxonomy label, unknown '
      'ones the key', () {
    const taxonomy = [SfmTaxonomyCategory(key: 'pets', label: 'Pets')];
    expect(
      (categoryLabel(en, 'legal', taxonomy), categoryLabel(pt, 'legal', taxonomy)),
      ('Legal', 'Jurídico'),
    );
    expect(
      (categoryLabel(pt, 'pets', taxonomy), categoryLabel(pt, 'boats', taxonomy)),
      ('Pets', 'boats'),
    );
  });

  test('a passage opens the file at its page, its time or its note', () {
    expect(fileLocation('n1', locator: const SfmLocator(page: 3)), '/file/n1?tab=preview&page=3');
    expect(
      fileLocation(
        'n1',
        locator: const SfmLocator(
          start: Duration(milliseconds: 761000),
          end: Duration(milliseconds: 790000),
        ),
      ),
      '/file/n1?tab=preview&t=761000',
    );
    expect(
      fileLocation('n1', locator: const SfmLocator(noteId: 'nt1')),
      '/file/n1?tab=notes&note=nt1',
    );
    expect(
      (fileLocation('n1'), fileLocation('n1', locator: const SfmLocator())),
      ('/file/n1', '/file/n1'),
    );
  });

  test('positions and percentages', () {
    expect(
      (
        formatPosition(const Duration(seconds: 5)),
        formatPosition(const Duration(milliseconds: 754000)),
      ),
      ('0:05', '12:34'),
    );
    expect(formatPosition(const Duration(hours: 1, minutes: 2, seconds: 3)), '1:02:03');
    expect((formatPercent(0.62, 'en'), formatPercent(0.627, 'pt')), ('62%', '63%'));
  });

  test('where the AI runs', () {
    SfmAiOriginSummary origin(SfmAiOriginKind kind, List<String> providers) =>
        SfmAiOriginSummary(kind: kind, providers: providers, attention: false);
    expect(originText(en, origin(SfmAiOriginKind.local, ['Local AI'])), 'AI: local · Local AI');
    expect(
      originText(en, origin(SfmAiOriginKind.external, ['OpenRouter', 'OpenAI'])),
      'AI: external · 2 providers',
    );
    expect(
      originText(pt, origin(SfmAiOriginKind.mixed, ['OpenRouter', 'vLLM'])),
      'IA: local e externa',
    );
    expect(originText(pt, origin(SfmAiOriginKind.off, const [])), 'IA: desligada');
  });

  test('pipeline states name the role they wait for', () {
    const vision = SfmPipelineSummary(
      SfmPipelinePhase.waitingModel,
      role: SfmAiRole.vision,
      stage: 'describe',
      reason: 'model:vision',
    );
    expect(
      (pipelineText(en, vision), pipelineText(pt, vision)),
      ('Waiting for the vision model', 'Aguardando modelo de visão'),
    );
    expect(
      pipelineText(pt, const SfmPipelineSummary(SfmPipelinePhase.noModel, role: SfmAiRole.asr)),
      'Sem modelo de transcrição configurado',
    );
    expect(pipelineText(en, const SfmPipelineSummary(SfmPipelinePhase.analyzing)), 'Analyzing');
    expect(
      (
        stageReasonText(en, 'unparseable'),
        stageReasonText(en, 'model:vision'),
        stageReasonText(en, 'quantum'),
      ),
      ('The file could not be read.', 'Waiting for the vision model', 'Reason: quantum'),
    );
  });

  test('degraded notices and passage places', () {
    expect(
      degradedText(en, const SfmDegraded(SfmDegradedCode.denseIncomplete, coverage: 0.62), 'en'),
      'Part of your files is not in the semantic index yet (62% done).',
    );
    expect(
      degradedText(pt, const SfmDegraded(SfmDegradedCode.rerankUnavailable), 'pt'),
      'Resultados numa ordem mais simples: o modelo de ordenação está indisponível.',
    );
    expect(locatorText(pt, SfmMatchKind.content, const SfmLocator(page: 3)), 'pág. 3');
    expect(
      locatorText(
        en,
        SfmMatchKind.transcript,
        const SfmLocator(start: Duration(milliseconds: 761000)),
      ),
      '12:41',
    );
    expect(locatorText(en, SfmMatchKind.note, const SfmLocator(noteId: 'n1')), 'your note');
  });

  test('every role, role reason, category, data kind and degraded code has its words', () {
    expect(
      [for (final r in SfmAiRole.values) roleNoun(en, r)],
      ['text', 'vision', 'speech', 'embedding', 'ranking'],
    );
    expect(
      [for (final r in SfmAiRole.values) roleTitle(pt, r)],
      [
        'Análise e respostas',
        'Imagens e vídeo',
        'Transcrição de fala',
        'Busca semântica',
        'Ordenação dos resultados',
      ],
    );
    expect(
      [
        for (final reason in [
          'not_configured',
          'connection_disabled',
          'external_denied',
          'needs_confirmation',
          'connection_down',
          'model_missing',
          'model_failing',
          'probe_pending',
          'probe_failed',
          'quantum',
        ])
          roleReasonText(en, reason),
      ],
      [
        'Not set up',
        'Connection turned off',
        'This server does not allow external providers',
        'An administrator must confirm the external provider',
        'Provider unreachable',
        'The provider no longer offers the model',
        'The model keeps failing',
        'Being tested',
        'Failed its capability test',
        'Unavailable',
      ],
    );
    const keys = [
      'finance',
      'legal',
      'identity',
      'work',
      'education',
      'health',
      'home',
      'travel',
      'personal',
      'media',
      'tech',
      'reference',
      'other',
    ];
    // The taxonomy's labels lose to the app's words for the default keys.
    final renamed = [for (final k in keys) SfmTaxonomyCategory(key: k, label: k.toUpperCase())];
    expect(
      [for (final k in keys) categoryLabel(en, k, renamed)],
      [
        'Finance',
        'Legal',
        'Identity',
        'Work',
        'Education',
        'Health',
        'Home',
        'Travel',
        'Personal',
        'Media',
        'Technology',
        'Reference',
        'Other',
      ],
    );
    expect(
      [for (final k in SfmAiDataKind.values) dataKindText(en, k)],
      [
        'the text of your files',
        'your notes',
        'your questions in Ask, with the passages found',
        'images and scanned pages',
        'video frames',
        'audio and voice notes',
        'passages of your files',
        'your searches',
        'the passages your searches find',
        'other data',
      ],
    );
    expect(
      [
        for (final code in [
          SfmDegradedCode.embedUnavailable,
          SfmDegradedCode.reindexing,
          SfmDegradedCode.unknown,
        ])
          degradedText(en, SfmDegraded(code), 'en'),
      ],
      [
        'Searching by words only: the semantic search model is unavailable.',
        'The index is being rebuilt; for now the search is by words only.',
        'Search is running with reduced quality.',
      ],
    );
    expect(
      degradedText(pt, const SfmDegraded(SfmDegradedCode.denseIncomplete), 'pt'),
      'Parte dos seus arquivos ainda não está no índice semântico (0% feito).',
    );
  });

  test('the other pipeline states, stage reasons and origins', () {
    String pipeline(SfmPipelinePhase phase, [SfmAiRole? role]) =>
        pipelineText(en, SfmPipelineSummary(phase, role: role));
    expect(
      [
        pipeline(SfmPipelinePhase.waitingBudget, SfmAiRole.chat),
        pipeline(SfmPipelinePhase.ready),
        pipeline(SfmPipelinePhase.failed),
        pipeline(SfmPipelinePhase.waitingModel), // no role known: partly processed
        pipeline(SfmPipelinePhase.noModel),
        pipeline(SfmPipelinePhase.waitingBudget),
      ],
      [
        "Today's AI budget is used up (text)",
        'Ready',
        'Partly processed',
        'Partly processed',
        'Partly processed',
        'Partly processed',
      ],
    );
    expect(
      [
        for (final reason in [
          'too_large',
          'unsupported',
          'no_audio',
          'prompt_too_long',
          'invalid_output',
          'retry',
          'error',
          'nomodel:asr',
          'budget:embed',
          'model:robot',
          'models:vision',
        ])
          stageReasonText(en, reason),
      ],
      [
        'The file is too large to analyze.',
        'This format is not analyzed.',
        'There is no audio track.',
        'Too long for the model.',
        'The model gave an invalid answer.',
        'It will be tried again.',
        'Something went wrong.',
        'No speech model set up',
        "Today's AI budget is used up (embedding)",
        'Reason: model:robot',
        'Reason: models:vision',
      ],
    );
    SfmAiOriginSummary origin(SfmAiOriginKind kind, List<String> providers) =>
        SfmAiOriginSummary(kind: kind, providers: providers, attention: false);
    expect(
      [
        originText(en, origin(SfmAiOriginKind.local, ['vLLM', 'llama.cpp'])),
        originText(en, origin(SfmAiOriginKind.local, const [])),
        originText(pt, origin(SfmAiOriginKind.external, ['OpenRouter'])),
      ],
      ['AI: local · 2 providers', 'AI: local', 'IA: externa · OpenRouter'],
    );
  });

  test('kinds of sensitive content', () {
    expect(
      [for (final s in SfmSensitivity.values) sensitivityText(pt, s)],
      ['', 'Pessoal', 'Financeiro', 'Saúde', 'Credenciais'],
    );
  });

  test('passage places without a page or time, and a note before its time', () {
    expect(locatorText(en, SfmMatchKind.card, const SfmLocator(page: 2)), 'name and summary');
    expect(locatorText(en, SfmMatchKind.content, const SfmLocator()), '');
    expect(
      locatorText(en, SfmMatchKind.visual, const SfmLocator(start: Duration(seconds: 7))),
      '0:07',
    );
    expect(
      locatorText(en, SfmMatchKind.content, const SfmLocator(noteId: 'n1', page: 1)),
      'your note',
    );
    expect(
      fileLocation(
        'n1',
        locator: const SfmLocator(noteId: 'nt 1', start: Duration(seconds: 9)),
      ),
      '/file/n1?tab=notes&note=nt+1',
    );
    expect(
      (formatPosition(const Duration(hours: 10)), formatPosition(const Duration(seconds: 3599))),
      ('10:00:00', '59:59'),
    );
  });
}
