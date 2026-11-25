// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';

/// One part of a multipart/form-data body.
class FakePart {
  FakePart(this.name, this.filename, this.contentType, this.bytes);

  final String name;
  final String? filename;
  final String? contentType;
  final List<int> bytes;
}

/// The parts of a multipart/form-data body, in the order they came; [] when it holds none.
List<FakePart> parseMultipart(List<int> body, String boundary) {
  final delimiter = utf8.encode('--$boundary');
  final parts = <FakePart>[];
  var at = _indexOf(body, delimiter, 0);
  while (at >= 0) {
    var start = at + delimiter.length;
    if (start + 1 < body.length && body[start] == 0x2D && body[start + 1] == 0x2D) {
      break; // the closing delimiter
    }
    start = _skipLineBreak(body, start);
    final next = _indexOf(body, delimiter, start);
    if (next < 0) {
      break;
    }
    // The part ends with the line break before the next delimiter.
    var end = next;
    if (end >= 2 && body[end - 2] == 0x0D && body[end - 1] == 0x0A) {
      end -= 2;
    }
    final part = _part(body.sublist(start, end));
    if (part != null) {
      parts.add(part);
    }
    at = next;
  }
  return parts;
}

/// The boundary of a multipart/form-data content type; null for anything else.
String? multipartBoundary(String? contentType) {
  if (contentType == null || !contentType.toLowerCase().startsWith('multipart/form-data')) {
    return null;
  }
  final m = RegExp(r'boundary="?([^";]+)"?', caseSensitive: false).firstMatch(contentType);
  return m?[1];
}

FakePart? _part(List<int> bytes) {
  final split = _indexOf(bytes, const [0x0D, 0x0A, 0x0D, 0x0A], 0);
  if (split < 0) {
    return null;
  }
  final headers = <String, String>{};
  for (final line in latin1.decode(bytes.sublist(0, split)).split('\r\n')) {
    final colon = line.indexOf(':');
    if (colon > 0) {
      headers[line.substring(0, colon).trim().toLowerCase()] = line.substring(colon + 1).trim();
    }
  }
  final disposition = headers['content-disposition'] ?? '';
  String? param(String key) =>
      RegExp('$key="([^"]*)"', caseSensitive: false).firstMatch(disposition)?[1];
  final name = param('name');
  if (name == null) {
    return null;
  }
  return FakePart(name, param('filename'), headers['content-type'], bytes.sublist(split + 4));
}

int _skipLineBreak(List<int> body, int at) =>
    at + 1 < body.length && body[at] == 0x0D && body[at + 1] == 0x0A ? at + 2 : at;

int _indexOf(List<int> haystack, List<int> needle, int from) {
  outer:
  for (var i = from; i <= haystack.length - needle.length; i++) {
    for (var j = 0; j < needle.length; j++) {
      if (haystack[i + j] != needle[j]) {
        continue outer;
      }
    }
    return i;
  }
  return -1;
}
