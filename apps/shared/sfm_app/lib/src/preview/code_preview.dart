// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:re_highlight/languages/bash.dart';
import 'package:re_highlight/languages/c.dart';
import 'package:re_highlight/languages/cmake.dart';
import 'package:re_highlight/languages/cpp.dart';
import 'package:re_highlight/languages/csharp.dart';
import 'package:re_highlight/languages/css.dart';
import 'package:re_highlight/languages/dart.dart';
import 'package:re_highlight/languages/diff.dart';
import 'package:re_highlight/languages/dockerfile.dart';
import 'package:re_highlight/languages/elixir.dart';
import 'package:re_highlight/languages/go.dart';
import 'package:re_highlight/languages/graphql.dart';
import 'package:re_highlight/languages/haskell.dart';
import 'package:re_highlight/languages/ini.dart';
import 'package:re_highlight/languages/java.dart';
import 'package:re_highlight/languages/javascript.dart';
import 'package:re_highlight/languages/json.dart';
import 'package:re_highlight/languages/kotlin.dart';
import 'package:re_highlight/languages/lua.dart';
import 'package:re_highlight/languages/makefile.dart';
import 'package:re_highlight/languages/nginx.dart';
import 'package:re_highlight/languages/objectivec.dart';
import 'package:re_highlight/languages/perl.dart';
import 'package:re_highlight/languages/php.dart';
import 'package:re_highlight/languages/powershell.dart';
import 'package:re_highlight/languages/properties.dart';
import 'package:re_highlight/languages/protobuf.dart';
import 'package:re_highlight/languages/python.dart';
import 'package:re_highlight/languages/r.dart';
import 'package:re_highlight/languages/ruby.dart';
import 'package:re_highlight/languages/rust.dart';
import 'package:re_highlight/languages/scala.dart';
import 'package:re_highlight/languages/scss.dart';
import 'package:re_highlight/languages/sql.dart';
import 'package:re_highlight/languages/swift.dart';
import 'package:re_highlight/languages/typescript.dart';
import 'package:re_highlight/languages/xml.dart';
import 'package:re_highlight/languages/yaml.dart';
import 'package:re_highlight/re_highlight.dart';
import 'package:re_highlight/styles/github-dark.dart';
import 'package:re_highlight/styles/github.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import 'text_preview.dart';

/// Only the languages previewSpecOf can name (not builtinAllLanguages, which weighs on the app).
final _highlight = Highlight()
  ..registerLanguages({
    'bash': langBash,
    'c': langC,
    'cmake': langCmake,
    'cpp': langCpp,
    'csharp': langCsharp,
    'css': langCss,
    'dart': langDart,
    'diff': langDiff,
    'dockerfile': langDockerfile,
    'elixir': langElixir,
    'go': langGo,
    'graphql': langGraphql,
    'haskell': langHaskell,
    'ini': langIni,
    'java': langJava,
    'javascript': langJavascript,
    'json': langJson,
    'kotlin': langKotlin,
    'lua': langLua,
    'makefile': langMakefile,
    'nginx': langNginx,
    'objectivec': langObjectivec,
    'perl': langPerl,
    'php': langPhp,
    'powershell': langPowershell,
    'properties': langProperties,
    'protobuf': langProtobuf,
    'python': langPython,
    'r': langR,
    'ruby': langRuby,
    'rust': langRust,
    'scala': langScala,
    'scss': langScss,
    'sql': langSql,
    'swift': langSwift,
    'typescript': langTypescript,
    'xml': langXml,
    'yaml': langYaml,
  });

/// [code] as spans in the GitHub theme for the brightness; plain text when it cannot be read.
TextSpan highlightCode(String code, String language, {required bool dark, TextStyle? base}) {
  try {
    final renderer = TextSpanRenderer(base, dark ? githubDarkTheme : githubTheme);
    _highlight.highlight(code: code, language: language).render(renderer);
    return renderer.span ?? TextSpan(text: code, style: base);
  } on Object {
    return TextSpan(text: code, style: base); // a language not registered, or a grammar error
  }
}

/// Past this many characters code shows as plain text: highlighting and laying out one rich text
/// run on the UI thread (about 25,000 characters took half a second in a debug build on a laptop,
/// 100,000 more than ten).
const highlightLimit = 20000;

/// Code with its syntax highlighted, selectable.
class CodePreview extends StatelessWidget {
  const CodePreview({super.key, required this.file, required this.language});

  final SfmFile file;
  final String language;

  @override
  Widget build(BuildContext context) => PreviewTextLoader(
    file: file,
    builder: (context, text, {required truncated}) {
      if (text.length > highlightLimit) {
        return PlainTextView(key: const Key('preview.code'), text: text, truncated: truncated);
      }
      final theme = Theme.of(context);
      return ListView(
        padding: const EdgeInsets.all(SfmTokens.space4),
        children: [
          if (truncated) ...[const TruncatedNotice(), const SizedBox(height: SfmTokens.space3)],
          SelectableText.rich(
            highlightCode(
              text,
              language,
              dark: theme.brightness == Brightness.dark,
              base: monospace.copyWith(color: theme.colorScheme.onSurface),
            ),
            key: const Key('preview.code'),
          ),
        ],
      );
    },
  );
}
