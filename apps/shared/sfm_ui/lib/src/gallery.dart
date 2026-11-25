// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import 'components/adaptive_scaffold.dart';
import 'components/ai_origin_badge.dart';
import 'components/audio_recorder.dart';
import 'components/banner.dart';
import 'components/breadcrumbs.dart';
import 'components/chip.dart';
import 'components/citation_chip.dart';
import 'components/empty_state.dart';
import 'components/error_view.dart';
import 'components/file_row.dart';
import 'components/file_tile.dart';
import 'components/search_field.dart';
import 'components/status_badge.dart';
import 'components/streamed_text.dart';
import 'components/thumbnail.dart';
import 'components/tone.dart';
import 'components/transcript_view.dart';
import 'components/waveform.dart';
import 'theme.dart';
import 'tokens.dart';

// The sample text below is demo data, not interface text, so it does not go through the app's
// ARB files.

const _destinations = [
  SfmDestination(icon: Icons.home_outlined, selectedIcon: Icons.home, label: 'Início'),
  SfmDestination(icon: Icons.folder_outlined, selectedIcon: Icons.folder, label: 'Arquivos'),
  SfmDestination(icon: Icons.star_outline, selectedIcon: Icons.star, label: 'Favoritos'),
  SfmDestination(icon: Icons.swap_vert, selectedIcon: Icons.swap_vert, label: 'Transferências'),
];

const _files = [
  ('contrato-aluguel.pdf', 'Documento · 1,2 MB', Icons.picture_as_pdf),
  ('reuniao-12-11.m4a', 'Áudio · 18 MB', Icons.audio_file),
  ('vistoria.mp4', 'Vídeo · 240 MB', Icons.video_file),
];

final _levels = [for (var i = 0; i < 40; i++) 0.15 + 0.8 * ((i * 37) % 23) / 22];

/// Every component in both themes, for the owner to react to the visual identity.
class SfmGallery extends StatelessWidget {
  const SfmGallery({super.key});

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Material(
      color: theme.colorScheme.surface,
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(SfmTokens.space6),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text('Syvoray File Master', style: theme.textTheme.headlineMedium),
            const SizedBox(height: SfmTokens.space6),
            _Section(title: 'Navegação nas três larguras', child: _Scaffolds()),
            _Section(
              title: 'Chips',
              child: Wrap(
                spacing: SfmTokens.space2,
                runSpacing: SfmTokens.space2,
                children: [
                  for (final tone in SfmTone.values)
                    SfmChip(
                      label: tone.name,
                      tone: tone,
                      icon: tone == SfmTone.ai ? Icons.auto_awesome : null,
                    ),
                  const SfmChip(label: 'selecionado', selected: true),
                  SfmChip(label: 'aluguel', onDeleted: () {}, deleteTooltip: 'Remover'),
                ],
              ),
            ),
            _Section(
              title: 'Estados',
              child: Wrap(
                spacing: SfmTokens.space2,
                runSpacing: SfmTokens.space2,
                children: [
                  const SfmStatusBadge(label: 'Processando', busy: true),
                  const SfmStatusBadge(label: 'Pronto', tone: SfmTone.success, icon: Icons.check),
                  const SfmStatusBadge(
                    label: 'Aguardando modelo',
                    tone: SfmTone.warning,
                    icon: Icons.hourglass_top,
                  ),
                  const SfmStatusBadge(
                    label: 'Falhou',
                    tone: SfmTone.danger,
                    icon: Icons.error_outline,
                  ),
                  const SfmStatusBadge(label: 'IA', tone: SfmTone.ai, icon: Icons.auto_awesome),
                ],
              ),
            ),
            _Section(
              title: 'Avisos',
              child: Column(
                children: [
                  const SfmBanner(
                    message: 'Sem conexão: mostrando o que está salvo.',
                    icon: Icons.cloud_off,
                  ),
                  const SizedBox(height: SfmTokens.space2),
                  SfmBanner(
                    message: 'Conexão sem criptografia (http).',
                    tone: SfmTone.warning,
                    icon: Icons.lock_open,
                    actions: [TextButton(onPressed: () {}, child: const Text('Entendi'))],
                  ),
                  const SizedBox(height: SfmTokens.space2),
                  const SfmBanner(
                    message: 'Classificado pela IA.',
                    tone: SfmTone.ai,
                    icon: Icons.auto_awesome,
                  ),
                ],
              ),
            ),
            _Section(
              title: 'Arquivos',
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  for (final (i, (name, info, icon)) in _files.indexed) ...[
                    SizedBox(
                      width: 168,
                      height: 196,
                      child: SfmFileTile(
                        title: name,
                        subtitle: info,
                        selected: i == 0,
                        thumbnail: SfmThumbnail(icon: icon, size: 72),
                        badges: [
                          if (i == 1) const SfmStatusBadge(label: 'Processando', busy: true),
                        ],
                        onTap: () {},
                      ),
                    ),
                    const SizedBox(width: SfmTokens.space3),
                  ],
                  Expanded(
                    child: Column(
                      children: [
                        for (final (i, (name, info, icon)) in _files.indexed)
                          SfmFileRow(
                            title: name,
                            subtitle: info,
                            leading: SfmThumbnail(icon: icon, size: 40),
                            selected: i == 2,
                            trailing: const Icon(Icons.more_vert),
                            onTap: () {},
                          ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
            _Section(
              title: 'Caminho e busca',
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  SfmBreadcrumbs(
                    items: [
                      for (final label in [
                        'Pessoal',
                        'Documentos',
                        'Casa',
                        'Contratos',
                        '2023',
                        'Aluguel',
                      ])
                        SfmCrumb(id: label, label: label),
                    ],
                    onSelected: (_) {},
                  ),
                  const SizedBox(height: SfmTokens.space3),
                  const SizedBox(
                    width: 480,
                    child: SfmSearchField(hintText: 'Buscar ou perguntar…'),
                  ),
                ],
              ),
            ),
            _Section(
              title: 'Vazio e erro',
              child: SizedBox(
                height: 240,
                child: Row(
                  children: [
                    const Expanded(
                      child: SfmEmptyState(
                        icon: Icons.folder_open,
                        title: 'Pasta vazia',
                        message: 'Arraste arquivos para cá ou use Enviar.',
                      ),
                    ),
                    Expanded(
                      child: SfmErrorView(
                        title: 'Não foi possível abrir',
                        message: 'O servidor não respondeu.',
                        onRetry: () {},
                        retryLabel: 'Tentar de novo',
                      ),
                    ),
                  ],
                ),
              ),
            ),
            const _Section(title: 'IA', child: _AiSamples()),
          ],
        ),
      ),
    );
  }
}

/// The P09 components, with the English sample text of their reference image.
class _AiSamples extends StatelessWidget {
  const _AiSamples();

  @override
  Widget build(BuildContext context) {
    Widget citation(BuildContext context, int n) =>
        SfmCitationChip(number: n, tooltip: 'source $n', onPressed: () {});
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            spacing: SfmTokens.space3,
            children: [
              const Wrap(
                spacing: SfmTokens.space2,
                runSpacing: SfmTokens.space2,
                children: [
                  SfmAiOriginBadge(origin: SfmAiOrigin.local, label: 'AI: local · vLLM'),
                  SfmAiOriginBadge(
                    origin: SfmAiOrigin.external,
                    label: 'AI: external · OpenRouter',
                  ),
                  SfmAiOriginBadge(
                    origin: SfmAiOrigin.mixed,
                    label: 'AI: local and external',
                    attention: true,
                  ),
                  SfmAiOriginBadge(origin: SfmAiOrigin.off, label: 'AI: off'),
                ],
              ),
              SfmWaveform(levels: _levels, progress: 0.4),
              SfmWaveform(levels: _levels),
              for (final phase in SfmRecorderPhase.values)
                SfmAudioRecorder(
                  phase: phase,
                  elapsedText: '0:42',
                  levels: _levels,
                  progress: phase == SfmRecorderPhase.busy ? 0.6 : null,
                  onStart: () {},
                  onStop: () {},
                  onCancel: () {},
                  recordLabel: 'Record a voice note',
                  stopLabel: 'Send',
                  cancelLabel: 'Discard',
                ),
            ],
          ),
        ),
        const SizedBox(width: SfmTokens.space6),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            spacing: SfmTokens.space3,
            children: [
              const SfmTranscriptView(
                text: '',
                statusText: 'Transcribing…',
                busy: true,
                editLabel: 'Edit',
                saveLabel: 'Save',
                cancelLabel: 'Cancel',
              ),
              SfmTranscriptView(
                text: 'This is the contract of the beach apartment.',
                onSave: (_) async {},
                editLabel: 'Edit',
                saveLabel: 'Save',
                cancelLabel: 'Cancel',
              ),
              Wrap(
                spacing: SfmTokens.space2,
                children: [
                  for (final n in [1, 2, 3]) citation(context, n),
                ],
              ),
              SfmStreamedText(
                text:
                    'The rent is adjusted every year by the IGP-M [1], as the inspection video '
                    'says [2].',
                citations: const {1, 2},
                citationBuilder: citation,
              ),
              SfmStreamedText(
                text: 'The inspection video shows the',
                streaming: true,
                citationBuilder: citation,
              ),
            ],
          ),
        ),
      ],
    );
  }
}

class _Section extends StatelessWidget {
  const _Section({required this.title, required this.child});

  final String title;
  final Widget child;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(bottom: SfmTokens.space8),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(title, style: Theme.of(context).textTheme.titleLarge),
        const SizedBox(height: SfmTokens.space3),
        child,
      ],
    ),
  );
}

/// The scaffold at 390, 800 and 1300 px, side by side and scaled down.
class _Scaffolds extends StatelessWidget {
  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    Widget frame(double width) => Expanded(
      flex: width.round(),
      child: FittedBox(
        child: Container(
          width: width,
          height: 640,
          decoration: BoxDecoration(
            border: Border.all(color: scheme.outlineVariant),
            borderRadius: BorderRadius.circular(SfmTokens.radiusLarge),
          ),
          clipBehavior: Clip.antiAlias,
          child: SfmAdaptiveScaffold(
            destinations: _destinations,
            selectedIndex: 1,
            onDestinationSelected: (_) {},
            title: 'Arquivos',
            status: const [SfmStatusBadge(label: '2 enviando', busy: true)],
            body: ListView(
              children: [
                for (final (name, info, icon) in _files)
                  SfmFileRow(
                    title: name,
                    subtitle: info,
                    leading: SfmThumbnail(icon: icon, size: 40),
                  ),
              ],
            ),
          ),
        ),
      ),
    );
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        frame(390),
        const SizedBox(width: SfmTokens.space3),
        frame(800),
        const SizedBox(width: SfmTokens.space3),
        frame(1300),
      ],
    );
  }
}

/// The gallery as an app, with a light and dark switch.
class SfmGalleryApp extends StatefulWidget {
  const SfmGalleryApp({super.key});

  @override
  State<SfmGalleryApp> createState() => _SfmGalleryAppState();
}

class _SfmGalleryAppState extends State<SfmGalleryApp> {
  bool _dark = false;

  @override
  Widget build(BuildContext context) => MaterialApp(
    debugShowCheckedModeBanner: false,
    theme: SfmTheme.light(),
    darkTheme: SfmTheme.dark(),
    themeMode: _dark ? ThemeMode.dark : ThemeMode.light,
    home: Scaffold(
      appBar: AppBar(
        title: const Text('Galeria SFM'),
        actions: [
          const Icon(Icons.dark_mode_outlined),
          Switch(value: _dark, onChanged: (v) => setState(() => _dark = v)),
          const SizedBox(width: SfmTokens.space3),
        ],
      ),
      body: const SfmGallery(),
    ),
  );
}
