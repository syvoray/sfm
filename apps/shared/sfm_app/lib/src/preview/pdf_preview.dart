// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:pdfrx/pdfrx.dart';
import 'package:sfm_core/sfm_core.dart';

/// The PDF from its signed URL, opened at [page] (1-based) when the route names one.
class PdfPreview extends StatelessWidget {
  const PdfPreview({super.key, required this.file, this.page});

  final SfmFile file;
  final int? page;

  @override
  Widget build(BuildContext context) =>
      PdfViewer.uri(file.contentUrl, initialPageNumber: page ?? 1);
}
