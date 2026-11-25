// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

Map<String, Object?> arb(String name) =>
    jsonDecode(File('lib/l10n/$name').readAsStringSync()) as Map<String, Object?>;

void main() {
  test('en and pt have the same keys, none empty, with the same placeholders', () {
    final en = arb('app_en.arb'), pt = arb('app_pt.arb');
    final keys = en.keys.where((k) => !k.startsWith('@')).toSet();
    expect(pt.keys.where((k) => !k.startsWith('@')).toSet(), keys);
    // A brace right after a word or =N opens an ICU branch (=1{Upload ...}, other{...}), whose
    // text is not a placeholder.
    final placeholder = RegExp(r'(?<![\w=])\{(\w+)');
    for (final key in keys) {
      expect((en[key]! as String).trim(), isNotEmpty, reason: key);
      expect((pt[key]! as String).trim(), isNotEmpty, reason: key);
      expect(
        placeholder.allMatches(pt[key]! as String).map((m) => m[1]).toSet(),
        placeholder.allMatches(en[key]! as String).map((m) => m[1]).toSet(),
        reason: key,
      );
    }
  });

  test('no interface text outside the ARB files', () {
    final literal = RegExp(
      r'''(?:\b(?:Text|SelectableText)\(\s*|\b(?:tooltip|labelText|hintText|helperText|title|'''
      r'''message|semanticLabel|label):\s*)['"][^'"$]*[A-Za-zÀ-ÿ]''',
    );
    final offenders = <String>[];
    for (final file in Directory('lib').listSync(recursive: true).whereType<File>()) {
      if (!file.path.endsWith('.dart') || file.path.contains('/l10n/')) continue;
      // The whole file, not line by line: dart format often puts the text on the line after Text(.
      final text = file.readAsStringSync();
      for (final m in literal.allMatches(text)) {
        final line = '\n'.allMatches(text.substring(0, m.start)).length + 1;
        offenders.add('${file.path}:$line: ${m[0]!.replaceAll(RegExp(r'\s+'), ' ')}');
      }
    }
    expect(offenders, isEmpty);
  });
}
