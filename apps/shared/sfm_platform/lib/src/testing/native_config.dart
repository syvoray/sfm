// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:xml/xml.dart';

/// The native configuration files of the platform projects, read for their tests.
XmlDocument readXml(String path) => XmlDocument.parse(File(path).readAsStringSync());

/// XML property list → dict: `Map<String, Object?>`, array: `List<Object?>`, string/date/data:
/// String, integer: int, real: double, true/false: bool. Comments and the DOCTYPE are skipped.
Map<String, Object?> readPlist(String path) {
  final root = readXml(path).rootElement.childElements.single;
  return switch (_plistValue(root)) {
    final Map<String, Object?> dict => dict,
    _ => throw FormatException('the property list is not a dictionary', path),
  };
}

Object? _plistValue(XmlElement element) => switch (element.name.local) {
  'dict' => _plistDict(element),
  'array' => [for (final child in element.childElements) _plistValue(child)],
  'string' || 'date' || 'data' => element.innerText,
  'integer' => int.parse(element.innerText.trim()),
  'real' => double.parse(element.innerText.trim()),
  'true' => true,
  'false' => false,
  final other => throw FormatException('unknown property list element <$other>'),
};

Map<String, Object?> _plistDict(XmlElement dict) {
  final children = dict.childElements.toList();
  return {
    for (var i = 0; i + 1 < children.length; i += 2)
      children[i].innerText: _plistValue(children[i + 1]),
  };
}

final _stringsPair = RegExp(r'"((?:[^"\\]|\\.)*)"\s*=\s*"((?:[^"\\]|\\.)*)"\s*;');

/// A .strings file ("key" = "value"; with /* */ and // comments) → map.
Map<String, String> readStrings(String path) => {
  for (final pair in _stringsPair.allMatches(_withoutComments(File(path).readAsStringSync())))
    _unescape(pair[1]!): _unescape(pair[2]!),
};

/// Undoes \", \\ and \n.
String _unescape(String text) =>
    text.replaceAllMapped(RegExp(r'\\(.)'), (m) => m[1] == 'n' ? '\n' : m[1]!);

/// Leaves out /* */ and // comments outside quotes.
String _withoutComments(String text) {
  final out = StringBuffer();
  var quoted = false;
  var i = 0;
  while (i < text.length) {
    if (quoted) {
      final c = text[i];
      if (c == r'\' && i + 1 < text.length) {
        out.write(text.substring(i, i + 2));
        i += 2;
        continue;
      }
      quoted = c != '"';
      out.write(c);
      i++;
    } else if (text.startsWith('/*', i)) {
      final end = text.indexOf('*/', i + 2);
      i = end < 0 ? text.length : end + 2;
    } else if (text.startsWith('//', i)) {
      final end = text.indexOf('\n', i);
      i = end < 0 ? text.length : end;
    } else {
      quoted = text[i] == '"';
      out.write(text[i]);
      i++;
    }
  }
  return out.toString();
}
