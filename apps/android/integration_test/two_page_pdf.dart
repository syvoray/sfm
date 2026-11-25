// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';

/// A two-page PDF written by hand ("Page one", "Page two", Helvetica, 200x200 pt), with the
/// offsets of its xref table computed.
List<int> twoPagePdf() {
  String stream(String body) => '<< /Length ${body.length} >>\nstream\n$body\nendstream';
  final objects = <String>[
    '<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Kids [3 0 R 5 0 R] /Count 2 >>',
    for (final (contents, text) in [(4, 'Page one'), (6, 'Page two')]) ...[
      '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] '
          '/Resources << /Font << /F1 7 0 R >> >> /Contents $contents 0 R >>',
      stream('BT /F1 24 Tf 40 100 Td ($text) Tj ET'),
    ],
    '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>',
  ];
  final out = StringBuffer('%PDF-1.4\n');
  final offsets = <int>[];
  for (var i = 0; i < objects.length; i++) {
    offsets.add(out.length);
    out.write('${i + 1} 0 obj\n${objects[i]}\nendobj\n');
  }
  final xref = out.length;
  out.write('xref\n0 ${objects.length + 1}\n0000000000 65535 f \n');
  for (final offset in offsets) {
    out.write('${offset.toString().padLeft(10, '0')} 00000 n \n');
  }
  out.write('trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n$xref\n%%EOF\n');
  return latin1.encode(out.toString()); // ASCII only: characters and bytes coincide
}
