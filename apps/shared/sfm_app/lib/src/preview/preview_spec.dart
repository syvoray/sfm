// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/foundation.dart';
import 'package:sfm_core/sfm_core.dart';

enum PreviewKind { image, pdf, audio, video, text, markdown, code, none }

@immutable
class PreviewSpec {
  const PreviewSpec(this.kind, {this.language});

  final PreviewKind kind;
  final String? language; // re_highlight language name, for code

  @override
  bool operator ==(Object other) =>
      other is PreviewSpec && other.kind == kind && other.language == language;

  @override
  int get hashCode => Object.hash(kind, language);

  @override
  String toString() => 'PreviewSpec(${kind.name}${language == null ? '' : ', $language'})';
}

/// The code languages by extension: the only ones the app registers with re_highlight.
const codeLanguagesByExtension = <String, String>{
  'bash': 'bash',
  'c': 'c',
  'cc': 'cpp',
  'cjs': 'javascript',
  'cmake': 'cmake',
  'cpp': 'cpp',
  'cs': 'csharp',
  'css': 'css',
  'cxx': 'cpp',
  'dart': 'dart',
  'diff': 'diff',
  'ex': 'elixir',
  'exs': 'elixir',
  'go': 'go',
  'gql': 'graphql',
  'graphql': 'graphql',
  'h': 'c',
  'hpp': 'cpp',
  'hs': 'haskell',
  'htm': 'xml',
  'html': 'xml',
  'ini': 'ini',
  'java': 'java',
  'js': 'javascript',
  'json': 'json',
  'jsx': 'javascript',
  'kt': 'kotlin',
  'kts': 'kotlin',
  'lua': 'lua',
  'm': 'objectivec',
  'mjs': 'javascript',
  'patch': 'diff',
  'php': 'php',
  'pl': 'perl',
  'properties': 'properties',
  'proto': 'protobuf',
  'ps1': 'powershell',
  'py': 'python',
  'r': 'r',
  'rb': 'ruby',
  'rs': 'rust',
  'scala': 'scala',
  'scss': 'scss',
  'sh': 'bash',
  'sql': 'sql',
  'swift': 'swift',
  'toml': 'ini',
  'ts': 'typescript',
  'tsx': 'typescript',
  'xml': 'xml',
  'yaml': 'yaml',
  'yml': 'yaml',
  'zsh': 'bash',
};

/// Code files known by their whole name.
const codeLanguagesByName = <String, String>{
  'cmakelists.txt': 'cmake',
  'dockerfile': 'dockerfile',
  'gnumakefile': 'makefile',
  'makefile': 'makefile',
  'nginx.conf': 'nginx',
};

/// Code known by its MIME type, which wins over image/* for SVG.
const codeLanguagesByMime = <String, String>{
  'application/json': 'json',
  'application/x-yaml': 'yaml',
  'application/xml': 'xml',
  'application/yaml': 'yaml',
  'image/svg+xml': 'xml',
  'text/xml': 'xml',
  'text/yaml': 'yaml',
};

/// By MIME first, then by name: image/* (but image/svg+xml is code "xml"), application/pdf,
/// audio/*, video/*; .md and .markdown are markdown; known code extensions and names (Dockerfile,
/// Makefile) are code; application/json, xml and yaml are code; other text/* is text; everything
/// else none.
PreviewSpec previewSpecOf(SfmFile file) {
  final mime = file.mime.split(';').first.trim().toLowerCase();
  final name = file.name.toLowerCase();
  final dot = name.lastIndexOf('.');
  final extension = dot > 0 ? name.substring(dot + 1) : '';
  if (codeLanguagesByMime[mime] case final language?) {
    return PreviewSpec(PreviewKind.code, language: language);
  }
  if (mime.startsWith('image/')) {
    return const PreviewSpec(PreviewKind.image);
  }
  if (mime == 'application/pdf') {
    return const PreviewSpec(PreviewKind.pdf);
  }
  if (mime.startsWith('audio/')) {
    return const PreviewSpec(PreviewKind.audio);
  }
  if (mime.startsWith('video/')) {
    return const PreviewSpec(PreviewKind.video);
  }
  if (extension == 'md' || extension == 'markdown' || mime == 'text/markdown') {
    return const PreviewSpec(PreviewKind.markdown);
  }
  if (codeLanguagesByName[name] ?? codeLanguagesByExtension[extension] case final language?) {
    return PreviewSpec(PreviewKind.code, language: language);
  }
  if (mime.startsWith('text/')) {
    return const PreviewSpec(PreviewKind.text);
  }
  return const PreviewSpec(PreviewKind.none);
}
