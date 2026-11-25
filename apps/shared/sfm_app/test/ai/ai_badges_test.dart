// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_app/sfm_app.dart';
import 'package:sfm_app/src/ai/file_badges.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

class _Live extends PipelineStatusStore {
  _Live(this.live);

  final Map<String, SfmPipeline> live;

  @override
  Map<String, SfmPipeline> build() => live;
}

SfmFile _file({String? category, int notes = 0, SfmPipeline? pipeline}) => SfmFile(
  id: 'f',
  spaceId: 's',
  parentId: 'p',
  name: 'a.pdf',
  path: '/a.pdf',
  size: 1,
  mime: 'application/pdf',
  sha256: 'x',
  versionId: 'v',
  versionNo: 1,
  category: category,
  createdAt: DateTime.utc(2026),
  updatedAt: DateTime.utc(2026),
  favorite: false,
  tags: const [],
  contentUrl: Uri.parse('http://x/c'),
  pipeline: pipeline,
  notesCount: notes,
);

SfmPipeline _pipeline(SfmPipelineStatus status, {String? state, String? reason}) => SfmPipeline(
  versionId: 'v',
  status: status,
  stages: {
    if (state != null)
      'describe': SfmPipelineStage(state: state, reason: reason, updatedAt: DateTime.utc(2026)),
  },
);

Future<void> _pump(
  WidgetTester tester,
  Widget Function(BuildContext) build, {
  Map<String, SfmPipeline> live = const {},
  List<SfmTaxonomyCategory> taxonomy = const [],
}) async {
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        pipelineStatusProvider.overrideWith(() => _Live(live)),
        taxonomyProvider.overrideWith((ref) async => taxonomy),
      ],
      child: MaterialApp(
        localizationsDelegates: [
          SfmLocalizations.delegate,
          ...GlobalMaterialLocalizations.delegates,
        ],
        home: Scaffold(body: Builder(builder: build)),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

SfmStatusBadge _badge(WidgetTester tester) =>
    tester.widget<SfmStatusBadge>(find.byKey(const Key('pipeline.state')));

void main() {
  testWidgets('category and notes badges show only with a category and with notes', (tester) async {
    late BuildContext context;
    await _pump(tester, (c) {
      context = c;
      return Column(
        children: [
          ?categoryBadge(c, _file(category: 'pets')),
          ?notesCountBadge(c, _file(notes: 2)),
        ],
      );
    }, taxonomy: const [SfmTaxonomyCategory(key: 'pets', label: 'Pets')]);
    expect(find.text('Pets'), findsOneWidget);
    expect(find.text('2 notes'), findsOneWidget);
    expect(find.byIcon(Icons.sticky_note_2_outlined), findsOneWidget);
    expect((categoryBadge(context, _file()), notesCountBadge(context, _file())), (null, null));
  });

  testWidgets('lists show no state for a ready file or a file without a pipeline', (tester) async {
    late BuildContext context;
    await _pump(tester, (c) {
      context = c;
      return const SizedBox.shrink();
    });
    expect(aiPipelineBadge(context, _file()), isNull);
    expect(aiPipelineBadge(context, _file(pipeline: _pipeline(SfmPipelineStatus.ready))), isNull);
    expect(
      aiPipelineBadge(context, _file(pipeline: _pipeline(SfmPipelineStatus.processing))),
      isA<PipelineStateBadge>(),
    );
  });

  testWidgets('each state has its tone and icon; ready shows only when asked', (tester) async {
    for (final (pipeline, label, tone, icon) in [
      (_pipeline(SfmPipelineStatus.processing), 'Analyzing', SfmTone.info, Icons.hourglass_top),
      (
        _pipeline(SfmPipelineStatus.partial, state: 'waiting_model', reason: 'model:asr'),
        'Waiting for the speech model',
        SfmTone.warning,
        Icons.schedule,
      ),
      (
        _pipeline(SfmPipelineStatus.partial, state: 'no_model', reason: 'nomodel:vision'),
        'No vision model set up',
        SfmTone.warning,
        Icons.block,
      ),
      (
        _pipeline(SfmPipelineStatus.partial, state: 'waiting_budget', reason: 'budget:chat'),
        "Today's AI budget is used up (text)",
        SfmTone.warning,
        Icons.savings_outlined,
      ),
      (
        _pipeline(SfmPipelineStatus.partial, state: 'failed', reason: 'unparseable'),
        'Partly processed',
        SfmTone.warning,
        Icons.warning_amber,
      ),
      (_pipeline(SfmPipelineStatus.ready), 'Ready', SfmTone.success, Icons.check),
    ]) {
      await _pump(
        tester,
        (c) => PipelineStateBadge(file: _file(pipeline: pipeline), showReady: true),
      );
      expect((_badge(tester).label, _badge(tester).tone, _badge(tester).icon), (label, tone, icon));
      // Only a failed stage explains itself in a tooltip.
      expect(find.byType(Tooltip), label == 'Partly processed' ? findsOneWidget : findsNothing);
    }
    expect(find.byTooltip('The file could not be read.'), findsNothing); // ready has no tooltip
    await _pump(
      tester,
      (c) => PipelineStateBadge(
        file: _file(
          pipeline: _pipeline(SfmPipelineStatus.partial, state: 'failed', reason: 'error'),
        ),
      ),
    );
    expect(find.byTooltip('Something went wrong.'), findsOneWidget);
    await _pump(
      tester,
      (c) => PipelineStateBadge(file: _file(pipeline: _pipeline(SfmPipelineStatus.ready))),
    );
    expect(find.byKey(const Key('pipeline.state')), findsNothing);
  });

  testWidgets('a live state of the file version wins over the one from the listing', (
    tester,
  ) async {
    await _pump(
      tester,
      (c) => PipelineStateBadge(file: _file(pipeline: _pipeline(SfmPipelineStatus.processing))),
      live: {'f': _pipeline(SfmPipelineStatus.ready)},
    );
    expect(find.byKey(const Key('pipeline.state')), findsNothing);
  });
}
