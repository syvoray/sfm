// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';

import '../../preview/preview_builders.dart';
import '../../preview/preview_spec.dart';
import '../../router.dart';

export 'details_tab.dart' show DetailsTab;
export 'versions_tab.dart' show VersionsTab;

/// The preview that fits the file, with the page or the position the route asks for.
class PreviewTab extends ConsumerWidget {
  const PreviewTab({super.key, required this.file});

  final SfmFile file;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final spec = previewSpecOf(file);
    final args = FileRouteArgs.of(context);
    final build = ref.watch(previewBuildersProvider)[spec.kind]!;
    return build(
      context,
      file,
      PreviewRequest(page: args?.page, position: args?.position, language: spec.language),
    );
  }
}
