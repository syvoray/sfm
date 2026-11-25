// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;

/// `$FLUTTER_ROOT/bin/cache/artifacts/material_fonts`; without FLUTTER_ROOT, the artifacts
/// directory three levels above the running flutter_tester
/// (`bin/cache/artifacts/engine/<host>/flutter_tester`).
Directory referenceFontsDirectory() {
  final root = Platform.environment['FLUTTER_ROOT'];
  final artifacts = root != null && root.isNotEmpty
      ? p.join(root, 'bin', 'cache', 'artifacts')
      : File(Platform.resolvedExecutable).parent.parent.parent.path;
  return Directory(p.join(artifacts, 'material_fonts'));
}

/// Roboto (regular, medium, bold) and MaterialIcons from the SDK's material_fonts cache, for
/// reference images: the test fonts draw boxes instead of letters.
Future<void> loadReferenceFonts() async {
  final dir = referenceFontsDirectory().path;
  Future<ByteData> read(String name) async =>
      ByteData.sublistView(await File(p.join(dir, name)).readAsBytes());
  final roboto = FontLoader('Roboto');
  for (final name in ['Roboto-Regular.ttf', 'Roboto-Medium.ttf', 'Roboto-Bold.ttf']) {
    roboto.addFont(read(name));
  }
  await roboto.load();
  await (FontLoader('MaterialIcons')..addFont(read('MaterialIcons-Regular.otf'))).load();
}
