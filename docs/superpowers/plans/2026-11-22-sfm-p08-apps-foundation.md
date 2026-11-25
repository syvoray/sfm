# SFM P08 — Apps: fundação — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Entregar a base única de UI dos apps do SFM: o workspace Dart em `apps/`, o cliente da API gerado do contrato com tokens, tus e SSE, o domínio com cache local e transferências, o sistema de design com a identidade visual proposta, e o app com conectar, criar o primeiro admin, entrar, início, navegador de pastas, detalhe com prévias, favoritos, lixeira, envios, ajustes e admin de usuários, rodando no Android contra a API do P02.

**Architecture:** Quatro pacotes compartilhados num workspace do pub. `sfm_api` (Dart puro) embrulha o cliente que o openapi-generator gera de `api/openapi.yaml` (dart-dio com json_serializable, versionado em `lib/src/generated/`) numa fachada `SfmApi` com renovação de token em voo único, `TusUploader` e `EventStream`, e traz o servidor falso `SfmFakeServer` que fala a mesma API em memória ou num socket. `sfm_core` mapeia os tipos gerados para os modelos `Sfm*`, guarda servidores, tokens (armazenamento seguro), listas, metadados e arquivos baixados (drift), e mantém a fila de transferências; define `PlatformServices`. `sfm_ui` tem os tokens, os temas claro e escuro sobre `material_ui` e os componentes. `sfm_app` tem as telas, as rotas (go_router), as traduções (gen-l10n) e `runSfm`. O projeto `apps/android` só monta os serviços da plataforma e chama `runSfm`.

**Tech Stack:** Flutter 3.50.1 estável (Dart 3.14.0), fixado em `apps/.fvmrc` · material_ui 1.11.1 (BSD-3-Clause) · flutter_riverpod 3.5.0 (MIT) · go_router 18.1.4 (BSD-3-Clause) · dio 5.11.1 (MIT) · json_annotation 4.12.0 (BSD-3-Clause) · drift 2.35.4 (MIT; sqlite3 3.9.1, MIT, que embarca o SQLite, domínio público) · flutter_secure_storage 11.2.0 (BSD-3-Clause) · path_provider 2.1.6 (BSD-3-Clause) · path 1.9.1 (BSD-3-Clause) · pdfrx 3.1.0 (MIT; PDFium por pdfium_dart 0.4.4, MIT, binários BSD-3-Clause) · video_player 2.14.1 (BSD-3-Clause; Media3/ExoPlayer, Apache-2.0, no Android; AVFoundation no iOS e no macOS) · audioplayers 6.8.1 (MIT; MediaPlayer, AVPlayer, Media Foundation e GStreamer do sistema, LGPL por ligação dinâmica no Linux) · flutter_markdown_plus 1.0.12 e markdown 7.3.1 (BSD-3-Clause) · re_highlight 0.0.3 (MIT) · intl 0.20.3 (BSD-3-Clause) · só em `apps/android`: file_picker 13.4.1 (MIT) e open_file 4.0.0 (BSD-3-Clause) · desenvolvimento: build_runner 2.17.1, json_serializable 6.15.2, test 1.32.0 (BSD-3-Clause), drift_dev 2.35.3 (MIT), flutter_lints 6.0.0 (BSD-3-Clause) · SDK: flutter_test, flutter_localizations, integration_test · ferramenta: openapi-generator-cli 7.27.0 (Apache-2.0, jar do Maven Central rodado com Java 17) · GitHub Actions: `actions/checkout@v7`, `actions/setup-java@v6`, `actions/upload-artifact@v7`, `subosito/flutter-action@v2`, `reactivecircus/android-emulator-runner@v2`

**Spec:** `docs/superpowers/specs/2026-11-22-sfm-design.md` — este plano implementa a linha P08 do §19: §14.1 (estrutura e pacotes), §14.2 (experiência) e §14.3 (telas) no que depende só da API do P02, §6 princípio 6 (uma base de UI), §16 no cliente (tokens no armazenamento seguro, HTTP aceito em rede local com aviso visível), §3 G6, §4 (regra de licenças) e §18 (testes dos apps). Contrato: `docs/superpowers/plans/2026-11-22-sfm-plan-contract.md` §6 inteiro, §4.13 (rotas e schemas do P01 e do P02) e §3.5 (fumaça).

## Global Constraints

Valem todas as do P01 (licença e cabeçalho SPDX, dependências permitidas, inglês em tudo que vai para o repositório, Conventional Commits com `-s`, contrato OpenAPI como fonte única, código gerado versionado e nunca editado à mão, sem telemetria). Mais as deste plano:

- Todo arquivo-fonte novo (Dart, shell, YAML, Kotlin, Gradle, XML) começa com o cabeçalho de duas linhas do P01 na sintaxe de comentário do arquivo; em XML, `<!-- SPDX-License-Identifier: Apache-2.0 -->` e `<!-- Copyright 2026 The Syvoray File Master Authors -->` logo depois de `<?xml ...?>`. Código gerado carrega uma linha `Code generated ... DO NOT EDIT.` entre as dez primeiras (openapi-generator por modelo próprio de cabeçalho, build_runner por `preamble`, gen-l10n por `header`), que é o que o `check-license-headers.sh` do P01 aceita. ARB e `.fvmrc` são JSON e ficam sem cabeçalho.
- Dependências: Apache-2.0, MIT, BSD, ISC, Zlib ou MPL-2.0; LGPL só por ligação dinâmica com biblioteca do sistema; nunca GPL nem AGPL. Toda dependência nova vem com versão exata (`pacote: 1.2.3`, sem `^`).
- Nenhum código de tela em projeto de plataforma. `apps/android` tem só `main.dart`, `android_platform_services.dart`, o ponto de entrada da galeria, o teste de integração e o diretório nativo.
- Nenhum texto de interface fora dos ARB de `sfm_app` (`lib/l10n/app_en.arb` e `app_pt.arb`); `sfm_ui` não tem texto próprio, recebe tudo pronto. O teste `no interface text outside the ARB files` (Task 15) prende isso.
- Código nosso importa `package:material_ui/material_ui.dart`, nunca `package:flutter/material.dart` (descontinuado no Flutter 3.50). Subárvores com pacotes que ainda usam o Material antigo (Markdown e vídeo) ficam dentro de `LegacyMaterialScope` (Task 19), o único lugar com `// ignore: deprecated_member_use`.
- Só `sfm_api` e os mapeadores de `sfm_core` (`lib/src/mapping.dart`) importam tipos gerados. Telas, repositórios públicos e provedores falam `Sfm*`.
- Nomes fixos (contrato §6): pacotes `sfm_api`, `sfm_core`, `sfm_ui`, `sfm_app`; projeto `sfm_android`; id `com.syvoray.sfm`; nome exibido `SFM`; provedores, rotas, pontos de extensão e componentes com os nomes do contrato.
- HTTP sem TLS só para endereço local (`isLocalAddress`, Task 10), sempre com aviso visível; qualquer outro endereço exige HTTPS. Tokens só no armazenamento seguro do sistema, por servidor.
- Erro de rede ou 5xx nunca desloga ninguém. Só uma renovação recusada com 401 encerra a sessão.
- Testes não falam com rede externa nem com servidor real; usam `SfmFakeServer` (em memória ou em `127.0.0.1`). A única exceção é o passo novo do `smoke.sh` (Task 22), que roda contra a pilha local.
- Versões fixadas: as da seção Tech Stack, resolvidas em 2026-11-22. Só use outra se a fixada não resolver com o Flutter 3.50.1, e registre o motivo na mensagem do commit.
- O Flutter não estava instalado onde este plano foi escrito e nenhum comando `flutter` ou `dart` rodou; o openapi-generator também não pôde rodar. O que foi de fato conferido está em "Fatos verificados"; o resto está em "A verificar no início" e a Task 1 confere.
- Trabalho no branch `p08-apps-foundation`, criado a partir de `main` com o P02 (partes A e B) integrado.

## Review Focus

Falhas que a spec implica e que mais provavelmente mordem quem usa. Cada linha aponta o teste que a prende.

1. **O token de acesso vence com várias requisições no ar, ou o servidor cai durante a renovação.** Esperado: uma renovação só, todas as requisições terminam; um 503 ou uma queda de rede na renovação não desloga; só `refresh_reused`, `session_ended` ou `invalid_refresh_token` encerram a sessão e apagam os tokens. Testes: `concurrent requests after expiry share one refresh`, `a 503 during refresh keeps the session` e `a reused refresh token ends the session and clears the tokens` (Task 4); `startup with an unreachable server keeps the user signed in` (Task 10).
2. **A rede cai no meio de um envio grande, ou o app é fechado no meio dele.** Esperado: o envio continua do deslocamento que o servidor informa, nunca do zero, e o arquivo nasce uma vez só. Testes: `an interrupted PATCH resumes from the offset HEAD reports` e `a finished upload is not sent again` (Task 6), `unfinished uploads resume at start from the server offset` (Task 12).
3. **HTTP sem criptografia.** Esperado: aceito para endereço da rede local (IP privado, nome sem ponto, `.local`, `.lan`, `.home.arpa`, `.internal`), com aviso na tela de conexão e um indicador permanente; recusado para endereço público. Testes: `isLocalAddress classifies hosts` (Task 10), `http to a public address is refused and a LAN address shows the warning` (Task 16), `the shell shows the not-encrypted indicator for http servers` (Task 15).
4. **Sem conexão com o servidor depois de já ter usado o app.** Esperado: listas e metadados vistos antes aparecem, com um aviso de que estão offline, em vez de erro ou de logout. Testes: `children come from the cache when the server is unreachable` (Task 11), `the browser shows saved items and the offline banner` (Task 18).
5. **Enviar uma pasta inteira, e de novo a mesma pasta.** Esperado: a árvore é recriada, cada arquivo leva a data de modificação do aparelho; reenviar reaproveita as pastas que já existem e cria versões novas em vez de falhar com `name_conflict`. Testes: `uploadFolder recreates the tree and sends each file's modification time` e `uploading the same folder again reuses the folders` (Task 12).

Outras bordas que os testes das tarefas já cobrem: fluxo SSE que cai e volta (Task 7), limite do cache de arquivos baixados (Task 9), app mais velho que `min_client_version` (Task 16), nome repetido ao renomear (Task 18), último admin (Task 20), compartilhamento recebido de outro app (Task 18), página e minuto vindos da rota (Task 19).

## Fatos verificados em 2026-11-22

Nenhum comando `flutter`, `dart` ou do openapi-generator foi executado (o Flutter não existe nesta máquina; rodar o jar do gerador não foi permitido nesta sessão). O que segue foi de fato conferido: arquivos oficiais lidos na fonte, metadados e código-fonte dos pacotes baixados do pub.dev, e um programa Go descartável.

**Flutter 3.50.1**

- `releases_macos.json` oficial: estável atual 3.50.1 (Dart 3.14.0), publicada em 2026-11-20; arquivo `stable/macos/flutter_macos_arm64_3.50.1-stable.zip`, SHA-256 `872883d49965e0cc1d8e477d2d87f2f45930d13f94b34889e53783586f04c715`. Antes: 3.50.0 (2026-11-11) e 3.47.9.
- Na tag 3.50.1, `packages/flutter/lib/material.dart` é `@Deprecated('Use package:material_ui/material_ui.dart instead. This feature was deprecated after v3.47.0-0.0.pre.')`. O `main.dart` do modelo de app importa `package:material_ui/material_ui.dart` e o `pubspec.yaml` do modelo depende de `material_ui: ^1.1.0` e de `flutter_lints: ^6.0.0`, com `uses-material-design: true`.
- **material_ui 1.11.1** traz a própria cópia da biblioteca Material (`lib/src/*.dart`), com tipos distintos dos do Material antigo; reexporta `package:flutter/widgets.dart`. `GlobalMaterialLocalizations.delegates` de material_ui é `[GlobalCupertinoLocalizations.delegate (cupertino_ui), GlobalMaterialLocalizations.delegate (material_ui), GlobalWidgetsLocalizations.delegate (flutter_localizations)]`. `MaterialUiCompatibilityBridge({Key? key, required Widget child, List<LocalizationsDelegate<dynamic>>? delegates})` existe, está ela mesma marcada `@Deprecated` ("temporary migration utility"), e põe na subárvore um `Theme` antigo montado do `ThemeData` novo e os delegados de localização antigos.
- Quem já usa material_ui: flutter_riverpod 3.5.0, go_router 18.1.4 (`pages/material.dart`), pdfrx 3.1.0. Quem ainda importa `package:flutter/material.dart`: flutter_markdown_plus 1.0.12 (`widget.dart`, `style_sheet.dart`) e video_player 2.14.1.
- `flutter gen-l10n` na tag 3.50.1 aceita `arb-dir`, `output-dir`, `template-arb-file`, `output-localization-file`, `output-class`, `header`, `header-file`, `nullable-getter`, `untranslated-messages-file`, `format`, `use-escaping`, `relax-syntax`, `suppress-warnings` e outras; `synthetic-package` está descontinuada e não pode ser ligada. O arquivo gerado importa `package:flutter/widgets.dart`, `package:flutter_localizations/flutter_localizations.dart` e `intl`, e a sua constante `localizationsDelegates` lista o `GlobalMaterialLocalizations.delegate` **antigo** — por isso o app monta a lista com o delegado gerado e os de material_ui (Task 15).
- Pinos do SDK na tag 3.50.1: `flutter_test` fixa `test_api: 0.7.14` e `matcher: 0.12.20`; `flutter` fixa `material_color_utilities: 0.13.0` e pede `meta: ^1.19.0`, `collection: ^1.19.1`; `flutter_localizations` pede `intl: ^0.20.3`. Pelo pub.dev, `test` 1.32.0 depende de `test_api: 0.7.14` e `test` 1.33.0 de `0.7.15`: a 1.32.0 é a mais nova que cabe no workspace.
- O modelo de app Android (Kotlin) da tag: `namespace` e `applicationId` vêm do mesmo identificador; Java e Kotlin em 17; `MainActivity : FlutterActivity()`; o `AndroidManifest.xml` não declara `INTERNET` nem tráfego sem TLS (o de `debug` e o de `profile` declaram `INTERNET`). O cache `material_fonts` (`MaterialFonts` em `flutter_cache.dart`) continua existindo, versão `fonts/3012db47f3130e62f7cc0beabff968a33cbec8d8/fonts.zip`.

**Pacotes** (API do pub.dev; licença pela etiqueta `license:` da nota do pacote; código-fonte baixado e lido)

- Versão mais nova, licença e plataformas: material_ui 1.11.1 BSD-3-Clause (seis); flutter_riverpod 3.5.0 MIT; go_router 18.1.4 BSD-3-Clause; dio 5.11.1 MIT; drift 2.35.4, drift_flutter 0.3.1, drift_dev 2.35.3, sqlite3 3.9.1 MIT; flutter_secure_storage 11.2.0 BSD-3-Clause; path_provider 2.1.6 BSD-3-Clause; path 1.9.1 BSD-3-Clause; pdfrx 3.1.0 MIT (exige Flutter ≥ 3.50.0 e Dart ^3.14.0), pdfrx_engine 0.9.6 MIT, pdfium_dart 0.4.4 MIT, rxdart 0.28.0 Apache-2.0, url_launcher 6.3.3 BSD-3-Clause; video_player 2.14.1 BSD-3-Clause (android, ios, macos, web); audioplayers 6.8.1 MIT (seis; `_linux` 4.3.0 e `_windows` 4.4.1 MIT); flutter_markdown_plus 1.0.12 BSD-3-Clause (o `flutter_markdown` foi descontinuado em favor dele); markdown 7.3.1 BSD-3-Clause; re_highlight 0.0.3 MIT; intl 0.20.3 BSD-3-Clause; json_annotation 4.12.0, json_serializable 6.15.2, build_runner 2.17.1, test 1.32.0 BSD-3-Clause; flutter_lints 6.0.0 BSD-3-Clause; file_picker 13.4.1 e android_file_picker 2.2.1 MIT; open_file 4.0.0 BSD-3-Clause; video_player_win 3.3.2 BSD-3-Clause.
- **Encaixe das ferramentas de geração:** build_runner 2.17.1 pede `build >=5.0.0 <5.1.0` e `analyzer >=14.3.0 <15.0.0`; json_serializable 6.15.2 aceita `build <6`, `analyzer <15` e `json_annotation >=4.12.0 <4.13.0`; drift_dev 2.35.3 aceita `build <6`, `analyzer >=13 <15` e `drift <2.36.0`; test 1.32.0 aceita `analyzer >=13 <15`. As faixas se cruzam (build 5.0.0, analyzer 14.7.0, source_gen 4.3.1, dart_style 3.1.14). Já built_value_generator 8.13.0 pede `build <5.0.0`, incompatível com build_runner 2.17.1: um dos motivos para json_serializable.
- **dio 5.11.1:** `abstract class HttpClientAdapter { Future<ResponseBody> fetch(RequestOptions options, Stream<Uint8List>? requestStream, Future<void>? cancelFuture); void close({bool force = false}); }`; `ResponseBody(Stream<Uint8List> stream, int statusCode, {String? statusMessage, bool isRedirect, void Function()? onClose, Map<String, List<String>>? headers})`, `ResponseBody.fromString(...)`, `ResponseBody.fromBytes(...)`; `QueuedInterceptor`; `DioExceptionType { connectionTimeout, sendTimeout, receiveTimeout, badCertificate, badResponse, cancel, connectionError, unknown, transformTimeout }`.
- **Riverpod 3.5.0:** `ProviderContainer.test({ProviderContainer? parent, List<Override> overrides, List<ProviderObserver>? observers, Retry? retry})`; `ProviderScope({Key? key, List<Override> overrides, observers, Retry? retry, required Widget child})`; `typedef Retry = Duration? Function(int retryCount, Object error)` (devolver `null` desliga a nova tentativa automática); `Override` sai de `package:flutter_riverpod/misc.dart`; `Provider.overrideWithValue`; `NotifierProvider`, `AsyncNotifierProvider`, `FutureProvider`, `StreamProvider`; extensão `WidgetTester.container()`.
- **go_router 18.1.4:** `GoRouter({required List<RouteBase> routes, ... redirect, refreshListenable, initialLocation, errorBuilder, onException ...})`; `StatefulShellRoute.indexedStack`, `StatefulShellBranch`, `StatefulNavigationShell.goBranch(int index, {bool initialLocation = false})`; `GoRouterState.uri` e `.pathParameters`.
- **drift 2.35.4:** `NativeDatabase.memory({bool logStatements, ...})`, `NativeDatabase(File file, ...)` e `static QueryExecutor NativeDatabase.createInBackground(File file, {...})` em `package:drift/native.dart`; `LazyDatabase(FutureOr<QueryExecutor> Function() opener, {...})`. **drift_flutter 0.3.1 não entra:** ele depende dos pacotes de fim de vida sqlite3_flutter_libs 0.6.0+eol e sqlcipher_flutter_libs 0.7.0+eol; o segundo não tem código, mas o seu LICENSE ainda traz os textos do OpenSSL e do SQLCipher, que o pub.dev classifica como `pixar`, `mit` e `bsd-3-clause-hp`, fora da lista permitida (e o verificador de licenças do P10 o recusaria). O app abre o banco com `NativeDatabase.createInBackground` e `path_provider`, que é o que o drift_flutter faria.
- **sqlite3 3.9.1:** o gancho de build baixa SQLite pré-compilado das releases do GitHub do pacote, conferindo SHA-256 gravados no pacote; Android (armv7a, aarch64, x86, x64), iOS, macOS, Linux e Windows. SQLite é domínio público.
- **flutter_secure_storage 11.2.0:** `const FlutterSecureStorage({iOptions, aOptions, lOptions, wOptions, ..., mOptions})`; `MacOsOptions({..., bool usesDataProtectionKeychain = true})`; `read({required String key})`, `write({required String key, required String? value})`, `delete({required String key})`.
- **pdfrx 3.1.0:** `PdfViewer.uri(Uri uri, {PdfViewerController? controller, PdfViewerParams params, int initialPageNumber = 1, Map<String, String>? headers, bool preferRangeAccess = false, Duration? timeout, ...})`, `PdfViewer.file(String path, {..., int initialPageNumber = 1})`, `PdfViewerController.goToPage(...)`, `pageCount`, `pageNumber`. O pdfium_dart 0.4.4 baixa o PDFium de `bblanchon/pdfium-binaries` no build e compila uma biblioteca nativa pequena (precisa do compilador C da plataforma; no Android, o NDK).
- **Mídia:** o arquivo de copyright do pacote `mpv` do Debian diz que os binários (inclusive a libmpv) são distribuídos sob GPL-3+. media_kit (Linux usa a libmpv do sistema), better_player_linux e mpv_kit usam libmpv; fvp usa a libmdk. Por isso: vídeo com video_player (Android, iOS, macOS) e `video_player_win` no Windows (P10); no Linux não há reprodutor de vídeo embutido que cumpra a regra de licença, e a prévia de vídeo ali é miniatura + "abrir com" (Pendências). Áudio com audioplayers nas cinco plataformas.
- **Seletor de arquivos no Android:** file_selector_android 0.5.2+11 lê o arquivo escolhido inteiro para um `byte[]` (tamanho lido como `int`) e o manda pelo canal antes de copiar — inviável para vídeos grandes. android_file_picker 2.2.1 (de file_picker 13.4.1), com `copyToCache` ligado (padrão), copia o documento para o cache com um fluxo de 64 KiB e devolve um caminho real em `PlatformFile.path`. `FilePicker.pickFiles({..., AndroidOptions androidOptions = const AndroidOptions(), ...}) → Future<List<PlatformFile>>`; `PlatformFile` tem `name`, `uri`, `path`, `lengthSync()`, `length()`.
- **Licenças transitivas conferidas:** listen 1.0.1, logging 1.3.0, crypto 3.0.8, http 1.6.0, web 1.1.2, ffi 2.2.0, hooks 2.2.0, code_assets 2.2.0, native_toolchain_c 0.19.6, cross_file 0.4.0, wakelock_plus 1.8.2, plugin_platform_interface 2.1.8, video_player_platform_interface 6.9.0 e os `flutter_secure_storage_*` são BSD-3-Clause; state_notifier 1.0.0, uuid 4.6.0, yaml 3.1.4, audio_session 0.2.4, audioplayers_platform_interface 7.2.0 e os `file_picker_*` são MIT; material_color_utilities 0.13.1 é Apache-2.0. O `html` 0.15.7 (dependência do video_player) aparece como `license:unknown` no pub.dev, mas o seu LICENSE é o texto da licença MIT sob um cabeçalho de autores, sem o título "MIT License" (lido no arquivo do pacote).
- **Chamadas de plataforma usadas pelas telas e pelos serviços:** video_player 2.14.1 `VideoPlayerController.networkUrl(Uri url, {..., Map<String, String> httpHeaders})`, `initialize()`, `play()`, `seekTo(Duration)`, `VideoPlayer`, `VideoProgressIndicator`; audioplayers 6.8.1 `AudioPlayer.setSourceUrl(String url, {String? mimeType})`, `seek(Duration)`, `pause()`, `resume()`, `onPositionChanged`, `onDurationChanged`, `dispose()`; path_provider 2.1.6 `getApplicationDocumentsDirectory()`, `getApplicationCacheDirectory()`, `getTemporaryDirectory()`; file_picker 13.4.1 `FilePicker.pickFiles(...) → Future<List<PlatformFile>>` e `FilePicker.pickFile(...) → Future<PlatformFile?>`; open_file 4.0.0 `OpenFile.open(String? filePath, {String? type, ...}) → Future<OpenResult>`; flutter_markdown_plus 1.0.12 `MarkdownBody({required String data, bool selectable = false, MarkdownTapLinkCallback? onTapLink, ...})`.
- **re_highlight 0.0.3:** `Highlight()..registerLanguage(String name, Mode lang)`; `HighlightResult highlight({required String code, required String language, bool ignoreIllegals = true})`; `TextSpanRenderer(TextStyle? base, Map<String, TextStyle> theme)` com `span`; temas `githubTheme` e `githubDarkTheme` (`package:re_highlight/styles/github.dart` e `github-dark.dart`); linguagens `langDart`, `langPython` etc. em `package:re_highlight/languages/<nome>.dart`.

**openapi-generator** (lido na fonte, tag `v7.27.0`; não executado)

- Versão mais nova no Maven Central: 7.27.0 (2026-11-02). `openapi-generator-cli-7.27.0.jar` tem 33.068.535 bytes e SHA-1 publicado `1c5eb64ca278d5b018342b15594353a6569fbc9a` (o Maven Central não publica SHA-256 desse arquivo).
- Gerador `dart-dio`: opções `pubName`, `sourceFolder` (padrão `src`), `serializationLibrary` (`built_value` padrão; `json_serializable` marcado BETA), `skipCopyWith`, `enumUnknownDefaultCase`, `finalProperties`, `clientName` (padrão: `pubName` em CamelCase, ou seja `SfmApi` — colidiria com a fachada). Com json_serializable ele escreve `lib/<pubName>.dart`, `lib/<sourceFolder>/api.dart` (cliente), `auth/*.dart`, `api/<tag>_api.dart`, `model/<modelo>.dart`, `deserialize.dart` e um `build.yaml`.
- Modelos de API: `class <Tag>Api { final Dio _dio; const <Tag>Api(this._dio); Future<Response<T>> <operationId>({required ..., CancelToken? cancelToken, Map<String, dynamic>? headers, Map<String, dynamic>? extra, ...}) }`; cada operação põe em `extra['secure']` a lista dos esquemas de segurança (vazia nas rotas públicas). Modelos: `@JsonSerializable(checked: true, createToJson: true, disallowUnrecognizedKeys: false, explicitToJson: true)`, campos `final`, `fromJson`, `toJson`, `==`, `hashCode`; campo obrigatório e anulável vira `T?` com `includeIfNull: true`; com `enumUnknownDefaultCase` cada enum ganha `unknownDefaultOpenApi`. Nomes: modelo = `modelNamePrefix` + nome em CamelCase; campo = nome JSON em camelCase (`next_cursor` → `nextCursor`); `File` e `Platform` não estão no mapa de tipos do Dart e virariam classes com esses nomes — o prefixo `Api` evita a colisão com `dart:io`.

**Contrato que este plano consome**

- Montei num arquivo só os fragmentos de `api/openapi.yaml` do P01 (Task 2), do P02A (Tasks 1, 5, 12, 13, 14, 15, 16) e do P02B (Tasks 10 e 11), como estavam em 2026-11-22 às 16h30: 33 caminhos, 42 operações, 45 schemas. `openapi3.T.Validate` do kin-openapi v0.153.0 aceita o resultado.
- Do P02A: códigos de erro de conta (`invalid_credentials`, `account_disabled`, `invalid_refresh_token`, `refresh_reused`, `session_ended`, `invalid_token` com 401; `setup_done`, `email_taken`, `last_admin` com 409); renovação com a geração anterior até 60 s devolve o token da geração atual; `content_url` é relativo e leva o token `t`; tus com `Location` relativo, metadados `name`, `parent_id`, `space_id`, `client_mtime`, `on_conflict`, `content_type`, e `Sfm-File-Id` e `Sfm-Version-Id` no `PATCH` final, no `HEAD` de um envio concluído e no `POST` de tamanho zero; SSE com `: connected`, `event: <tipo>` + `data: <json>`, batimento `: ping` a cada 25 s e fim do fluxo quando a sessão é revogada.
- Do P02B: miniatura `GET /v1/files/{id}/thumbnail?size=256|1024` com portador ou `t`, 404 `no_thumbnail`; `File.pipeline` opcional (`PipelineStatus` com `status` `processing|ready|partial` e `stages`).
- Do P02A (Task 13 dele, e contrato §4.5), conferido de novo na revisão de coerência: `Node` tem o campo opcional `file` (o mesmo `File` de `GET /v1/files/{id}`), que só `GET /v1/nodes/{id}/children` preenche, em cada arquivo da página; pastas e as outras rotas de nó vêm sem ele.

**Arquivos de teste e cores** (Python 3.12 desta máquina)

- O PNG de 1×1 de 70 bytes da Task 5 foi montado com `zlib` e `struct` e reconhecido por `file` (`PNG image data, 1 x 1, 8-bit/color RGBA`) e pelo `sips` do macOS.
- O PDF de duas páginas da Task 21, gerado pelo mesmo algoritmo da função Dart de lá, tem 844 bytes e foi lido como duas páginas ("Page one" e "Page two") pelo pypdf 6.19.0 em modo estrito e pelo MuPDF.
- Contraste WCAG 2 dos pares de cor da identidade proposta (Task 13), pela fórmula de luminância relativa: claro — sucesso 5,25, contêiner de sucesso 10,54, aviso 6,45, contêiner de aviso 13,30, IA 6,09, contêiner de IA 13,23; escuro — 7,65, 7,52, 7,74, 7,19, 7,13 e 6,57. Todos acima de 4,5.

**Ferramentas e ambiente**

- GitHub Actions, última versão de cada ação pela API de releases: `actions/checkout` v7.0.1, `actions/setup-java` v6.3.0, `actions/upload-artifact` v7.0.2, `reactivecircus/android-emulator-runner` v2.38.0, `subosito/flutter-action` v2.23.0. O README da `flutter-action` aceita `flutter-version-file` apontando para um `.fvmrc`; o da `android-emulator-runner` traz o passo que libera o KVM nos runners Ubuntu.
- Nesta máquina: Java 17.0.13, Node 24.21; Android SDK com build-tools 36.0.0, 36.1.0 e 37.0.0, plataforma `android-36.1`, emulador; sem NDK e sem imagem de sistema.

## A verificar no início

A Task 1 roda estes comandos, nesta ordem, antes de qualquer código, e escreve o resultado de cada um em `/tmp/p08-checks.txt` (fora do repositório): `<n>: ok` ou `<n>: <o que veio> -> <o que muda>`.

| # | Suposição | Comando | Esperado | Se diferir |
|---|---|---|---|---|
| 1 | P02 (partes A e B) integrado e verde | `git switch main && make ci` | última linha `SMOKE PASS` | parar: este plano depende do P02 |
| 2 | Flutter instalado e fixado | `flutter --version` | `Flutter 3.50.1 • channel stable` e `Dart 3.14.0` | instalar como no Step 2 da Task 1 |
| 3 | Android pronto | `flutter doctor -v` | seção `Android toolchain` sem `✗`; licenças aceitas | `flutter doctor --android-licenses`; o NDK é baixado pelo Gradle no primeiro build |
| 4 | Java 17 para o gerador | `java -version` | `17.` | instalar um JDK 17; o CI usa `actions/setup-java` |
| 5 | Opções do `flutter create` | `flutter create --help \| grep -E -- '--(platforms\|org\|project-name\|empty\|pub)'` | as cinco | ajustar o comando da Task 21 |
| 6 | Opções do `gen-l10n` | `flutter gen-l10n --help \| grep -E -- '--(arb-dir\|output-dir\|template-arb-file\|output-localization-file\|output-class\|header\|nullable-getter)'` | as sete | ajustar `l10n.yaml` (Task 15) |
| 7 | Workspace do pub com membros Flutter | `cd apps && flutter pub get` (Task 1, Step 6) e, na Task 8, `cd apps/shared/sfm_core && flutter test` | `Got dependencies!`; os testes rodam a partir do membro | se `resolution: workspace` falhar com Flutter, tirar os membros da lista `workspace:` e usar `path:` sem `resolution`, e registrar em "Pendências de interface" (o P10 lê esta forma) |
| 8 | Resolução das versões fixadas | `cd apps && flutter pub get` depois da Task 2, da 9 e da 15 | sem conflito | trocar só a versão que conflita pela mais nova que resolve e registrar no commit |
| 9 | Fontes do Material no cache | `ls "$(dirname "$(command -v flutter)")/cache/artifacts/material_fonts"` | `Roboto-Regular.ttf`, `Roboto-Medium.ttf`, `Roboto-Bold.ttf` e `MaterialIcons-Regular.otf` | apontar `referenceFonts` (Task 13) para os nomes que existirem |
| 10 | `FLUTTER_ROOT` visível nos testes | na Task 13, o teste `reference fonts load from the SDK` | passa | ler a raiz do SDK de `Platform.resolvedExecutable` (três níveis acima de `flutter_tester`) |
| 11 | Ganchos de build nativos (sqlite3, PDFium) no `flutter test` do host | na Task 9, `flutter test test/local_cache_test.dart` | passa | `flutter config --enable-native-assets` e registrar no README de `apps/` |
| 12 | Nomes gerados | na Task 2, `grep -l "class ApiFile \|class ApiNodePage \|class NodesApi " -r apps/shared/sfm_api/lib/src/generated` | os três arquivos | adaptar só os mapeadores (Task 8) e as chamadas da fachada (Tasks 4 a 6); as assinaturas públicas da fachada não mudam |
| 13 | `flutter test` roda teste de integração num dispositivo | `flutter test --help \| grep -E -- '(-d\|--device-id)'` | a opção existe | usar `flutter drive --driver=test_driver/integration_test.dart --target=integration_test/app_flow_test.dart` |
| 14 | O `smoke.sh` deixa o que o passo novo usa | `grep -n 'admin_email=\|admin_password=\|^api=' infra/scripts/smoke.sh; grep -n '^echo "[0-9]' infra/scripts/smoke.sh \| tail -1` | as três variáveis e o número N do último passo | usar os nomes que existirem; o passo novo é N+1 |
| 15 | O `Makefile` e os workflows do P01/P02 | `grep -n "^ci:\|^shellcheck:\|^actionlint:" Makefile; ls .github/workflows` | `ci`, `shellcheck`, `actionlint`; `server.yml` e `repo.yml` | acrescentar ao que existir |
| 16 | O `file` de cada arquivo na listagem de uma pasta (P02 parte A, Task 13; contrato §4.5) | `awk '/^    Node:/,/^    NodePage:/' api/openapi.yaml \| grep -cF 'file: { $ref: "#/components/schemas/File" }'` | `1` | parar: as Tasks 5, 8, 11 e 18 dependem desse campo do P02 parte A |

O que só a execução confirma, nas tarefas indicadas: que o openapi-generator gera código que compila sem ajuste (Task 2), que o `MaterialUiCompatibilityBridge` dá tema e localização aos widgets de Markdown e de vídeo (Task 19, teste `markdown preview renders inside the legacy scope`), que o PDFium e o SQLite descem pelos ganchos no build Android (Task 21) e que o teste de integração passa no emulador API 34 do CI (Task 22).

## Mapa de arquivos

```
apps/pubspec.yaml  apps/pubspec.lock  apps/.fvmrc  apps/analysis_options.yaml           Task 1 (a lista workspace: cresce na Task 21)
apps/tool/check-flutter-version.sh  apps/tool/tests/check-flutter-version.test.sh      Task 1
apps/shared/{sfm_api,sfm_core,sfm_ui,sfm_app}/pubspec.yaml  analysis_options.yaml        Task 1
apps/shared/{sfm_api,sfm_core,sfm_ui,sfm_app}/lib/<pacote>.dart                         Task 1 (os exports crescem)
apps/README.md  .gitignore  Makefile  (Modify)                                          Task 1 (o Makefile cresce nas Tasks 2, 9, 15, 21, 22)
apps/tool/openapi-generate.sh  apps/tool/openapi-templates/header.mustache             Task 2
apps/shared/sfm_api/build.yaml  lib/models.dart  lib/src/generated/  (gerado)          Task 2
apps/shared/sfm_api/test/generated_models_test.dart                                    Task 2
apps/shared/sfm_api/lib/testing.dart                                                    Task 3 (cresce nas Tasks 5, 6, 7)
apps/shared/sfm_api/lib/src/testing/fake_server.dart  fake_router.dart  fake_accounts.dart   Task 3
apps/shared/sfm_api/test/fake_server_accounts_test.dart                                Task 3
apps/shared/sfm_api/lib/src/api.dart  errors.dart  tokens.dart  token_refresh.dart      Task 4
apps/shared/sfm_api/lib/src/endpoints/auth_endpoints.dart  admin_endpoints.dart         Task 4
apps/shared/sfm_api/test/api_auth_test.dart  errors_test.dart                           Task 4
apps/shared/sfm_api/lib/src/endpoints/nodes_endpoints.dart  files_endpoints.dart  tags_endpoints.dart   Task 5
apps/shared/sfm_api/lib/src/testing/fake_files.dart  test/support.dart  test/api_files_test.dart        Task 5 (support.dart cresce na Task 7)
apps/shared/sfm_api/lib/src/tus_uploader.dart  lib/src/testing/fake_tus.dart  test/tus_uploader_test.dart   Task 6
apps/shared/sfm_api/lib/src/event_stream.dart  lib/src/testing/fake_events.dart  test/event_stream_test.dart   Task 7
apps/shared/sfm_core/lib/platform.dart  lib/testing.dart  lib/src/models.dart  lib/src/mapping.dart     Task 8 (testing.dart cresce na Task 9)
apps/shared/sfm_core/lib/src/platform/unsupported_background_transfers.dart  lib/src/testing/fake_platform_services.dart   Task 8
apps/shared/sfm_core/test/fixtures.dart  platform_types_test.dart  mapping_test.dart    Task 8
apps/shared/sfm_core/build.yaml  lib/src/cache/database.dart  database.g.dart (gerado)  local_cache.dart  drift_local_cache.dart   Task 9
apps/shared/sfm_core/lib/src/testing/memory_local_cache.dart  test/local_cache_test.dart                 Task 9
apps/shared/sfm_core/lib/src/connection/local_address.dart  server_address.dart  servers.dart            Task 10
apps/shared/sfm_core/lib/src/session/secure_token_store.dart  session_controller.dart                    Task 10
apps/shared/sfm_core/lib/src/settings/settings_controller.dart  lib/providers.dart                       Task 10 (providers.dart cresce nas Tasks 11, 12)
apps/shared/sfm_core/test/support.dart  local_address_test.dart  session_controller_test.dart  settings_controller_test.dart   Task 10 (support.dart cresce na Task 12)
apps/shared/sfm_core/lib/src/repositories/fresh.dart  nodes_repository.dart  files_repository.dart  tags_repository.dart   Task 11
apps/shared/sfm_core/test/repositories_test.dart                                       Task 11
apps/shared/sfm_core/lib/src/transfers/transfer.dart  folder_plan.dart  transfer_manager.dart            Task 12
apps/shared/sfm_core/test/transfer_manager_test.dart                                   Task 12
apps/shared/sfm_ui/lib/src/tokens.dart  theme.dart  type_scale.dart  breakpoints.dart   Task 13
apps/shared/sfm_ui/lib/testing.dart  lib/src/testing/tolerant_comparator.dart  reference_fonts.dart      Task 13
apps/shared/sfm_ui/test/flutter_test_config.dart  test/theme_test.dart                 Task 13
apps/shared/sfm_ui/lib/src/components/*.dart  lib/gallery.dart  lib/src/gallery.dart   Task 14
apps/shared/sfm_ui/test/components_test.dart  gallery_golden_test.dart  goldens/*.png  Task 14
apps/shared/sfm_app/l10n.yaml  lib/l10n/app_en.arb  app_pt.arb  lib/src/l10n/ (gerado)  Task 15 (os ARB crescem nas Tasks 16 a 20)
apps/shared/sfm_app/lib/sfm_app.dart  extension_points.dart  lib/src/app.dart  router.dart  formatting.dart   Task 15
apps/shared/sfm_app/lib/src/shell/app_shell.dart  status_area.dart  commands.dart  search_unavailable.dart   Task 15 (app_shell.dart cresce na Task 18)
apps/shared/sfm_app/lib/src/widgets/file_badges.dart  lib/src/screens/**  (esqueletos)  Task 15
apps/shared/sfm_app/test/support/harness.dart  l10n_test.dart  router_test.dart  shell_test.dart  formatting_test.dart   Task 15 (harness.dart cresce na Task 17)
apps/shared/sfm_app/lib/src/screens/connect/  setup/  login/  error_messages.dart     Task 16
apps/shared/sfm_app/test/screens/onboarding_test.dart                                  Task 16
apps/shared/sfm_app/lib/src/screens/home/  favorites/  lib/src/providers.dart         Task 17 (providers.dart cresce nas Tasks 18 e 20)
apps/shared/sfm_app/lib/src/widgets/file_list.dart  thumbnail_image.dart  file_icons.dart  offline_banner.dart   Task 17
apps/shared/sfm_app/test/screens/home_test.dart                                        Task 17
apps/shared/sfm_app/lib/src/screens/browse/  lib/src/incoming/incoming_shares.dart     Task 18
apps/shared/sfm_app/test/screens/browse_test.dart                                      Task 18
apps/shared/sfm_app/lib/src/screens/file/  lib/src/preview/                            Task 19
apps/shared/sfm_app/test/preview_spec_test.dart  test/screens/file_detail_test.dart    Task 19
apps/shared/sfm_app/lib/src/screens/trash/  transfers/  settings/  admin/              Task 20
apps/shared/sfm_app/test/screens/trash_transfers_settings_admin_test.dart              Task 20
apps/android/   (flutter create)  pubspec.yaml  analysis_options.yaml  lib/main.dart  lib/android_platform_services.dart  lib/gallery_main.dart   Task 21
apps/android/android/app/build.gradle.kts  AndroidManifest.xml  kotlin/com/syvoray/sfm/MainActivity.kt   Task 21
apps/android/test/android_platform_services_test.dart  integration_test/app_flow_test.dart  two_page_pdf.dart   Task 21
apps/shared/sfm_api/tool/api_smoke.dart  infra/scripts/smoke.sh (Modify)               Task 22
apps/shared/{sfm_ui,sfm_app}/dart_test.yaml  test/reference/                          Task 22
.github/workflows/apps.yml  .github/workflows/repo.yml (Modify)  CONTRIBUTING.md (Modify)   Task 22
```

Convenções dos blocos abaixo:

- Nos testes Dart os `import` são omitidos. Pacotes de teste: `test` em `sfm_api` (Dart puro); `flutter_test` nos outros. Sem biblioteca de mock: os dublês são o `SfmFakeServer` (Tasks 3 a 7), o `FakePlatformServices` (Task 8) e o `MemoryLocalCache` (Task 9).
- Rode cada teste a partir do diretório do pacote: `cd apps/shared/<pacote> && dart test <arquivo>` em `sfm_api`, `flutter test <arquivo>` nos outros.
- Depois de mexer em `api/openapi.yaml`, numa tabela do drift ou num ARB, rode `make apps-generate` e inclua o código gerado no mesmo commit.
- Modelos de domínio e tipos de plataforma (Task 8) são imutáveis e têm `==`, `hashCode` e `toString` sobre todos os campos; datas comparam pelo instante.
- Textos de interface aparecem nas tabelas de chaves ARB de cada tarefa, em inglês e português; os testes de widget procuram pelo texto em inglês (o idioma padrão dos testes) ou pela `Key`.

---

### Task 1: Verificações iniciais, Flutter fixado e o workspace

**Files:**
- Create: `apps/pubspec.yaml`, `apps/.fvmrc`, `apps/analysis_options.yaml`
- Create: `apps/shared/sfm_api/pubspec.yaml`, `analysis_options.yaml`, `lib/sfm_api.dart`; o mesmo trio em `sfm_core`, `sfm_ui` e `sfm_app`
- Create: `apps/tool/check-flutter-version.sh`
- Modify: `apps/README.md`, `.gitignore`, `Makefile`
- Test: `apps/tool/tests/check-flutter-version.test.sh`

**Interfaces:**
- Consumes: `make ci`, `check-headers` e o cabeçalho SPDX (P01); o contrato montado pelo P02.
- Produces:
  - O workspace: `apps/pubspec.yaml` com `workspace:` listando `shared/sfm_api`, `shared/sfm_core`, `shared/sfm_ui` e `shared/sfm_app` (a Task 21 acrescenta `android`); cada membro com `resolution: workspace`, `environment` `sdk: ^3.14.0` (e `flutter: ">=3.50.0"` nos pacotes Flutter) e dependências entre pacotes na forma `sfm_core:` + `path: ../sfm_core`. Todas as dependências deste plano entram já aqui, com versão exata, para a resolução ser conferida uma vez.
  - `apps/tool/check-flutter-version.sh [fvmrc]` (padrão `apps/.fvmrc`): lê a versão de `{"flutter": "<versão>"}`; roda `${FLUTTER:-flutter} --version --machine` e compara com `frameworkVersion`. Sai com 0 e imprime `flutter <versão> ok`; com 1 e `flutter <achada> found, apps/.fvmrc pins <fixada>` quando difere; com 1 e `flutter not found; install Flutter <fixada> (see apps/README.md)` sem Flutter; com 2 e `apps/.fvmrc has no "flutter" version` quando o arquivo não tem a chave.
  - Alvos `make apps-bootstrap` (teste e checagem da versão, depois `flutter pub get` em `apps/`), `make apps-analyze` (`dart format` sem mudanças e `flutter analyze` sem achados) e `make apps-test` (`dart test` em `sfm_api`, `flutter test --exclude-tags reference` nos outros; pacote sem `test/` é pulado).

- [ ] **Step 1: Branch de trabalho**

```bash
git switch main
git switch -c p08-apps-foundation
```

Expected: `git branch --show-current` imprime `p08-apps-foundation`.

- [ ] **Step 2: Instalar e fixar o Flutter**

```bash
mkdir -p "$HOME/development" && cd "$HOME/development"
curl -fLO https://storage.googleapis.com/flutter_infra_release/releases/stable/macos/flutter_macos_arm64_3.50.1-stable.zip
echo "872883d49965e0cc1d8e477d2d87f2f45930d13f94b34889e53783586f04c715  flutter_macos_arm64_3.50.1-stable.zip" | shasum -a 256 -c -
unzip -q flutter_macos_arm64_3.50.1-stable.zip && mv flutter flutter-3.50.1 && rm flutter_macos_arm64_3.50.1-stable.zip
echo 'export PATH="$HOME/development/flutter-3.50.1/bin:$PATH"' >> "$HOME/.zshrc"
export PATH="$HOME/development/flutter-3.50.1/bin:$PATH"
flutter --version && flutter --version --machine | grep frameworkVersion
```

Expected: `flutter_macos_arm64_3.50.1-stable.zip: OK`; `Flutter 3.50.1 • channel stable` e `Dart 3.14.0`; a última linha contém `"frameworkVersion": "3.50.1"` (o script deste passo lê essa chave; se ela tiver outro nome, ajuste o `sed` do Step 5).

- [ ] **Step 3: Rodar "A verificar no início"**

Rode as linhas 1 a 6 e 13 a 16 da tabela, na ordem, e anote cada uma em `/tmp/p08-checks.txt`. As linhas 7 a 12 são conferidas nos passos e tarefas que elas citam; anote-as quando chegar lá. Uma linha 1 vermelha interrompe o plano.

- [ ] **Step 4: Write the failing test**

`apps/tool/tests/check-flutter-version.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

checker="$(cd "$(dirname "$0")/.." && pwd)/check-flutter-version.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

fake_flutter() { # version -> path of a fake flutter that reports it
  printf '#!/usr/bin/env bash\necho '"'"'{"frameworkVersion":"%s","channel":"stable","dartSdkVersion":"3.14.0"}'"'"'\n' "$1" > "$tmp/flutter-$1"
  chmod +x "$tmp/flutter-$1"
  echo "$tmp/flutter-$1"
}

printf '{"flutter": "3.50.1"}\n' > "$tmp/.fvmrc"

out="$(FLUTTER="$(fake_flutter 3.50.1)" bash "$checker" "$tmp/.fvmrc")" || fail "matching version must pass: $out"
[ "$out" = "flutter 3.50.1 ok" ] || fail "unexpected output: $out"

set +e
out="$(FLUTTER="$(fake_flutter 3.47.9)" bash "$checker" "$tmp/.fvmrc" 2>&1)"; code=$?
set -e
[ "$code" -eq 1 ] || fail "a different version must exit 1, got $code"
[ "$out" = "flutter 3.47.9 found, apps/.fvmrc pins 3.50.1" ] || fail "mismatch message: $out"

set +e
out="$(FLUTTER="$tmp/no-such-flutter" bash "$checker" "$tmp/.fvmrc" 2>&1)"; code=$?
set -e
[ "$code" -eq 1 ] || fail "a missing flutter must exit 1, got $code"
[ "$out" = "flutter not found; install Flutter 3.50.1 (see apps/README.md)" ] || fail "missing message: $out"

printf '{}\n' > "$tmp/.fvmrc"
set +e
out="$(FLUTTER="$(fake_flutter 3.50.1)" bash "$checker" "$tmp/.fvmrc" 2>&1)"; code=$?
set -e
[ "$code" -eq 2 ] || fail "a .fvmrc without a version must exit 2, got $code"
[ "$out" = 'apps/.fvmrc has no "flutter" version' ] || fail "no-version message: $out"

echo "PASS"
```

- [ ] **Step 5: Run test to verify it fails, then implement the script**

Run: `bash apps/tool/tests/check-flutter-version.test.sh`
Expected: FAIL com `matching version must pass:` (o script não existe).

Implemente `apps/tool/check-flutter-version.sh` conforme a interface (cabeçalho SPDX depois do shebang, `set -euo pipefail`). A versão fixada sai de `sed -n 's/.*"flutter"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p'`; a instalada, de `sed -n 's/.*"frameworkVersion"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p'` sobre a saída de `--version --machine`. Mensagens de erro vão para stderr.

Run: `bash apps/tool/tests/check-flutter-version.test.sh`
Expected: `PASS`.

- [ ] **Step 6: Criar o workspace**

`apps/.fvmrc`, conteúdo exato:

```json
{"flutter": "3.50.1"}
```

`apps/pubspec.yaml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: sfm_workspace
description: Dart workspace of the SFM apps. Not a package.
publish_to: none

environment:
  sdk: ^3.14.0

workspace:
  - shared/sfm_api
  - shared/sfm_core
  - shared/sfm_ui
  - shared/sfm_app
```

`apps/analysis_options.yaml` (lints compartilhados; cada pacote inclui este arquivo e acrescenta as próprias exclusões):

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
include: package:flutter_lints/flutter.yaml

analyzer:
  language:
    strict-casts: true
    strict-raw-types: true
  errors:
    todo: ignore

formatter:
  page_width: 100

linter:
  rules:
    - always_declare_return_types
    - avoid_print
    - directives_ordering
    - prefer_final_locals
    - prefer_single_quotes
    - require_trailing_commas
    - unawaited_futures
    - unnecessary_lambdas
```

`apps/shared/sfm_api/pubspec.yaml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: sfm_api
description: Typed client of the SFM API, resumable uploads, server-sent events and a fake server for tests.
publish_to: none
version: 0.1.0
resolution: workspace

environment:
  sdk: ^3.14.0

dependencies:
  dio: 5.11.1
  json_annotation: 4.12.0

dev_dependencies:
  build_runner: 2.17.1
  flutter_lints: 6.0.0
  json_serializable: 6.15.2
  test: 1.32.0
```

`apps/shared/sfm_core/pubspec.yaml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: sfm_core
description: Domain models, session, repositories, transfers and local cache of the SFM apps.
publish_to: none
version: 0.1.0
resolution: workspace

environment:
  sdk: ^3.14.0
  flutter: ">=3.50.0"

dependencies:
  flutter:
    sdk: flutter
  sfm_api:
    path: ../sfm_api
  dio: 5.11.1
  drift: 2.35.4
  flutter_riverpod: 3.5.0
  flutter_secure_storage: 11.2.0
  path: 1.9.1
  path_provider: 2.1.6

dev_dependencies:
  flutter_test:
    sdk: flutter
  build_runner: 2.17.1
  drift_dev: 2.35.3
  flutter_lints: 6.0.0
```

`apps/shared/sfm_ui/pubspec.yaml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: sfm_ui
description: Design system of the SFM apps. Tokens, themes and components; no text of its own.
publish_to: none
version: 0.1.0
resolution: workspace

environment:
  sdk: ^3.14.0
  flutter: ">=3.50.0"

dependencies:
  flutter:
    sdk: flutter
  # package:sfm_ui/testing.dart (golden comparator and reference fonts) is shared with sfm_app's tests.
  flutter_test:
    sdk: flutter
  material_ui: 1.11.1

dev_dependencies:
  flutter_lints: 6.0.0

flutter:
  uses-material-design: true
```

`apps/shared/sfm_app/pubspec.yaml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: sfm_app
description: Screens, routes and translations of the SFM apps, and runSfm.
publish_to: none
version: 0.1.0
resolution: workspace

environment:
  sdk: ^3.14.0
  flutter: ">=3.50.0"

dependencies:
  flutter:
    sdk: flutter
  flutter_localizations:
    sdk: flutter
  sfm_api:
    path: ../sfm_api
  sfm_core:
    path: ../sfm_core
  sfm_ui:
    path: ../sfm_ui
  audioplayers: 6.8.1
  flutter_markdown_plus: 1.0.12
  flutter_riverpod: 3.5.0
  go_router: 18.1.4
  intl: 0.20.3
  markdown: 7.3.1
  material_ui: 1.11.1
  path: 1.9.1
  pdfrx: 3.1.0
  re_highlight: 0.0.3
  video_player: 2.14.1

dev_dependencies:
  flutter_test:
    sdk: flutter
  flutter_lints: 6.0.0

flutter:
  uses-material-design: true
```

`analysis_options.yaml` de cada pacote: `include: ../../analysis_options.yaml` mais as exclusões, com o cabeçalho SPDX:

| Pacote | `analyzer.exclude` |
|---|---|
| `sfm_api` | `lib/src/generated/**`, `"**/*.g.dart"` |
| `sfm_core` | `"**/*.g.dart"` |
| `sfm_ui` | (nenhuma) |
| `sfm_app` | `lib/src/l10n/**` |

Os quatro `lib/<pacote>.dart` começam só com o cabeçalho, um comentário de biblioteca de uma linha (o conteúdo de "Pacote em `apps/shared/`" da spec §14.1, em inglês) e `library;`. As tarefas seguintes acrescentam os `export`.

Run: `cd apps && flutter pub get`
Expected: `Got dependencies!` sem conflito (linhas 7 e 8 de "A verificar no início"; anote o resultado). Um `pubspec.lock` aparece em `apps/`, e nenhum nos membros.

- [ ] **Step 7: `.gitignore`, `apps/README.md` e os alvos `make`**

Acrescente ao `.gitignore` da raiz:

```
# Flutter workspace (apps/)
.dart_tool/
apps/.tools/
apps/**/build/
apps/**/.flutter-plugins-dependencies
apps/**/*.iml
# Images written by a failing golden test
apps/**/test/failures/
```

`apps/README.md` passa a descrever, em inglês: o layout do workspace (`shared/sfm_api`, `sfm_core`, `sfm_ui`, `sfm_app` e um projeto por plataforma) e o papel de cada pacote (spec §14.1); os pré-requisitos (Flutter na versão de `apps/.fvmrc`, Java 17 para gerar o cliente, Android SDK e um emulador para o teste de integração); e os alvos `make apps-*` (cada tarefa que cria um alvo acrescenta uma linha).

No `Makefile` da raiz:

```make
FLUTTER ?= flutter
APPS_SHARED := shared/sfm_api shared/sfm_core shared/sfm_ui shared/sfm_app
APPS_FLUTTER := shared/sfm_core shared/sfm_ui shared/sfm_app

.PHONY: apps-bootstrap apps-analyze apps-test

apps-bootstrap:
	bash apps/tool/tests/check-flutter-version.test.sh
	bash apps/tool/check-flutter-version.sh apps/.fvmrc
	cd apps && $(FLUTTER) pub get

apps-analyze:
	cd apps && dart format --output=none --set-exit-if-changed $(APPS_SHARED)
	cd apps && $(FLUTTER) analyze

apps-test:
	@if [ -d apps/shared/sfm_api/test ]; then cd apps/shared/sfm_api && dart test; fi
	@for d in $(APPS_FLUTTER); do \
	  [ -d apps/$$d/test ] || continue; \
	  echo "== apps/$$d"; (cd apps/$$d && $(FLUTTER) test --exclude-tags reference) || exit 1; \
	done
```

Run: `make apps-bootstrap && make apps-analyze && make apps-test`
Expected: `PASS`, `flutter 3.50.1 ok`, `Got dependencies!`; `No issues found!`; `apps-test` sem saída de teste (nenhum pacote tem `test/` ainda) e código 0.

- [ ] **Step 8: Verificar cabeçalhos e commit**

Run: `git add -A && make check-headers`
Expected: código 0.

```bash
git commit -s -m "build(apps): add the Flutter workspace, pinned SDK and shared lints" \
  -m "Start-up checks:" -m "$(cat /tmp/p08-checks.txt)"
```

---

### Task 2: Cliente gerado do contrato

**Files:**
- Create: `apps/tool/openapi-generate.sh`, `apps/tool/openapi-templates/header.mustache`
- Create: `apps/shared/sfm_api/build.yaml`, `apps/shared/sfm_api/lib/models.dart`
- Create (gerado): `apps/shared/sfm_api/lib/src/generated/` (Dart do gerador e `.g.dart` do build_runner)
- Modify: `Makefile`, `apps/shared/sfm_api/lib/sfm_api.dart`, `apps/README.md`
- Test: `apps/shared/sfm_api/test/generated_models_test.dart`

**Interfaces:**
- Consumes: `api/openapi.yaml` (P01, P02A, P02B); o workspace (Task 1).
- Produces:
  - Escolha do gerador: **openapi-generator 7.27.0, gerador `dart-dio`, serialização json_serializable**. Motivos: lê OpenAPI 3.0.3 por inteiro; gera sobre dio, o cliente HTTP do contrato (§6.4); cada operação já diz em `extra['secure']` se a rota é pública; json_serializable gera classes simples, e as versões dele, do build_runner e do drift_dev se encaixam, ao contrário de built_value (ver "Fatos verificados"). O jar roda com Java 17, já presente na máquina e nos runners.
  - `apps/tool/openapi-generate.sh`: baixa o jar 7.27.0 do Maven Central para `apps/.tools/` (uma vez), confere o SHA-1 `1c5eb64ca278d5b018342b15594353a6569fbc9a`, gera num diretório temporário com as opções abaixo, troca `apps/shared/sfm_api/lib/src/generated/` pelo `lib/src/generated/` gerado, copia o `lib/sfm_api.dart` gerado como `lib/src/generated/generated.dart`, roda `dart format` nele e depois `dart run build_runner build --delete-conflicting-outputs` em `sfm_api`. Opções: `-g dart-dio`, `-t apps/tool/openapi-templates`, `--model-name-prefix Api`, `--additional-properties=pubName=sfm_api,sourceFolder=src/generated,serializationLibrary=json_serializable,skipCopyWith=true,enumUnknownDefaultCase=true,clientName=SfmApiClient`, `--global-property=apiTests=false,modelTests=false,apiDocs=false,modelDocs=false`.
  - `package:sfm_api/models.dart`: `export 'src/generated/generated.dart';` — os tipos `Api*` (um por schema: `ApiFile`, `ApiNode`, `ApiNodePage`, `ApiSpace`, `ApiUser`, `ApiSession`, `ApiAuthSession`, `ApiFileVersion`, `ApiTagCount`, `ApiTagInput`, `ApiTag`, `ApiServerInfo`, `ApiPipelineStatus`, `ApiPipelineStage`…, com os enums `ApiMediaKind`, `ApiNodeKind`, `ApiNodeSort`, `ApiFileSort`, `ApiTagSource`, `ApiUserRole`, `ApiPlatform`) e as classes de operação `AuthApi`, `AdminApi`, `NodesApi`, `FilesApi`, `TagsApi`, `SystemApi`, `RawApi`. Campos em camelCase (`next_cursor` → `nextCursor`); enums de topo com valores em camelCase e o caso `unknownDefaultOpenApi`; enums em linha (`ApiSpace.kind`, `ApiPipelineStatus.status`, `ApiPipelineStage.state`…) são lidos pelo `toString()`, que devolve o valor do contrato.
  - Alvos `make apps-generate` (este script; as Tasks 9 e 15 acrescentam o build_runner do `sfm_core` e o `gen-l10n`) e `make apps-check-generated` (regenera e falha com `generated code is out of date: run 'make apps-generate' and commit` se `git status --porcelain -- apps api` não for vazio).

- [ ] **Step 1: Write the failing test**

`apps/shared/sfm_api/test/generated_models_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

const _id = '018f3b5e-7c1a-7000-8000-000000000010';

Map<String, Object?> contractFile() => {
      'id': _id,
      'space_id': '018f3b5e-7c1a-7000-8000-000000000001',
      'parent_id': '018f3b5e-7c1a-7000-8000-000000000002',
      'name': 'contract.pdf',
      'path': '/Docs/contract.pdf',
      'size': 12,
      'mime': 'application/pdf',
      'sha256': 'ab12',
      'version_id': '018f3b5e-7c1a-7000-8000-000000000003',
      'version_no': 2,
      'client_mtime': null,
      'media_kind': null,
      'category': null,
      'created_by': '018f3b5e-7c1a-7000-8000-000000000004',
      'created_at': '2026-11-22T10:00:00Z',
      'updated_at': '2026-11-22T10:05:00Z',
      'favorite': false,
      'tags': [
        {'name': 'aluguel', 'source': 'user'},
        {'name': 'reajuste', 'source': 'ai'},
      ],
      'content_url': '/v1/files/$_id/content?t=abc',
      'pipeline': {
        'version_id': '018f3b5e-7c1a-7000-8000-000000000003',
        'status': 'partial',
        'stages': {
          'probe': {'state': 'done', 'updated_at': '2026-11-22T10:01:00Z'},
          'describe': {'state': 'waiting_model', 'reason': 'model:vision', 'updated_at': '2026-11-22T10:02:00Z'},
        },
      },
    };

void main() {
  test('ApiFile reads a contract-shaped file, nullable fields and the pipeline', () {
    final file = ApiFile.fromJson(contractFile());
    expect(file.name, 'contract.pdf');
    expect(file.clientMtime, isNull);
    expect(file.mediaKind, isNull);
    expect(file.createdAt, DateTime.utc(2026, 11, 22, 10));
    expect(file.tags.map((t) => t.source), [ApiTagSource.user, ApiTagSource.ai]);
    expect(file.pipeline!.status.toString(), 'partial');
    expect(file.pipeline!.stages['describe']!.state.toString(), 'waiting_model');
    expect(file.pipeline!.stages['describe']!.reason, 'model:vision');
  });

  test('a value a newer server added to an enum does not break parsing', () {
    final node = ApiNode.fromJson({
      'id': _id, 'space_id': _id, 'parent_id': null, 'kind': 'symlink', 'name': '', 'size': 0,
      'mime': '', 'current_version_id': null, 'created_by': _id,
      'created_at': '2026-11-22T10:00:00Z', 'updated_at': '2026-11-22T10:00:00Z', 'trashed_at': null,
    });
    expect(node.kind, ApiNodeKind.unknownDefaultOpenApi);
    expect(node.parentId, isNull);
  });

  test('a last page keeps next_cursor as an explicit null', () {
    final page = ApiNodePage.fromJson({'items': <Object?>[], 'next_cursor': null});
    expect(page.nextCursor, isNull);
    expect(page.toJson().containsKey('next_cursor'), isTrue);
  });

  test('server-info limits are integers keyed by name', () {
    final info = ApiServerInfo.fromJson({
      'name': 'Syvoray File Master', 'version': '0.1.0', 'commit': 'abc', 'api_version': 'v1',
      'instance_id': _id, 'min_client_version': '0.1.0', 'features': ['files'],
      'limits': {'max_upload_bytes': 53687091200},
    });
    expect(info.limits['max_upload_bytes'], 53687091200);
    expect(info.features, ['files']);
  });

  test('there is one operations class per contract tag', () {
    final dio = Dio();
    expect([AuthApi(dio), AdminApi(dio), NodesApi(dio), FilesApi(dio), TagsApi(dio), SystemApi(dio)], hasLength(6));
  });
}
```

Imports omitidos: `package:dio/dio.dart`, `package:sfm_api/models.dart`, `package:test/test.dart`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_api && dart test test/generated_models_test.dart`
Expected: FAIL de compilação (`package:sfm_api/models.dart` não existe).

- [ ] **Step 3: Modelo de cabeçalho, configuração do build_runner e o script**

`apps/tool/openapi-templates/header.mustache` (substitui só o cabeçalho; o resto vem dos modelos embutidos do gerador), conteúdo exato:

```
// Code generated by openapi-generator 7.27.0 from api/openapi.yaml. DO NOT EDIT.
// SPDX-License-Identifier: Apache-2.0
```

`apps/shared/sfm_api/build.yaml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
targets:
  $default:
    builders:
      json_serializable:
        generate_for:
          - lib/src/generated/model/**
        options:
          checked: true
          create_to_json: true
          disallow_unrecognized_keys: false
          explicit_to_json: true
          include_if_null: false
      source_gen:combining_builder:
        options:
          preamble: "// Code generated by build_runner. DO NOT EDIT."
```

Implemente `apps/tool/openapi-generate.sh` conforme a interface (Bash 3.2, `set -euo pipefail`, caminhos a partir da raiz do repositório). O SHA-1 confere com `shasum -a 1` (existe no macOS e nos runners Ubuntu); se não bater, o script apaga o jar e sai com 1 e `openapi-generator jar checksum mismatch`. Download: `https://repo1.maven.org/maven2/org/openapitools/openapi-generator-cli/7.27.0/openapi-generator-cli-7.27.0.jar`.

`lib/models.dart`: cabeçalho, comentário `/// The types generated from api/openapi.yaml. Only sfm_api and the mappers of sfm_core use them.` e o `export`. Em `lib/sfm_api.dart`, acrescente `export 'models.dart';`.

No `Makefile`:

```make
.PHONY: apps-generate apps-check-generated

apps-generate:
	bash apps/tool/openapi-generate.sh
	find apps/shared \( -name '*.g.dart' -o -path '*/lib/src/generated/*.dart' -o -path '*/lib/src/l10n/*.dart' \) \
	  -exec dart format {} + >/dev/null

apps-check-generated: apps-generate
	@test -z "$$(git status --porcelain -- apps api)" || { \
	  git status --short -- apps api; \
	  echo "generated code is out of date: run 'make apps-generate' and commit"; exit 1; }
```

- [ ] **Step 4: Gerar e conferir os nomes**

Run: `make apps-generate`
Expected: `apps/shared/sfm_api/lib/src/generated/` com `api.dart`, `auth/`, `api/auth_api.dart` … `api/raw_api.dart`, `model/api_file.dart` e os `.g.dart`; a linha 12 de "A verificar no início" (`grep -l "class ApiFile \|class ApiNodePage \|class NodesApi " -r ...`) acha os três. Anote a linha 12. Se o gerador escolher outros nomes de arquivo ou de classe, este teste e os mapeadores (Task 8) usam os nomes gerados; a fachada (Tasks 4 a 6) não muda de assinatura.

Se `dart analyze lib/src/generated` acusar erro no código gerado, a correção é na entrada do gerador (opção ou modelo em `apps/tool/openapi-templates/`), nunca no arquivo gerado. Registre a opção ou o modelo acrescentado no corpo do commit.

- [ ] **Step 5: Run test to verify it passes**

Run: `cd apps/shared/sfm_api && dart test test/generated_models_test.dart`
Expected: PASS, 5 testes.

- [ ] **Step 6: Gerado limpo, cabeçalhos e commit**

Run: `git add -A && make apps-check-generated && make check-headers && make apps-analyze`
Expected: código 0 nos três (o `check-license-headers.sh` aceita os arquivos gerados pela linha `Code generated`; a análise exclui `lib/src/generated/**`).

Acrescente ao `apps/README.md` a linha de `make apps-generate`.

```bash
git add -A
git commit -s -m "feat(apps): generate the typed API client from the contract"
```

---

### Task 3: Servidor falso — núcleo, sistema, contas e sessões

**Files:**
- Create: `apps/shared/sfm_api/lib/testing.dart`
- Create: `apps/shared/sfm_api/lib/src/testing/fake_server.dart`, `fake_router.dart`, `fake_accounts.dart`
- Test: `apps/shared/sfm_api/test/fake_server_accounts_test.dart`

**Interfaces:**
- Consumes: os tipos `Api*` (Task 2), usados para montar os corpos JSON (`toJson()`), o que mantém o falso e o cliente no mesmo formato.
- Produces (`package:sfm_api/testing.dart`; as Tasks 5, 6 e 7 acrescentam rotas e métodos; o P09 estende):
  ```dart
  /// What a fake route receives. Header names are lower case.
  class FakeRequest {
    FakeRequest({required this.method, required this.uri, required this.headers, required this.body});
    final String method;
    final Uri uri;
    final Map<String, String> headers;
    final List<int> body;
    String? header(String name);
    Object? json(); // decoded body, null when empty
  }

  class FakeResponse {
    FakeResponse(this.status, {Map<String, String> headers = const {}, Stream<List<int>>? body});
    factory FakeResponse.json(int status, Object? json, {Map<String, String> headers = const {}});
    /// application/problem+json with type, title, status, code, detail (when given) and request_id.
    factory FakeResponse.problem(int status, String code, {String? detail, Map<String, String> headers = const {}});
    factory FakeResponse.text(int status, String text, {String contentType = 'text/plain; charset=utf-8'});
    factory FakeResponse.bytes(int status, List<int> bytes, {required String contentType, Map<String, String> headers = const {}});
    final int status;
    final Map<String, String> headers;
    final Stream<List<int>> body;
  }

  class FakeAccount {
    String get id;
    String get email;
    String get name;
    String get role; // admin | user
    bool get disabled;
    String get spaceId; // the personal space
    String get rootId; // its root folder
  }

  class SfmFakeServer {
    SfmFakeServer({DateTime? startAt}); // the fake clock starts at startAt ?? DateTime.utc(2026, 11, 22, 12)
    static const String defaultPassword = 'correct horse battery staple';

    // What GET /v1/server-info announces.
    List<String> features; // ['files']
    String minClientVersion; // '0.1.0'
    int maxUploadBytes; // 53687091200
    Duration accessTtl; // 15 minutes; refresh grace is 60 s, as in P02

    DateTime get now;
    void advance(Duration by);

    FakeAccount seedAdmin({String email = 'admin@example.com', String name = 'Admin', String password = defaultPassword, String locale = 'en'});
    FakeAccount seedUser({required String email, String name = 'User', String password = defaultPassword, bool admin = false});
    FakeAccount? accountByEmail(String email);
    void expireAccessTokens(); // every access token issued so far is refused with invalid_token
    void revokeSessionsOf(FakeAccount account); // later requests get session_ended

    // Faults.
    void failNext(String method, String path, FakeResponse response); // path without query
    void dropNext(String method, String path); // that request fails as a lost connection
    bool offline; // while true every request fails as a lost connection

    // Inspection.
    List<FakeRequest> get requests;
    int count(String method, String path); // requests seen for that exact path

    // Transports: the same handlers behind both.
    HttpClientAdapter adapter(); // in memory, for dio
    Future<Uri> serve(); // binds 127.0.0.1 on a free port; returns http://127.0.0.1:<port>
    Future<void> close();
  }
  ```
  Comportamento (o do P02A, Tasks 4 e 5): `GET /v1/setup`, `POST /v1/setup` (409 `setup_done`; 422 `invalid_password` abaixo de 8 caracteres e `invalid_email` sem `@`), `POST /v1/auth/login` (401 `invalid_credentials`, 401 `account_disabled`), `POST /v1/auth/refresh` (rotação de geração; a geração anterior até 60 s depois da rotação devolve o token de renovação atual e um token de acesso novo; geração mais velha revoga a sessão e dá 401 `refresh_reused`; sessão revogada ou vencida dá 401 `session_ended`; token ilegível dá 401 `invalid_refresh_token`), `POST /v1/auth/logout`, `GET`/`PATCH /v1/me`, `GET /v1/me/sessions`, `DELETE /v1/me/sessions/{id}`, `GET`/`POST /v1/admin/users`, `PATCH /v1/admin/users/{id}` (409 `email_taken`, 409 `last_admin`, 403 `forbidden` para quem não é admin) e `GET /v1/server-info`. Rota protegida sem token: 401 `unauthenticated` com `WWW-Authenticate: Bearer`; token vencido ou expirado à força: 401 `invalid_token`. Páginas usam `limit` (padrão 50) e um cursor opaco. Os tokens do falso são opacos (`sfa.<sessão>.<n>` e `sfr.<sessão>.<geração>`); o cliente nunca os interpreta.

- [ ] **Step 1: Write the failing test**

`apps/shared/sfm_api/test/fake_server_accounts_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

Dio fakeDio(SfmFakeServer server) =>
    Dio(BaseOptions(baseUrl: 'http://fake.test', validateStatus: (_) => true))..httpClientAdapter = server.adapter();

Map<String, Object?> setupBody({String password = SfmFakeServer.defaultPassword}) => {
      'email': 'admin@example.com', 'name': 'Admin', 'password': password,
      'device_name': 'test', 'platform': 'linux',
    };

Future<Response<Object?>> login(Dio dio, String email) => dio.post('/v1/auth/login', data: {
      'email': email, 'password': SfmFakeServer.defaultPassword, 'device_name': 'test', 'platform': 'linux',
    });

String codeOf(Response<Object?> res) => (res.data! as Map)['code'] as String;

void main() {
  late SfmFakeServer server;
  late Dio dio;
  setUp(() {
    server = SfmFakeServer();
    dio = fakeDio(server);
  });
  tearDown(() => server.close());

  test('setup creates the first admin once', () async {
    expect((await dio.get('/v1/setup')).data, {'needed': true});
    final created = await dio.post('/v1/setup', data: setupBody());
    expect(created.statusCode, 201);
    final session = ApiAuthSession.fromJson(created.data! as Map<String, dynamic>);
    expect(session.user.role, ApiUserRole.admin);
    expect(session.tokenType.toString(), 'Bearer');
    expect(session.expiresIn, 900);
    final again = await dio.post('/v1/setup', data: setupBody());
    expect(again.statusCode, 409);
    expect(again.headers.value('content-type'), 'application/problem+json');
    expect(codeOf(again), 'setup_done');
    expect((await dio.get('/v1/setup')).data, {'needed': false});
  });

  test('a short password is refused with invalid_password', () async {
    final res = await dio.post('/v1/setup', data: setupBody(password: 'short'));
    expect(res.statusCode, 422);
    expect(codeOf(res), 'invalid_password');
  });

  test('refresh rotates, tolerates the previous generation for 60 s and revokes on reuse', () async {
    server.seedAdmin();
    String refreshOf(Response<Object?> r) => (r.data! as Map)['refresh_token'] as String;
    Future<Response<Object?>> refresh(String token) => dio.post('/v1/auth/refresh', data: {'refresh_token': token});
    final r1 = refreshOf(await login(dio, 'admin@example.com'));
    final r2 = refreshOf(await refresh(r1));
    expect(r2, isNot(r1));
    server.advance(const Duration(seconds: 30));
    final grace = await refresh(r1);
    expect(grace.statusCode, 200);
    expect(refreshOf(grace), r2);
    server.advance(const Duration(seconds: 31));
    final reuse = await refresh(r1);
    expect(reuse.statusCode, 401);
    expect(codeOf(reuse), 'refresh_reused');
    expect(codeOf(await refresh(r2)), 'session_ended');
    expect(codeOf(await refresh('garbage')), 'invalid_refresh_token');
  });

  test('an expired access token is refused with invalid_token and a Bearer challenge', () async {
    server.seedAdmin();
    final token = (await login(dio, 'admin@example.com')).data! as Map;
    final auth = Options(headers: {'Authorization': 'Bearer ${token['access_token']}'});
    expect((await dio.get('/v1/me', options: auth)).statusCode, 200);
    server.expireAccessTokens();
    final expired = await dio.get('/v1/me', options: auth);
    expect(expired.statusCode, 401);
    expect(codeOf(expired), 'invalid_token');
    expect(expired.headers.value('www-authenticate'), 'Bearer');
    expect(codeOf(await dio.get('/v1/me')), 'unauthenticated');
  });

  test('injected faults hit only the next matching request', () async {
    server.failNext('GET', '/v1/server-info', FakeResponse.problem(503, 'unavailable'));
    expect((await dio.get('/v1/server-info')).statusCode, 503);
    expect((await dio.get('/v1/server-info')).statusCode, 200);
    server.dropNext('GET', '/v1/server-info');
    await expectLater(
      dio.get('/v1/server-info'),
      throwsA(isA<DioException>().having((e) => e.type, 'type', DioExceptionType.connectionError)),
    );
    expect(server.count('GET', '/v1/server-info'), 3);
  });

  test('the last admin cannot be demoted and e-mails are unique', () async {
    final admin = server.seedAdmin();
    final token = ((await login(dio, 'admin@example.com')).data! as Map)['access_token'];
    final auth = Options(headers: {'Authorization': 'Bearer $token'});
    final bob = {'email': 'bob@example.com', 'name': 'Bob', 'password': '12345678', 'role': 'user'};
    expect((await dio.post('/v1/admin/users', data: bob, options: auth)).statusCode, 201);
    final dup = await dio.post('/v1/admin/users', data: {...bob, 'email': 'BOB@example.com'}, options: auth);
    expect(codeOf(dup), 'email_taken');
    final demote = await dio.patch('/v1/admin/users/${admin.id}', data: {'role': 'user'}, options: auth);
    expect(demote.statusCode, 409);
    expect(codeOf(demote), 'last_admin');
  });

  test('serve answers the same API over a real socket', () async {
    final base = await server.serve();
    expect(base.host, '127.0.0.1');
    final res = await Dio().getUri<Map<String, dynamic>>(base.resolve('/v1/server-info'));
    expect(res.data!['features'], ['files']);
    expect(res.data!['limits'], {'max_upload_bytes': 53687091200});
  });
}
```

Imports omitidos: `package:dio/dio.dart`, `package:sfm_api/models.dart`, `package:sfm_api/testing.dart`, `package:test/test.dart`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_api && dart test test/fake_server_accounts_test.dart`
Expected: FAIL de compilação (`package:sfm_api/testing.dart` não existe).

- [ ] **Step 3: Implement the fake server core and the account routes**

Conforme a interface. O que ela não fixa:

- `fake_router.dart`: tabela de rotas `(método, padrão)`; um padrão como `/v1/nodes/{id}/children` vira uma expressão regular com grupos nomeados. Método conhecido em caminho conhecido com outro verbo dá 405 `method_not_allowed`; caminho desconhecido, 404 `not_found`; os dois em `problem+json`.
- O adaptador em memória converte `RequestOptions` em `FakeRequest` (lendo o `requestStream` inteiro), chama a mesma função de despacho que o servidor de socket, e devolve `ResponseBody(stream, status, headers: ...)`. Ele não usa `Timer` nem `Future.delayed`: tudo se resolve em microtarefas, o que permite usá-lo dentro de `testWidgets` sem `runAsync`. Uma falha de conexão (`dropNext`, `offline`) vira `DioException(type: DioExceptionType.connectionError)`.
- `serve()` usa `HttpServer.bind(InternetAddress.loopbackIPv4, 0)`; uma falha de conexão ali fecha o socket sem resposta (`request.response.detachSocket()` e `destroy()`).
- Cada requisição entra em `requests` antes de ser despachada, inclusive as que falham por falha injetada.
- O relógio do falso só anda com `advance`; tokens de acesso vencem em `now + accessTtl`; `expires_in` é `accessTtl.inSeconds`.
- Criar um usuário cria o espaço pessoal (`kind: personal`, `role: owner`, `metadata_language` = idioma do usuário) e a pasta raiz dele, como o gancho `OnUserCreated` do P02A.
- `lib/testing.dart` exporta `SfmFakeServer`, `FakeAccount`, `FakeRequest` e `FakeResponse`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd apps/shared/sfm_api && dart test test/fake_server_accounts_test.dart`
Expected: PASS, 7 testes.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "test(apps): add the in-memory fake SFM server with accounts and sessions"
```

---

### Task 4: Fachada `SfmApi` — erros, tokens e renovação

**Files:**
- Create: `apps/shared/sfm_api/lib/src/api.dart`, `errors.dart`, `tokens.dart`, `token_refresh.dart`
- Create: `apps/shared/sfm_api/lib/src/endpoints/auth_endpoints.dart`, `admin_endpoints.dart`
- Modify: `apps/shared/sfm_api/lib/sfm_api.dart`
- Test: `apps/shared/sfm_api/test/api_auth_test.dart`, `apps/shared/sfm_api/test/errors_test.dart`

**Interfaces:**
- Consumes: as classes `AuthApi`, `AdminApi`, `SystemApi` e os modelos `Api*` (Task 2); `SfmFakeServer` (Task 3).
- Produces (`package:sfm_api/sfm_api.dart`):
  ```dart
  class AuthTokens {
    const AuthTokens({required this.accessToken, required this.refreshToken, required this.accessExpiresAt});
    final String accessToken;
    final String refreshToken;
    final DateTime accessExpiresAt;
    Map<String, Object?> toJson(); // {access_token, refresh_token, access_expires_at}
    factory AuthTokens.fromJson(Map<String, Object?> json);
  }

  /// Where the tokens of one server live. sfm_core keeps them in the system's secure storage.
  abstract interface class TokenStore {
    Future<AuthTokens?> read();
    Future<void> write(AuthTokens tokens);
    Future<void> clear();
  }

  class MemoryTokenStore implements TokenStore {
    MemoryTokenStore([AuthTokens? initial]);
  }

  enum SfmErrorKind { network, timeout, cancelled, unauthenticated, forbidden, notFound, conflict, invalid, tooLarge, rateLimited, unavailable, server, protocol }

  class SfmApiException implements Exception {
    const SfmApiException(this.kind, {this.status, this.code, this.detail, this.requestId, this.retryAfter});
    final SfmErrorKind kind;
    final int? status;
    final String? code; // the problem's code, e.g. name_conflict
    final String? detail;
    final String? requestId;
    final Duration? retryAfter; // from Retry-After on 429 and 503
    /// Network trouble or a failure on the server's side: worth retrying, never a reason to sign out.
    bool get isTransient; // network, timeout, rateLimited, unavailable, server
    factory SfmApiException.from(Object error);
  }

  enum SessionEndReason { refreshReused, sessionEnded, invalidRefreshToken, accountDisabled, signedOut }

  class SfmApi {
    SfmApi({required Uri baseUrl, required TokenStore tokens, HttpClientAdapter? adapter, DateTime Function()? now,
        Duration refreshSkew = const Duration(seconds: 30), Duration connectTimeout = const Duration(seconds: 15)});
    final Uri baseUrl;
    late final AuthEndpoints auth;
    late final AdminEndpoints admin;
    Stream<SessionEndReason> get sessionEnded; // broadcast
    Uri resolve(String reference); // baseUrl.resolve: content_url and Location are relative
    Future<ApiServerInfo> serverInfo();
    /// GET /v1/server-info with no tokens; SfmApiException(protocol, code: 'not_sfm') when the answer is not an SFM server-info.
    static Future<ApiServerInfo> probe(Uri baseUrl, {HttpClientAdapter? adapter, Duration timeout = const Duration(seconds: 10)});
    void close();
  }

  class AuthEndpoints {
    Future<bool> setupNeeded();
    Future<ApiAuthSession> createFirstAdmin({required String email, required String name, required String password,
        String? locale, required String deviceName, required ApiPlatform platform}); // stores the tokens
    Future<ApiAuthSession> login({required String email, required String password, required String deviceName,
        required ApiPlatform platform}); // stores the tokens
    Future<void> logout(); // best effort on the server; always clears the tokens and emits signedOut
    Future<bool> hasTokens();
    Future<ApiUser> me();
    Future<ApiUser> updateMe({String? name, String? locale, String? currentPassword, String? newPassword});
    Future<List<ApiSession>> sessions(); // the one page GET /v1/me/sessions returns (the route takes no cursor)
    Future<void> revokeSession(String sessionId);
  }

  class AdminEndpoints {
    Future<ApiUserPage> users({String? cursor, int limit = 50});
    Future<ApiUser> createUser({required String email, required String name, required String password,
        required ApiUserRole role, String? locale});
    Future<ApiUser> updateUser(String id, {String? name, ApiUserRole? role, String? locale, bool? disabled, String? password});
  }
  ```
  Regras da renovação (`token_refresh.dart`, interno): um `QueuedInterceptor` no `Dio` autenticado e um `TokenRefresher` com renovação em voo único.
  - Pedido marcado com `extra: {'sfm.auth': false}` (as rotas públicas: setup, login, refresh, server-info) segue sem token. Os outros leem o `TokenStore` a cada pedido; se o token vence em até `refreshSkew`, renovam antes; depois põem `Authorization: Bearer` e guardam em `extra['sfm.token']` o token usado.
  - 401 num pedido autenticado e ainda não repetido: relê o `TokenStore`; se o token guardado é outro (outro processo já renovou), repete com ele; senão renova e repete uma vez, com `extra['sfm.retried'] = true`. Um 401 na repetição volta como `SfmApiException(unauthenticated)`, sem nova renovação.
  - A renovação usa um `Dio` sem o interceptor. 200: grava `AuthTokens` com `accessExpiresAt = now + expires_in`. 401 com `refresh_reused`, `session_ended`, `invalid_refresh_token` ou `account_disabled`: apaga os tokens, emite o motivo em `sessionEnded` e falha com `SfmApiException(unauthenticated, code: <código>)`. Qualquer outra falha (rede, 429, 5xx): não apaga nada e falha com o erro transitório.
  - Mapa de `SfmApiException.from`: 400 e 422 `invalid`; 401 `unauthenticated`; 403 `forbidden`; 404 `notFound`; 409 `conflict`; 413 `tooLarge` (código `upload_too_large` quando o corpo não é um problema); 429 `rateLimited`; 502, 503 e 504 `unavailable`; outro 5xx `server`; outro status `protocol`. `DioExceptionType.connectionError` e erro de socket: `network`; os três tempos esgotados: `timeout`; `cancel`: `cancelled`; `badCertificate`: `network` com código `bad_certificate`. `code`, `detail` e `requestId` vêm do corpo `problem+json` quando há.

- [ ] **Step 1: Write the failing tests**

`apps/shared/sfm_api/test/api_auth_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

SfmApi apiFor(SfmFakeServer server, TokenStore store) => SfmApi(
      baseUrl: Uri.parse('http://fake.test'), tokens: store, adapter: server.adapter(), now: () => server.now);

Future<void> signIn(SfmApi api) => api.auth.login(
      email: 'admin@example.com', password: SfmFakeServer.defaultPassword, deviceName: 'test', platform: ApiPlatform.linux);

Matcher apiError(SfmErrorKind kind, [String? code]) => isA<SfmApiException>()
    .having((e) => e.kind, 'kind', kind)
    .having((e) => e.code, 'code', code ?? anything);

void main() {
  late SfmFakeServer server;
  late MemoryTokenStore store;
  late SfmApi api;
  setUp(() {
    server = SfmFakeServer()..seedAdmin();
    store = MemoryTokenStore();
    api = apiFor(server, store);
  });
  tearDown(() async {
    api.close();
    await server.close();
  });

  test('login stores the tokens and authenticated calls carry them', () async {
    await signIn(api);
    final tokens = (await store.read())!;
    expect(tokens.accessExpiresAt, server.now.add(const Duration(minutes: 15)));
    expect((await api.auth.me()).email, 'admin@example.com');
    expect(server.requests.lastWhere((r) => r.uri.path == '/v1/me').header('authorization'), 'Bearer ${tokens.accessToken}');
    expect(server.requests.firstWhere((r) => r.uri.path == '/v1/auth/login').header('authorization'), isNull);
  });

  test('concurrent requests after expiry share one refresh', () async {
    await signIn(api);
    server.expireAccessTokens();
    final users = await Future.wait([api.auth.me(), api.auth.me(), api.auth.me()]);
    expect(users.map((u) => u.email).toSet(), {'admin@example.com'});
    expect(server.count('POST', '/v1/auth/refresh'), 1);
  });

  test('a token about to expire is renewed before the request', () async {
    await signIn(api);
    server.advance(const Duration(minutes: 14, seconds: 40));
    await api.auth.me();
    expect(server.count('POST', '/v1/auth/refresh'), 1);
    expect(server.count('GET', '/v1/me'), 1);
  });

  test('a 503 during refresh keeps the session', () async {
    await signIn(api);
    final ended = <SessionEndReason>[];
    api.sessionEnded.listen(ended.add);
    server.expireAccessTokens();
    server.failNext('POST', '/v1/auth/refresh', FakeResponse.problem(503, 'unavailable'));
    await expectLater(api.auth.me(), throwsA(apiError(SfmErrorKind.unavailable)));
    expect(await store.read(), isNotNull);
    expect((await api.auth.me()).email, 'admin@example.com');
    expect(ended, isEmpty);
  });

  test('a lost connection during refresh keeps the session', () async {
    await signIn(api);
    server.expireAccessTokens();
    server.dropNext('POST', '/v1/auth/refresh');
    await expectLater(api.auth.me(), throwsA(apiError(SfmErrorKind.network)));
    expect(await store.read(), isNotNull);
  });

  test('a reused refresh token ends the session and clears the tokens', () async {
    await signIn(api);
    final other = apiFor(server, MemoryTokenStore(await store.read())); // a copy of the same session
    server.expireAccessTokens();
    await other.auth.me(); // generation 2
    server.advance(const Duration(seconds: 61));
    server.expireAccessTokens();
    await other.auth.me(); // generation 3: ours is two behind
    final ended = <SessionEndReason>[];
    api.sessionEnded.listen(ended.add);
    await expectLater(api.auth.me(), throwsA(apiError(SfmErrorKind.unauthenticated, 'refresh_reused')));
    expect(await store.read(), isNull);
    await pumpEventQueue();
    expect(ended, [SessionEndReason.refreshReused]);
    other.close();
  });

  test('two processes renewing at the same time both keep the session', () async {
    await signIn(api);
    final second = apiFor(server, store); // another process sharing this device's store
    final ended = <SessionEndReason>[];
    api.sessionEnded.listen(ended.add);
    second.sessionEnded.listen(ended.add);
    server.expireAccessTokens();
    await Future.wait([api.auth.me(), second.auth.me()]);
    server.advance(const Duration(minutes: 1, seconds: 1));
    server.expireAccessTokens();
    expect((await api.auth.me()).email, 'admin@example.com');
    expect(ended, isEmpty);
    second.close();
  });

  test('logout clears the tokens even when the server is unreachable', () async {
    await signIn(api);
    final ended = <SessionEndReason>[];
    api.sessionEnded.listen(ended.add);
    server.offline = true;
    await api.auth.logout();
    expect(await store.read(), isNull);
    await pumpEventQueue();
    expect(ended, [SessionEndReason.signedOut]);
  });

  test('admin endpoints create users and report last_admin', () async {
    await signIn(api);
    final bob = await api.admin.createUser(email: 'bob@example.com', name: 'Bob', password: '12345678', role: ApiUserRole.user);
    expect(bob.role, ApiUserRole.user);
    final me = await api.auth.me();
    await expectLater(api.admin.updateUser(me.id, role: ApiUserRole.user), throwsA(apiError(SfmErrorKind.conflict, 'last_admin')));
    expect((await api.admin.users()).items.map((u) => u.email), ['admin@example.com', 'bob@example.com']);
  });

  test('probe reads server-info without tokens and rejects other servers', () async {
    final info = await SfmApi.probe(Uri.parse('http://fake.test'), adapter: server.adapter());
    expect(info.features, ['files']);
    expect(server.requests.single.header('authorization'), isNull);
    await expectLater(
      SfmApi.probe(Uri.parse('http://router.lan'), adapter: _HtmlAdapter()),
      throwsA(apiError(SfmErrorKind.protocol, 'not_sfm')),
    );
  });
}

/// Answers every request with a web page, like a router's admin interface would.
class _HtmlAdapter implements HttpClientAdapter {
  @override
  Future<ResponseBody> fetch(RequestOptions options, Stream<Uint8List>? requestStream, Future<void>? cancelFuture) async =>
      ResponseBody.fromString('<html>router</html>', 200, headers: {'content-type': ['text/html']});
  @override
  void close({bool force = false}) {}
}
```

`apps/shared/sfm_api/test/errors_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

DioException withResponse(int status, {Object? data, Map<String, List<String>> headers = const {}}) {
  final options = RequestOptions(path: '/v1/x');
  return DioException(
    requestOptions: options,
    type: DioExceptionType.badResponse,
    response: Response(requestOptions: options, statusCode: status, data: data, headers: Headers.fromMap(headers)),
  );
}

void main() {
  test('statuses map to kinds and problem bodies to codes', () {
    final problem = {'type': 'about:blank', 'title': 'Conflict', 'status': 409, 'code': 'name_conflict', 'detail': 'taken', 'request_id': 'r1'};
    final conflict = SfmApiException.from(withResponse(409, data: problem));
    expect((conflict.kind, conflict.code, conflict.detail, conflict.requestId), (SfmErrorKind.conflict, 'name_conflict', 'taken', 'r1'));
    expect(SfmApiException.from(withResponse(422)).kind, SfmErrorKind.invalid);
    expect(SfmApiException.from(withResponse(404)).kind, SfmErrorKind.notFound);
    expect(SfmApiException.from(withResponse(413, data: 'ERR_MAX_SIZE_EXCEEDED')).code, 'upload_too_large');
    expect(SfmApiException.from(withResponse(500)).kind, SfmErrorKind.server);
    expect(SfmApiException.from(withResponse(503)).isTransient, isTrue);
    expect(SfmApiException.from(withResponse(401)).isTransient, isFalse);
  });

  test('Retry-After becomes retryAfter on 429', () {
    final e = SfmApiException.from(withResponse(429, headers: {'retry-after': ['6']}));
    expect((e.kind, e.retryAfter), (SfmErrorKind.rateLimited, const Duration(seconds: 6)));
  });

  test('transport failures are network, timeout or cancelled', () {
    DioException of(DioExceptionType type) => DioException(requestOptions: RequestOptions(path: '/'), type: type);
    expect(SfmApiException.from(of(DioExceptionType.connectionError)).kind, SfmErrorKind.network);
    expect(SfmApiException.from(of(DioExceptionType.receiveTimeout)).kind, SfmErrorKind.timeout);
    expect(SfmApiException.from(of(DioExceptionType.cancel)).kind, SfmErrorKind.cancelled);
    final cert = SfmApiException.from(of(DioExceptionType.badCertificate));
    expect((cert.kind, cert.code), (SfmErrorKind.network, 'bad_certificate'));
  });
}
```

Imports omitidos: `dart:typed_data`, `package:dio/dio.dart`, `package:sfm_api/sfm_api.dart`, `package:sfm_api/testing.dart`, `package:test/test.dart`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd apps/shared/sfm_api && dart test test/api_auth_test.dart test/errors_test.dart`
Expected: FAIL de compilação (`SfmApi`, `MemoryTokenStore`, `SfmApiException` não existem).

- [ ] **Step 3: Implement `tokens.dart`, `errors.dart`, `token_refresh.dart`, `api.dart` and the two endpoint groups**

Conforme as interfaces. O que elas não fixam:

- `SfmApi` mantém dois `Dio`: o autenticado (com o interceptor) e um sem token (usado pela renovação, por `probe` e, nas Tasks 5 e 6, pelas URLs assinadas e pelo tus). Os dois recebem o mesmo `adapter` quando ele é dado. `BaseOptions`: `baseUrl` = `baseUrl.toString()`, `connectTimeout`, `receiveTimeout: null` (downloads e SSE são longos), `responseType: ResponseType.json`, `validateStatus` padrão.
- Os grupos chamam as classes geradas (`AuthApi(dio).login(...)` etc.) e passam `extra: {'sfm.auth': false}` nas rotas públicas. Toda `DioException` sai como `SfmApiException.from(e)`.
- `sessionEnded` é um `StreamController.broadcast()`; `close()` o fecha e fecha os dois `Dio`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd apps/shared/sfm_api && dart test`
Expected: PASS em todos os arquivos (`api_auth_test.dart` com 10 testes, `errors_test.dart` com 3, e os anteriores).

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add the SfmApi facade with single-flight token refresh"
```

---

### Task 5: Nós, arquivos, tags, lixeira e conteúdo — fachada e servidor falso

**Files:**
- Create: `apps/shared/sfm_api/lib/src/endpoints/nodes_endpoints.dart`, `files_endpoints.dart`, `tags_endpoints.dart`
- Create: `apps/shared/sfm_api/lib/src/testing/fake_files.dart`
- Create: `apps/shared/sfm_api/test/support.dart` (os auxiliares `apiFor`, `signIn` e `apiError` saem de `api_auth_test.dart` para cá)
- Modify: `apps/shared/sfm_api/lib/src/api.dart`, `lib/src/testing/fake_server.dart`, `test/api_auth_test.dart`
- Test: `apps/shared/sfm_api/test/api_files_test.dart`

**Interfaces:**
- Consumes: `SfmApi`, `SfmApiException`, os dois `Dio` (Task 4); `NodesApi`, `FilesApi`, `TagsApi` e os modelos (Task 2); o núcleo do falso (Task 3).
- Produces:
  ```dart
  // SfmApi gains: late final NodesEndpoints nodes; late final FilesEndpoints files; late final TagsEndpoints tags;

  class NodesEndpoints {
    Future<List<ApiSpace>> spaces();
    Future<ApiNode> node(String id); // with ancestors
    Future<ApiNodePage> children(String folderId, {ApiNodeSort sort = ApiNodeSort.name, String? cursor, int limit = 100});
    Future<ApiNode> createFolder(String parentId, String name);
    Future<ApiNode> rename(String id, String name);
    Future<ApiNode> move(String id, String parentId);
    Future<ApiNode> copy(String id, String parentId, {String? name}); // on_conflict rename
    Future<void> trash(String id);
    Future<ApiNode> restore(String id);
    Future<ApiNodePage> trashed({String? cursor, int limit = 50});
    Future<void> purge(String id);
  }

  class FilesEndpoints {
    Future<ApiFilePage> list({String? spaceId, ApiMediaKind? mediaKind, String? tag, bool? favorite,
        ApiFileSort sort = ApiFileSort.recent, String? cursor, int limit = 50});
    Future<ApiFile> file(String id);
    Future<List<ApiFileVersion>> versions(String id); // newest first; the one page the route returns (it takes no cursor)
    Future<ApiFile> restoreVersion(String fileId, String versionId);
    Future<void> setFavorite(String fileId, bool favorite);
    /// The absolute signed URL of the file's content; download asks for Content-Disposition attachment.
    Uri contentUri(ApiFile file, {bool download = false});
    /// Thumbnail bytes with the bearer token, or null when the server has none (404 no_thumbnail).
    Future<Uint8List?> thumbnail(String nodeId, {int size = 256});
    /// Bytes [start, start + length) of a signed content URL; fewer at the end of the file.
    Future<Uint8List> readRange(Uri contentUrl, {int start = 0, required int length});
    /// Writes a signed content URL to destinationPath. A partial file there is continued with
    /// Range and If-Range ("<etag>"); a 200 instead of 206 means the file changed and it starts over.
    Future<void> downloadTo(Uri contentUrl, String destinationPath,
        {String? etag, void Function(int received, int total)? onProgress, CancelToken? cancel});
  }

  class TagsEndpoints {
    Future<List<ApiTagCount>> list({String? spaceId, String? prefix}); // every page
    Future<ApiTagCount> create(String name, {String? spaceId});
    Future<ApiFile> setFileTags(String fileId, List<ApiTagInput> tags);
  }
  ```
  ```dart
  // SfmFakeServer gains (package:sfm_api/testing.dart):
  FakeNode seedFolder(FakeAccount owner, String parentId, String name);
  /// A file, or a new version of the live sibling with the same name. mediaKind defaults from mime
  /// (image/*, audio/*, video/*; application/pdf and text/* are document; the rest other), as P02B's probe would set it.
  FakeNode seedFile(FakeAccount owner, String parentId, String name, List<int> bytes,
      {String mime = 'text/plain', String? mediaKind, DateTime? clientMTime, Map<String, Object?>? pipeline});
  FakeNode? nodeAt(FakeAccount owner, String path); // '/Docs/a.txt'; null when absent or trashed
  List<int>? contentOf(String fileId); // bytes of the current version
  int versionCountOf(String fileId);

  /// The 1×1 PNG (70 bytes, one pixel of the brand blue) the fake serves as every thumbnail.
  /// Built and checked with Python's zlib and `file`; sfm_ui's tests keep a copy (Task 14).
  const List<int> onePixelPng = [
    0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01,
    0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4, 0x89, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x44, 0x41,
    0x54, 0x78, 0xDA, 0x63, 0x30, 0x0D, 0xB8, 0xF3, 0x1F, 0x00, 0x04, 0x80, 0x02, 0x61, 0x80, 0xD0, 0x4B, 0x4B, 0x00, 0x00,
    0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE, 0x42, 0x60, 0x82,
  ];

  class FakeNode {
    String get id;
    String get kind; // folder | file
    String get name;
    String? get parentId;
    DateTime? get clientMTime; // of the current version
    bool get trashed;
  }
  ```
  O falso segue o P02A (Tasks 8 a 14) e o P02B (Task 11): nomes únicos entre irmãos vivos sem diferenciar maiúsculas (409 `name_conflict`); filhos com pastas primeiro e ordem `name` (A a Z), `recent` (mudança mais nova primeiro) ou `size` (maior primeiro), e cada arquivo dos filhos com `file`, montado pela mesma função que monta o JSON de `GET /v1/files/{id}` (as outras rotas de nó vêm sem `file`); restaurar com o nome tomado devolve `nome (2)`, e com a pasta de origem na lixeira, na raiz; `GET /v1/files/{id}` de uma pasta ou de algo invisível dá 404 `file_not_found`; `content_url` relativo com um token `t` que vale para aquele arquivo, versão e usuário por 6 h do relógio do falso; conteúdo com `ETag: "<sha256>"`, `Range` (`bytes=a-b`, `a-`, `-n`; 206, 416 com `Content-Range: bytes */<tamanho>`), `If-Range`, `If-None-Match` (304) e `download=true`; miniatura com portador ou `t`, `size` 256 ou 1024 (outro valor: 422 `invalid_size`), um PNG de 1×1 para imagens e vídeos e 404 `no_thumbnail` para o resto. O cliente não depende do `Content-Type` da miniatura.

- [ ] **Step 1: Write the failing test**

Mova `apiFor`, `signIn` e `apiError` de `api_auth_test.dart` para `test/support.dart` e importe-o nos dois arquivos. `apps/shared/sfm_api/test/api_files_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  late SfmFakeServer server;
  late FakeAccount admin;
  late SfmApi api;
  setUp(() async {
    server = SfmFakeServer();
    admin = server.seedAdmin();
    api = apiFor(server, MemoryTokenStore());
    await signIn(api);
  });
  tearDown(() async {
    api.close();
    await server.close();
  });

  test('children list folders first, sort and page', () async {
    final docs = server.seedFolder(admin, admin.rootId, 'Docs');
    server.seedFolder(admin, docs.id, 'b');
    server.seedFile(admin, docs.id, 'a.txt', utf8.encode('abc'));
    server.seedFile(admin, docs.id, 'c.txt', utf8.encode('0123456789'));
    final first = await api.nodes.children(docs.id, limit: 2);
    expect(first.items.map((n) => n.name), ['b', 'a.txt']);
    expect(first.items.map((n) => n.file?.name), [null, 'a.txt']);
    expect((await api.nodes.node(first.items.last.id)).file, isNull);
    expect(first.nextCursor, isNotNull);
    final second = await api.nodes.children(docs.id, limit: 2, cursor: first.nextCursor);
    expect(second.items.map((n) => n.name), ['c.txt']);
    expect(second.nextCursor, isNull);
    expect((await api.nodes.children(docs.id, sort: ApiNodeSort.size)).items.map((n) => n.name), ['b', 'c.txt', 'a.txt']);
    expect((await api.nodes.node(docs.id)).ancestors!.map((a) => a.id), [admin.rootId]);
  });

  test('renaming onto a sibling name, in any case, is a name_conflict', () async {
    server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final c = server.seedFile(admin, admin.rootId, 'c.txt', [2]);
    await expectLater(api.nodes.rename(c.id, 'A.TXT'), throwsA(apiError(SfmErrorKind.conflict, 'name_conflict')));
    expect((await api.nodes.rename(c.id, 'C.txt')).name, 'C.txt');
  });

  test('move, copy, trash, restore and purge', () async {
    final docs = server.seedFolder(admin, admin.rootId, 'Docs');
    final a = server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('abc'));
    expect((await api.nodes.move(a.id, docs.id)).parentId, docs.id);
    final copy = await api.nodes.copy(a.id, docs.id);
    expect(copy.name, 'a (2).txt');
    await api.nodes.trash(a.id);
    expect((await api.nodes.children(docs.id)).items.map((n) => n.name), ['a (2).txt']);
    expect((await api.nodes.trashed()).items.map((n) => n.id), [a.id]);
    expect((await api.nodes.restore(a.id)).trashedAt, isNull);
    await api.nodes.trash(a.id);
    await api.nodes.purge(a.id);
    expect((await api.nodes.trashed()).items, isEmpty);
    await expectLater(api.nodes.node(a.id), throwsA(apiError(SfmErrorKind.notFound, 'node_not_found')));
  });

  test('the signed content URL is absolute and works without a token', () async {
    final a = server.seedFile(admin, admin.rootId, 'relatório.pdf', utf8.encode('%PDF-1.7 abc'), mime: 'application/pdf');
    final file = await api.files.file(a.id);
    expect(file.path, '/relatório.pdf');
    expect(file.mediaKind, ApiMediaKind.document);
    final url = api.files.contentUri(file);
    expect(url.toString(), startsWith('http://fake.test/v1/files/${a.id}/content?t='));
    expect(api.files.contentUri(file, download: true).queryParameters['download'], 'true');
    final anonymous = Dio()..httpClientAdapter = server.adapter();
    final res = await anonymous.getUri<List<int>>(url, options: Options(responseType: ResponseType.bytes));
    expect(utf8.decode(res.data!), '%PDF-1.7 abc');
  });

  test('readRange returns the requested bytes', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('0123456789'));
    final url = api.files.contentUri(await api.files.file(a.id));
    expect(utf8.decode(await api.files.readRange(url, start: 2, length: 3)), '234');
    expect(utf8.decode(await api.files.readRange(url, start: 8, length: 10)), '89');
  });

  test('downloadTo continues a partial file and restarts a changed one', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('0123456789'));
    final file = await api.files.file(a.id);
    final dir = await Directory.systemTemp.createTemp('sfm');
    addTearDown(() => dir.delete(recursive: true));
    final dest = File('${dir.path}/a.txt')..writeAsStringSync('0123');
    await api.files.downloadTo(api.files.contentUri(file), dest.path, etag: file.sha256);
    expect(dest.readAsStringSync(), '0123456789');
    final get = server.requests.lastWhere((r) => r.uri.path.endsWith('/content'));
    expect((get.header('range'), get.header('if-range'), get.header('authorization')), ('bytes=4-', '"${file.sha256}"', null));
    dest.writeAsStringSync('zz');
    await api.files.downloadTo(api.files.contentUri(file), dest.path, etag: 'stale');
    expect(dest.readAsStringSync(), '0123456789');
  });

  test('thumbnails are null when the server has none', () async {
    final txt = server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final png = server.seedFile(admin, admin.rootId, 'p.png', [1, 2, 3], mime: 'image/png');
    expect(await api.files.thumbnail(txt.id), isNull);
    expect(await api.files.thumbnail(png.id, size: 1024), isNotEmpty);
  });

  test('tags keep their source and favorites filter the listing', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final tagged = await api.tags.setFileTags(a.id, [
      ApiTagInput(name: 'aluguel', source: ApiTagSource.user),
      ApiTagInput(name: 'reajuste', source: ApiTagSource.ai),
    ]);
    expect(tagged.tags.map((t) => (t.name, t.source)), [('aluguel', ApiTagSource.user), ('reajuste', ApiTagSource.ai)]);
    expect((await api.tags.list()).map((t) => (t.name, t.files)), [('aluguel', 1), ('reajuste', 1)]);
    await api.files.setFavorite(a.id, true);
    expect((await api.files.list(favorite: true)).items.map((f) => f.id), [a.id]);
    await api.files.setFavorite(a.id, false);
    expect((await api.files.list(favorite: true)).items, isEmpty);
  });

  test('versions list newest first and restoring adds a version', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('one'));
    server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('two'));
    final versions = await api.files.versions(a.id);
    expect(versions.map((v) => (v.versionNo, v.current)), [(2, true), (1, false)]);
    expect((await api.files.restoreVersion(a.id, versions.last.id)).versionNo, 3);
    expect(utf8.decode(server.contentOf(a.id)!), 'one');
  });
}
```

Imports omitidos: `dart:convert`, `dart:io`, `package:dio/dio.dart`, `package:sfm_api/sfm_api.dart`, `package:sfm_api/testing.dart`, `package:test/test.dart`, `support.dart`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_api && dart test test/api_files_test.dart`
Expected: FAIL de compilação (`seedFolder` e `api.nodes` não existem).

- [ ] **Step 3: Implement the endpoint groups and the fake routes**

Conforme as interfaces. O que elas não fixam:

- `contentUri` resolve `content_url` contra `baseUrl` e, com `download`, acrescenta `download=true` aos parâmetros existentes (o `t` fica).
- `readRange` e `downloadTo` usam o `Dio` sem token: a URL assinada é a credencial. `readRange` pede `Range: bytes=<start>-<start+length-1>` e aceita 200 (servidor que ignora `Range`: corta em `length`) ou 206.
- `downloadTo` faz um `GET` com `ResponseType.stream`: com 206 abre o arquivo em modo de acréscimo; com 200, trunca e escreve do começo; com 416 e arquivo do tamanho esperado, termina sem escrever. Nunca usa `Dio.download` com acréscimo cego (um 200 depois de um `Range` corromperia o arquivo).
- `thumbnail` usa o `Dio` autenticado com `ResponseType.bytes`; 404 com código `no_thumbnail` devolve `null`; outro erro sobe como `SfmApiException`.
- `tags.list` segue `next_cursor` até o fim. `versions` e `sessions` leem a página única que `GET /v1/files/{id}/versions` e `GET /v1/me/sessions` devolvem: as duas rotas do P02A não aceitam `cursor` (as versões guardadas são no máximo `SFM_VERSION_KEEP`).

- [ ] **Step 4: Run test to verify it passes**

Run: `cd apps/shared/sfm_api && dart test`
Expected: PASS em todos os arquivos (`api_files_test.dart` com 9 testes).

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add node, file, tag and content calls to the API facade"
```

---

### Task 6: Envio retomável (tus)

**Files:**
- Create: `apps/shared/sfm_api/lib/src/tus_uploader.dart`, `apps/shared/sfm_api/lib/src/testing/fake_tus.dart`
- Modify: `apps/shared/sfm_api/lib/src/api.dart`, `lib/src/testing/fake_server.dart`, `lib/sfm_api.dart`
- Test: `apps/shared/sfm_api/test/tus_uploader_test.dart`

**Interfaces:**
- Consumes: os dois `Dio` de `SfmApi` (Task 4); o falso com arquivos (Task 5).
- Produces:
  ```dart
  // SfmApi gains: late final TusUploader uploads;

  class TusUpload {
    const TusUpload({required this.url, required this.length, required this.offset, this.fileId, this.versionId});
    final Uri url; // absolute; holds the upload's secret
    final int length;
    final int offset; // bytes the server has
    final String? fileId; // Sfm-File-Id once the upload became a file
    final String? versionId; // Sfm-Version-Id
    bool get finished => fileId != null;
  }

  class TusUploader {
    static const int defaultChunkSize = 16 * 1024 * 1024;
    /// POST /v1/uploads with the bearer token. A zero-length upload comes back finished.
    Future<TusUpload> create({required String name, required int length, String? parentId, String? spaceId,
        DateTime? clientMTime, String onConflict = 'version', String? contentType});
    /// HEAD on the upload URL, without Authorization. SfmApiException(notFound, code: 'upload_not_found') once it expired.
    Future<TusUpload> status(Uri url);
    /// PATCHes the file from upload.offset to the end, chunkSize bytes per request, without Authorization.
    /// A 409 offset mismatch is resolved with status() and continues; a lost connection throws.
    Future<TusUpload> send(TusUpload upload, String localPath,
        {int chunkSize = defaultChunkSize, void Function(int sent, int total)? onProgress, CancelToken? cancel});
    /// DELETE on the upload URL (an unfinished upload frees its space on the server).
    Future<void> abandon(Uri url);
  }
  ```
  ```dart
  // SfmFakeServer gains:
  /// The next PATCH stores this many bytes of its body and then the connection drops,
  /// the way tusd keeps what it received before a network failure.
  void failPatchAfter(int bytes);
  ```
  Protocolo (P02A, Task 15): todo pedido leva `Tus-Resumable: 1.0.0`; a criação leva `Upload-Length` e `Upload-Metadata` com as chaves `name`, `parent_id`, `space_id`, `client_mtime` (`toUtc().toIso8601String()`), `on_conflict` e `content_type`, cada valor em base64 do UTF-8, só as presentes; o `Location` relativo vira absoluto por `SfmApi.resolve`; o `PATCH` leva `Upload-Offset` e `Content-Type: application/offset+octet-stream`; o `PATCH` final, o `HEAD` de um envio concluído e o `POST` de tamanho zero trazem `Sfm-File-Id` e `Sfm-Version-Id`. Erros do próprio tus vêm em texto: 413 vira `SfmApiException(tooLarge, code: 'upload_too_large')`; 409 com `ERR_MISMATCHED_OFFSET` dispara a releitura do deslocamento; um problema `problem+json` (por exemplo `name_conflict` com `on_conflict=fail` no `PATCH` final) sobe com o seu código.

- [ ] **Step 1: Write the failing test**

`apps/shared/sfm_api/test/tus_uploader_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  late SfmFakeServer server;
  late FakeAccount admin;
  late SfmApi api;
  late Directory dir;
  setUp(() async {
    server = SfmFakeServer();
    admin = server.seedAdmin();
    api = apiFor(server, MemoryTokenStore());
    await signIn(api);
    dir = await Directory.systemTemp.createTemp('sfm-tus');
  });
  tearDown(() async {
    api.close();
    await server.close();
    await dir.delete(recursive: true);
  });

  String writeFile(String name, List<int> bytes) => (File('${dir.path}/$name')..writeAsBytesSync(bytes)).path;
  Map<String, String> metadataOf(FakeRequest r) => {
        for (final pair in r.header('upload-metadata')!.split(','))
          pair.split(' ')[0]: utf8.decode(base64.decode(pair.split(' ')[1])),
      };
  List<int> bytes(int n) => List<int>.generate(n, (i) => i % 251);

  test('creation carries metadata and the token; PATCH carries neither', () async {
    final path = writeFile('a.bin', bytes(40));
    final created = await api.uploads.create(
        name: 'a.bin', length: 40, parentId: admin.rootId, clientMTime: DateTime.utc(2023, 5, 1, 12));
    expect(created.url.toString(), startsWith('http://fake.test/v1/uploads/'));
    final done = await api.uploads.send(created, path);
    expect(done.finished, isTrue);
    final post = server.requests.singleWhere((r) => r.method == 'POST' && r.uri.path == '/v1/uploads');
    expect(post.header('authorization'), startsWith('Bearer '));
    expect(post.header('tus-resumable'), '1.0.0');
    expect(metadataOf(post), {
      'name': 'a.bin', 'parent_id': admin.rootId, 'client_mtime': '2023-05-01T12:00:00.000Z', 'on_conflict': 'version',
    });
    final patches = server.requests.where((r) => r.method == 'PATCH').toList();
    expect(patches.map((r) => r.header('authorization')), everyElement(isNull));
    expect(server.nodeAt(admin, '/a.bin')!.id, done.fileId);
    expect(server.contentOf(done.fileId!), bytes(40));
    expect(server.nodeAt(admin, '/a.bin')!.clientMTime, DateTime.utc(2023, 5, 1, 12));
  });

  test('sends in chunks and reports progress', () async {
    final path = writeFile('b.bin', bytes(40));
    final progress = <int>[];
    final created = await api.uploads.create(name: 'b.bin', length: 40, parentId: admin.rootId);
    await api.uploads.send(created, path, chunkSize: 16, onProgress: (sent, total) => progress.add(sent));
    expect(server.requests.where((r) => r.method == 'PATCH').map((r) => r.header('upload-offset')), ['0', '16', '32']);
    expect(progress, [16, 32, 40]);
  });

  test('an interrupted PATCH resumes from the offset HEAD reports', () async {
    final path = writeFile('c.bin', bytes(40));
    final created = await api.uploads.create(name: 'c.bin', length: 40, parentId: admin.rootId);
    server.failPatchAfter(20);
    await expectLater(api.uploads.send(created, path), throwsA(apiError(SfmErrorKind.network)));
    final status = await api.uploads.status(created.url);
    expect((status.offset, status.finished), (20, false));
    final done = await api.uploads.send(status, path);
    expect(server.contentOf(done.fileId!), bytes(40));
    expect(server.requests.where((r) => r.method == 'PATCH').last.header('upload-offset'), '20');
    expect(server.count('POST', '/v1/uploads'), 1);
  });

  test('a finished upload is not sent again', () async {
    final path = writeFile('d.bin', bytes(8));
    final done = await api.uploads.send(await api.uploads.create(name: 'd.bin', length: 8, parentId: admin.rootId), path);
    final patches = server.requests.where((r) => r.method == 'PATCH').length;
    final status = await api.uploads.status(done.url);
    expect((status.finished, status.fileId, status.offset), (true, done.fileId, 8));
    expect((await api.uploads.send(status, path)).fileId, done.fileId);
    expect(server.requests.where((r) => r.method == 'PATCH').length, patches);
  });

  test('an empty file is finished at creation', () async {
    final created = await api.uploads.create(name: 'empty.txt', length: 0, parentId: admin.rootId);
    expect(created.finished, isTrue);
    expect(server.requests.where((r) => r.method == 'PATCH'), isEmpty);
  });

  test('on_conflict fail reports name_conflict at the last PATCH', () async {
    server.seedFile(admin, admin.rootId, 'e.txt', [1]);
    final path = writeFile('e.txt', bytes(4));
    final created = await api.uploads.create(name: 'e.txt', length: 4, parentId: admin.rootId, onConflict: 'fail');
    await expectLater(api.uploads.send(created, path), throwsA(apiError(SfmErrorKind.conflict, 'name_conflict')));
  });

  test('an upload above the server limit is tooLarge', () async {
    server.maxUploadBytes = 10;
    await expectLater(
      api.uploads.create(name: 'big.bin', length: 11, parentId: admin.rootId),
      throwsA(apiError(SfmErrorKind.tooLarge, 'upload_too_large')),
    );
  });
}
```

Imports omitidos: `dart:convert`, `dart:io`, `package:sfm_api/sfm_api.dart`, `package:sfm_api/testing.dart`, `package:test/test.dart`, `support.dart`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_api && dart test test/tus_uploader_test.dart`
Expected: FAIL de compilação (`api.uploads` e `failPatchAfter` não existem).

- [ ] **Step 3: Implement `TusUploader` and the fake tus routes**

Conforme a interface. O corpo de cada `PATCH` é `File(localPath).openRead(offset, offset + n)` com `Content-Length: n`; o progresso é reportado ao fim de cada `PATCH` com o `Upload-Offset` devolvido. `send` sobre um `TusUpload` já concluído devolve o mesmo objeto sem rede. O falso guarda os envios por segredo (32 bytes aleatórios em base64url), responde `OPTIONS` e `HEAD` como o tusd, aplica `on_conflict` na conclusão com a mesma regra de `seedFile`, e responde 413 em texto (`ERR_MAX_SIZE_EXCEEDED`) quando `Upload-Length` passa de `maxUploadBytes`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd apps/shared/sfm_api && dart test`
Expected: PASS (`tus_uploader_test.dart` com 7 testes).

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add the resumable tus uploader with the upload URL as credential"
```

---

### Task 7: Eventos do servidor (SSE) com reconexão

**Files:**
- Create: `apps/shared/sfm_api/lib/src/event_stream.dart`, `apps/shared/sfm_api/lib/src/testing/fake_events.dart`
- Modify: `apps/shared/sfm_api/lib/src/api.dart`, `lib/src/testing/fake_server.dart`, `lib/sfm_api.dart`, `test/support.dart`
- Test: `apps/shared/sfm_api/test/event_stream_test.dart`

**Interfaces:**
- Consumes: o `Dio` autenticado e `sessionEnded` (Task 4).
- Produces:
  ```dart
  class SfmServerEvent {
    const SfmServerEvent(this.type, this.data);
    /// Emitted after the stream came back from a drop: whatever is on screen may be stale.
    static const String reconnected = 'sfm.reconnected';
    final String type; // node.changed, pipeline.progress, ... (contract §4.7)
    final Map<String, Object?> data;
  }

  class EventStream {
    Stream<SfmServerEvent> get events; // broadcast
    bool get connected;
    void start();
    Future<void> stop(); // closes the connection; no reconnection afterwards
  }

  // SfmApi gains:
  EventStream events({
    List<Duration> backoff = const [Duration(seconds: 1), Duration(seconds: 2), Duration(seconds: 4),
        Duration(seconds: 8), Duration(seconds: 16), Duration(seconds: 30)],
    Duration idleTimeout = const Duration(seconds: 60),
  });
  ```
  ```dart
  // SfmFakeServer gains:
  void emit(String type, Map<String, Object?> data, {FakeAccount? to}); // to every open stream, or to one account's
  void ping(); // a ": ping" comment on every open stream
  void closeEventStreams(); // ends the open streams, as a proxy or a server restart would
  int get openEventStreams;
  ```
  A partir desta tarefa, toda mutação de nó no falso (pasta criada, arquivo semeado ou enviado, renomear, mover, copiar, lixeira, restauração, purga) emite sozinha `node.changed` com `space_id`, `node_id`, `op` (os nomes de `changes.Op` do contrato §4.6) e um `seq` crescente para os fluxos abertos das contas do espaço, como o servidor do P02A.
  Regras: `GET /v1/events` com `Accept: text/event-stream` pelo `Dio` autenticado (a renovação da Task 4 vale aqui) e `ResponseType.stream`. Linhas `event:` e `data:` (várias `data:` se juntam com `\n`) e uma linha em branco formam um evento; comentários (`:`) só reiniciam o relógio de inatividade. Fim do fluxo, erro de rede ou `idleTimeout` sem nenhuma linha: espera `backoff[min(tentativa, último)]` e reconecta; depois de reconectar emite `SfmServerEvent(reconnected, {})` e zera a contagem. Uma `SfmApiException(unauthenticated)` (a sessão acabou) para o fluxo de vez.

- [ ] **Step 1: Write the failing test**

Acrescente a `test/support.dart`:

```dart
/// Polls until condition holds, failing after two seconds.
Future<void> until(bool Function() condition) async {
  for (var i = 0; i < 400; i++) {
    if (condition()) return;
    await Future<void>.delayed(const Duration(milliseconds: 5));
  }
  fail('condition not met within 2 s');
}
```

`apps/shared/sfm_api/test/event_stream_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  late SfmFakeServer server;
  late FakeAccount admin;
  late SfmApi api;
  setUp(() async {
    server = SfmFakeServer();
    admin = server.seedAdmin();
    api = apiFor(server, MemoryTokenStore());
    await signIn(api);
  });
  tearDown(() async {
    api.close();
    await server.close();
  });

  test('delivers events and ignores comments', () async {
    final stream = api.events()..start();
    addTearDown(stream.stop);
    await until(() => server.openEventStreams == 1);
    final next = stream.events.first;
    server.ping();
    server.emit('node.changed', {'space_id': admin.spaceId, 'node_id': 'n1', 'op': 'node_created', 'seq': 7});
    expect(
      await next,
      SfmServerEvent('node.changed', {'space_id': admin.spaceId, 'node_id': 'n1', 'op': 'node_created', 'seq': 7}),
    );
    expect(stream.connected, isTrue);
  });

  test('reconnects after a drop and announces it', () async {
    final stream = api.events(backoff: const [Duration(milliseconds: 10)])..start();
    addTearDown(stream.stop);
    await until(() => server.openEventStreams == 1);
    final next = stream.events.first;
    server.closeEventStreams();
    expect((await next).type, SfmServerEvent.reconnected);
    expect(server.count('GET', '/v1/events'), 2);
  });

  test('a silent stream is replaced after the idle timeout', () async {
    final stream = api.events(backoff: const [Duration.zero], idleTimeout: const Duration(milliseconds: 50))..start();
    addTearDown(stream.stop);
    expect((await stream.events.first).type, SfmServerEvent.reconnected);
  });

  test('stop closes the connection and never reconnects', () async {
    final stream = api.events(backoff: const [Duration(milliseconds: 10)])..start();
    await until(() => server.openEventStreams == 1);
    await stream.stop();
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(server.openEventStreams, 0);
    expect(server.count('GET', '/v1/events'), 1);
    expect(stream.connected, isFalse);
  });

  test('a revoked session stops the stream and ends the session', () async {
    final ended = <SessionEndReason>[];
    api.sessionEnded.listen(ended.add);
    final stream = api.events(backoff: const [Duration(milliseconds: 10)])..start();
    addTearDown(stream.stop);
    await until(() => server.openEventStreams == 1);
    server.revokeSessionsOf(admin);
    server.closeEventStreams();
    await until(() => ended.isNotEmpty);
    expect(ended, [SessionEndReason.sessionEnded]);
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(stream.connected, isFalse);
    expect(server.count('GET', '/v1/events'), 2);
  });
}
```

O primeiro teste compara eventos por `==`: implemente `==` e `hashCode` de `SfmServerEvent` sobre o tipo e os dados (igualdade profunda do mapa).

Imports omitidos: `package:sfm_api/sfm_api.dart`, `package:sfm_api/testing.dart`, `package:test/test.dart`, `support.dart`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_api && dart test test/event_stream_test.dart`
Expected: FAIL de compilação (`api.events` e `server.emit` não existem).

- [ ] **Step 3: Implement `EventStream` and the fake event route**

Conforme a interface. O analisador de linhas é uma função pura (`List<SfmServerEvent> parse(String chunk)` com estado de linha parcial), porque um evento pode chegar partido entre pacotes; o falso abre um `StreamController<List<int>>` por fluxo, escreve `: connected\n\n` e guarda a conta dona para `emit(to:)`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd apps/shared/sfm_api && dart test`
Expected: PASS (`event_stream_test.dart` com 5 testes).

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add the server-sent event stream with reconnection"
```

---

### Task 8: Domínio `Sfm*`, mapeadores e `PlatformServices`

**Files:**
- Create: `apps/shared/sfm_core/lib/src/models.dart`, `apps/shared/sfm_core/lib/src/mapping.dart`
- Create: `apps/shared/sfm_core/lib/platform.dart`, `apps/shared/sfm_core/lib/src/platform/unsupported_background_transfers.dart`
- Create: `apps/shared/sfm_core/lib/testing.dart`, `apps/shared/sfm_core/lib/src/testing/fake_platform_services.dart`
- Modify: `apps/shared/sfm_core/lib/sfm_core.dart`
- Test: `apps/shared/sfm_core/test/fixtures.dart`, `test/mapping_test.dart`, `test/platform_types_test.dart`

**Interfaces:**
- Consumes: os modelos `Api*` (Task 2).
- Produces:
  - `package:sfm_core/sfm_core.dart` exporta `src/models.dart` e `src/mapping.dart` (as tarefas seguintes acrescentam repositórios, cache e transferências):
    ```dart
    enum SfmNodeKind { folder, file }
    enum SfmMediaKind { document, image, audio, video, archive, code, data, other }
    enum SfmTagSource { user, ai }
    enum SfmUserRole { admin, user }
    enum SfmNodeSort { name, recent, size }
    enum SfmFileSort { recent, name, size }
    enum SfmPipelineStatus { processing, ready, partial }

    class SfmNodeRef { const SfmNodeRef({required this.id, required this.name}); final String id; final String name; }

    class SfmNode {
      const SfmNode({required this.id, required this.spaceId, this.parentId, required this.kind, required this.name,
          required this.size, required this.mime, this.currentVersionId, required this.createdAt, required this.updatedAt,
          this.trashedAt, this.ancestors = const [], this.file});
      final String id; final String spaceId; final String? parentId; final SfmNodeKind kind; final String name;
      final int size; final String mime; final String? currentVersionId; final DateTime createdAt; final DateTime updatedAt;
      final DateTime? trashedAt; final List<SfmNodeRef> ancestors;
      final SfmFile? file; // a file in a folder listing (P02 part A): pipeline, tags, favorite; null elsewhere
      bool get isFolder;
    }

    class SfmTag { const SfmTag({required this.name, required this.source}); final String name; final SfmTagSource source; }
    class SfmTagCount { const SfmTagCount({required this.name, required this.files}); final String name; final int files; }

    class SfmPipelineStage {
      const SfmPipelineStage({required this.state, this.reason, required this.updatedAt});
      final String state; // the contract value: pending, running, done, failed, waiting_model, ...
      final String? reason;
      final DateTime updatedAt;
    }

    class SfmPipeline {
      const SfmPipeline({required this.versionId, required this.status, required this.stages});
      final String versionId;
      final SfmPipelineStatus? status; // null for a status this app does not know yet
      final Map<String, SfmPipelineStage> stages;
    }

    class SfmFile {
      const SfmFile({required this.id, required this.spaceId, required this.parentId, required this.name, required this.path,
          required this.size, required this.mime, required this.sha256, required this.versionId, required this.versionNo,
          this.clientMTime, this.mediaKind, this.category, required this.createdAt, required this.updatedAt,
          required this.favorite, required this.tags, required this.contentUrl, this.pipeline});
      final String id; final String spaceId; final String parentId; final String name; final String path; final int size;
      final String mime; final String sha256; final String versionId; final int versionNo; final DateTime? clientMTime;
      final SfmMediaKind? mediaKind; final String? category; final DateTime createdAt; final DateTime updatedAt;
      final bool favorite; final List<SfmTag> tags;
      final Uri contentUrl; // absolute, signed: usable without a token for a few hours
      final SfmPipeline? pipeline;
    }

    class SfmSpace { const SfmSpace({required this.id, required this.kind, required this.name, required this.role, required this.rootId, required this.metadataLanguage}); ... }
    class SfmUser { const SfmUser({required this.id, required this.email, required this.name, required this.role, required this.locale, required this.disabled, required this.createdAt}); ... bool get isAdmin; }
    class SfmSession { const SfmSession({required this.id, required this.deviceName, required this.platform, required this.createdAt, required this.lastUsedAt, required this.expiresAt, required this.current}); ... }
    class SfmVersion { const SfmVersion({required this.id, required this.versionNo, required this.size, required this.mime, required this.sha256, this.clientMTime, required this.device, required this.createdAt, required this.current}); ... }
    class SfmServerInfo { const SfmServerInfo({required this.name, required this.version, required this.instanceId, required this.minClientVersion, required this.features, this.maxUploadBytes}); final Set<String> features; final int? maxUploadBytes; ... }
    class SfmPage<T> { const SfmPage(this.items, this.nextCursor); final List<T> items; final String? nextCursor; }
    ```
    ```dart
    // mapping.dart: the only place outside sfm_api that sees generated types.
    SfmNode nodeFromApi(ApiNode node, {Uri? baseUrl}); // an unknown kind maps to file; file mapped with fileFromApi when baseUrl is given
    SfmFile fileFromApi(ApiFile file, Uri baseUrl); // contentUrl = baseUrl.resolve(content_url); unknown media kind -> other
    SfmSpace spaceFromApi(ApiSpace space);
    SfmUser userFromApi(ApiUser user); // an unknown role maps to user
    SfmSession sessionFromApi(ApiSession session);
    SfmVersion versionFromApi(ApiFileVersion version);
    SfmTagCount tagCountFromApi(ApiTagCount tag);
    SfmServerInfo serverInfoFromApi(ApiServerInfo info); // maxUploadBytes = limits['max_upload_bytes']
    ApiTagInput tagToApi(SfmTag tag);
    ApiNodeSort nodeSortToApi(SfmNodeSort sort);
    ApiFileSort fileSortToApi(SfmFileSort sort);
    ApiMediaKind mediaKindToApi(SfmMediaKind kind);
    ```
  - `package:sfm_core/platform.dart`: o bloco do contrato §6.2 sem mudar uma vírgula (`SfmPlatform`, `PlatformCapabilities`, `PlatformServices`, `BackgroundTransfers`), mais os tipos que cruzam a fronteira com o P10, nas formas do contrato:
    ```dart
    class PickedFile { const PickedFile({required this.path, required this.name, required this.size, required this.modified, this.mimeType}); ... }
    class PickedFolderEntry { const PickedFolderEntry({required this.relativePath, required this.isDirectory, required this.size, required this.modified}); ... } // '/' separators
    class PickedFolder { const PickedFolder({required this.path, required this.name, required this.entries, required this.skipped}); ... } // directories before their contents
    /// Files or text handed to the app from outside: shared, or dropped on a desktop window.
    sealed class IncomingShare { const IncomingShare(); }
    final class IncomingFile extends IncomingShare { const IncomingFile(this.file); final PickedFile file; }
    final class IncomingFolder extends IncomingShare { const IncomingFolder(this.folder); final PickedFolder folder; }
    final class IncomingText extends IncomingShare { const IncomingText(this.text); final String text; }
    class UploadTask { const UploadTask({required this.id, required this.localPath, required this.uploadUrl, required this.size, required this.offset, required this.displayName}); ... }
    class DownloadTask { const DownloadTask({required this.id, required this.url, required this.destinationPath, required this.displayName}); ... }
    enum TransferState { queued, running, completed, failed, canceled }
    class TransferUpdate { const TransferUpdate({required this.taskId, required this.state, required this.bytesDone, required this.bytesTotal, this.errorCode, this.fileId}); ... }
    class SfmNotification { const SfmNotification({required this.id, required this.title, required this.body}); ... }

    /// For platforms whose transfers run in the app (capabilities.backgroundTransfers is false).
    class UnsupportedBackgroundTransfers implements BackgroundTransfers {
      const UnsupportedBackgroundTransfers(); // enqueue* throw UnsupportedError; updates is empty; cancel does nothing
    }
    ```
  - `package:sfm_core/testing.dart` (a Task 9 acrescenta o `MemoryLocalCache`):
    ```dart
    const PlatformCapabilities fakeCapabilities = PlatformCapabilities(dragAndDrop: false, folderUpload: false,
        backgroundTransfers: false, shareIntake: true, revealInFileManager: false, saveAs: false);

    class FakePlatformServices implements PlatformServices {
      FakePlatformServices({this.platform = SfmPlatform.android, this.capabilities = fakeCapabilities});
      @override final SfmPlatform platform;
      @override PlatformCapabilities capabilities;
      final List<List<PickedFile>> pickFilesResults; // each pickFiles() takes the first; none left gives []
      PickedFolder? nextFolder;
      String? nextSaveLocation;
      final List<String> openedWith;
      final List<String> revealed;
      final List<SfmNotification> notifications;
      bool microphoneAllowed; // true
      void share(List<IncomingShare> items); // delivered on incomingShares
      @override final FakeBackgroundTransfers backgroundTransfers;
    }

    class FakeBackgroundTransfers implements BackgroundTransfers {
      final List<UploadTask> uploads;
      final List<DownloadTask> downloads;
      final List<String> canceled;
      void emit(TransferUpdate update); // delivered on updates
    }
    ```
  Todos os tipos acima são imutáveis (salvo os campos de roteiro dos falsos) e têm `==`, `hashCode` e `toString` sobre todos os campos, com listas e mapas comparados elemento a elemento.

- [ ] **Step 1: Write the failing tests**

`apps/shared/sfm_core/test/fixtures.dart` (cabeçalho SPDX): a função `Map<String, Object?> contractFileJson()` com o mesmo mapa de `contractFile()` do teste da Task 2.

`apps/shared/sfm_core/test/mapping_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  final base = Uri.parse('http://nas.local:8080');

  test('files map to SfmFile with an absolute signed content URL', () {
    final file = fileFromApi(ApiFile.fromJson(contractFileJson()), base);
    expect(file.contentUrl.toString(), 'http://nas.local:8080/v1/files/018f3b5e-7c1a-7000-8000-000000000010/content?t=abc');
    expect(file.tags, const [SfmTag(name: 'aluguel', source: SfmTagSource.user), SfmTag(name: 'reajuste', source: SfmTagSource.ai)]);
    expect(file.pipeline!.status, SfmPipelineStatus.partial);
    expect(file.pipeline!.stages['describe'], SfmPipelineStage(state: 'waiting_model', reason: 'model:vision', updatedAt: DateTime.utc(2026, 11, 22, 10, 2)));
    expect((file.mediaKind, file.clientMTime, file.category), (null, null, null));
  });

  test('a folder listing entry carries its file when given the base URL', () {
    final node = ApiNode.fromJson({
      'id': '018f3b5e-7c1a-7000-8000-000000000010', 'space_id': '018f3b5e-7c1a-7000-8000-000000000001',
      'parent_id': '018f3b5e-7c1a-7000-8000-000000000002', 'kind': 'file', 'name': 'contract.pdf', 'size': 12,
      'mime': 'application/pdf', 'current_version_id': '018f3b5e-7c1a-7000-8000-000000000003',
      'created_by': '018f3b5e-7c1a-7000-8000-000000000004', 'created_at': '2026-11-22T10:00:00Z',
      'updated_at': '2026-11-22T10:05:00Z', 'trashed_at': null, 'file': contractFileJson(),
    });
    final listed = nodeFromApi(node, baseUrl: base).file!;
    expect(listed.contentUrl.toString(), 'http://nas.local:8080/v1/files/018f3b5e-7c1a-7000-8000-000000000010/content?t=abc');
    expect(listed.pipeline!.status, SfmPipelineStatus.partial);
    expect(nodeFromApi(node).file, isNull);
  });

  test('values this app does not know map to safe defaults', () {
    final json = contractFileJson()
      ..['media_kind'] = 'hologram'
      ..['pipeline'] = {'version_id': 'v', 'status': 'paused', 'stages': <String, Object?>{}};
    final file = fileFromApi(ApiFile.fromJson(json), base);
    expect(file.mediaKind, SfmMediaKind.other);
    expect(file.pipeline!.status, isNull);
  });

  test('server-info features become a set and the upload limit an int', () {
    final info = serverInfoFromApi(ApiServerInfo.fromJson({
      'name': 'Syvoray File Master', 'version': '0.1.0', 'commit': 'abc', 'api_version': 'v1',
      'instance_id': '018f3b5e-7c1a-7000-8000-000000000001', 'min_client_version': '0.1.0',
      'features': ['files', 'search'], 'limits': {'max_upload_bytes': 53687091200},
    }));
    expect(info.features, {'files', 'search'});
    expect((info.maxUploadBytes, info.minClientVersion), (53687091200, '0.1.0'));
  });

  test('sorts, media kinds and tags map to the contract values', () {
    expect(nodeSortToApi(SfmNodeSort.recent), ApiNodeSort.recent);
    expect(fileSortToApi(SfmFileSort.size), ApiFileSort.size);
    expect(mediaKindToApi(SfmMediaKind.image), ApiMediaKind.image);
    final input = tagToApi(const SfmTag(name: 'x', source: SfmTagSource.ai));
    expect((input.name, input.source), ('x', ApiTagSource.ai));
  });
}
```

`apps/shared/sfm_core/test/platform_types_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  final modified = DateTime.utc(2023, 5, 1, 12);

  test('platform types compare by value', () {
    expect(PickedFile(path: '/a', name: 'a', size: 1, modified: modified), PickedFile(path: '/a', name: 'a', size: 1, modified: modified.toLocal()));
    expect(
      PickedFolder(path: '/d', name: 'd', skipped: 1, entries: [PickedFolderEntry(relativePath: 'x', isDirectory: true, size: 0, modified: modified)]),
      PickedFolder(path: '/d', name: 'd', skipped: 1, entries: [PickedFolderEntry(relativePath: 'x', isDirectory: true, size: 0, modified: modified)]),
    );
    expect(const TransferUpdate(taskId: 't', state: TransferState.completed, bytesDone: 5, bytesTotal: 5, fileId: 'n1'),
        isNot(const TransferUpdate(taskId: 't', state: TransferState.completed, bytesDone: 5, bytesTotal: 5)));
    String describe(IncomingShare s) => switch (s) {
          IncomingFile(:final file) => 'file ${file.name}',
          IncomingFolder(:final folder) => 'folder ${folder.name}',
          IncomingText(:final text) => 'text $text',
        };
    expect(describe(const IncomingText('see page 3')), 'text see page 3');
  });

  test('platforms without background transfers refuse to enqueue', () async {
    const transfers = UnsupportedBackgroundTransfers();
    expect(() => transfers.enqueueUpload(UploadTask(id: 'u', localPath: '/a', uploadUrl: Uri.parse('http://x/u'), size: 1, offset: 0, displayName: 'a')),
        throwsUnsupportedError);
    expect(await transfers.updates.isEmpty, isTrue);
  });

  test('the fake platform hands out scripted picks and records calls', () async {
    final fake = FakePlatformServices()..pickFilesResults.add([PickedFile(path: '/a', name: 'a', size: 1, modified: modified)]);
    expect((await fake.pickFiles()).single.name, 'a');
    expect(await fake.pickFiles(), isEmpty);
    await fake.openWith('/tmp/a.pdf');
    expect(fake.openedWith, ['/tmp/a.pdf']);
    final shared = fake.incomingShares.first;
    fake.share([const IncomingText('hello')]);
    expect(await shared, [const IncomingText('hello')]);
    final update = fake.backgroundTransfers.updates.first;
    fake.backgroundTransfers.emit(const TransferUpdate(taskId: 't', state: TransferState.running, bytesDone: 1, bytesTotal: 2));
    expect((await update).bytesDone, 1);
  });
}
```

Imports omitidos: `package:flutter_test/flutter_test.dart`, `package:sfm_api/models.dart`, `package:sfm_core/platform.dart`, `package:sfm_core/sfm_core.dart`, `package:sfm_core/testing.dart`, `fixtures.dart`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd apps/shared/sfm_core && flutter test test/mapping_test.dart test/platform_types_test.dart`
Expected: FAIL de compilação (`fileFromApi`, `PickedFile`, `FakePlatformServices` não existem).

- [ ] **Step 3: Implement the models, the mappers, `platform.dart` and the fakes**

Conforme as interfaces; as datas são guardadas em UTC (`toUtc()`) para que `==` compare instantes. `IncomingShare` e as suas três formas são `final`/`sealed` para que `switch` seja exaustivo.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd apps/shared/sfm_core && flutter test`
Expected: PASS, 8 testes.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add Sfm domain models, API mappers and the PlatformServices contract"
```

---

### Task 9: Cache local com drift

**Files:**
- Create: `apps/shared/sfm_core/build.yaml`, `apps/shared/sfm_core/lib/src/cache/database.dart`, `apps/shared/sfm_core/lib/src/cache/local_cache.dart`, `apps/shared/sfm_core/lib/src/cache/drift_local_cache.dart`
- Create (gerado): `apps/shared/sfm_core/lib/src/cache/database.g.dart`
- Create: `apps/shared/sfm_core/lib/src/testing/memory_local_cache.dart`
- Modify: `apps/shared/sfm_core/lib/sfm_core.dart`, `lib/testing.dart`, `Makefile` (alvo `apps-generate`)
- Test: `apps/shared/sfm_core/test/local_cache_test.dart`

**Interfaces:**
- Consumes: drift e path_provider (Task 1).
- Produces:
  ```dart
  const int defaultDownloadsLimit = 1073741824; // 1 GiB

  class ServerRecord {
    const ServerRecord({required this.id, required this.baseUrl, required this.name, this.instanceId, required this.lastUsedAt, this.current = false});
    final String id; // made on this device when the server is added
    final Uri baseUrl;
    final String name;
    final String? instanceId; // instance_id from server-info
    final DateTime lastUsedAt;
    final bool current;
    ServerRecord copyWith({Uri? baseUrl, String? name, String? instanceId, DateTime? lastUsedAt, bool? current});
  }

  class CachedEntry { const CachedEntry(this.json, this.savedAt); final String json; final DateTime savedAt; }

  /// What the app keeps on the device: servers, the JSON of lists and metadata already seen,
  /// downloaded files (with a size limit, least recently used first out), transfers and settings.
  abstract interface class LocalCache {
    Future<List<ServerRecord>> servers(); // most recently used first
    Future<void> saveServer(ServerRecord server); // insert or replace; current: true clears it on every other
    Future<void> removeServer(String id); // also its entries, downloads (files deleted) and transfers
    Future<void> putEntry(String serverId, String key, String json);
    Future<CachedEntry?> entry(String serverId, String key);
    /// The cached copy of one file version, or null. Touching it makes it most recently used;
    /// a record whose file disappeared is dropped and reads as null.
    Future<String?> downloadedPath(String serverId, String fileId, String versionId);
    /// Where to write that version: <downloadsDir>/<serverId>/<fileId>/<versionId>/<fileName>, directories created.
    Future<String> downloadTarget(String serverId, String fileId, String versionId, String fileName);
    /// Registers a finished download and then deletes least recently used ones until the total fits
    /// the limit. The download just recorded is never the one evicted.
    Future<void> recordDownload(String serverId, String fileId, String versionId, int size);
    Future<int> downloadsSize();
    int get downloadsLimit;
    Future<void> setDownloadsLimit(int bytes); // evicts at once when needed
    Future<void> clearDownloads();
    Future<void> saveTransfer(String serverId, String id, String json);
    Future<List<String>> transfers(String serverId); // JSON documents, oldest first
    Future<void> deleteTransfer(String id);
    Future<String?> setting(String key);
    Future<void> putSetting(String key, String value);
    Future<void> close();
  }

  class DriftLocalCache implements LocalCache {
    DriftLocalCache(SfmDatabase db, {required Directory downloadsDir, int downloadsLimit = defaultDownloadsLimit, DateTime Function()? now});
    /// sfm.sqlite in the application documents directory; downloads under the application cache directory.
    static Future<DriftLocalCache> open();
  }

  @DriftDatabase(tables: [Servers, CachedEntries, Downloads, Transfers, Settings])
  class SfmDatabase extends _$SfmDatabase {
    SfmDatabase(super.executor);
    /// sfm.sqlite in the application documents directory, opened on a background isolate:
    /// SfmDatabase(LazyDatabase(() async => NativeDatabase.createInBackground(File(<documents>/sfm.sqlite)))).
    factory SfmDatabase.open();
    @override
    int get schemaVersion => 1;
  }
  ```
  ```dart
  // package:sfm_core/testing.dart gains:
  class MemoryLocalCache implements LocalCache {
    MemoryLocalCache({required Directory downloadsDir, int downloadsLimit = defaultDownloadsLimit, DateTime Function()? now});
  }
  ```
  Tabelas (cada uma com `@DataClassName('<Nome>Row')`, para não colidir com os tipos públicos): `Servers` (id, base_url, name, instance_id anulável, last_used_at, current), `CachedEntries` (server_id, key, json, saved_at; chave (server_id, key)), `Downloads` (server_id, file_id, version_id, path, size, last_access; chave (server_id, file_id, version_id)), `Transfers` (id, server_id, json, updated_at), `Settings` (key, value). Só `local_cache.dart` e `drift_local_cache.dart` são exportados; `SfmDatabase` sai por `package:sfm_core/sfm_core.dart` só para `runSfm` e os testes.

- [ ] **Step 1: Write the failing test**

`apps/shared/sfm_core/test/local_cache_test.dart` (o mesmo grupo roda contra as duas implementações, para o dublê dos testes do app se comportar como a real):

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

typedef MakeCache = LocalCache Function(Directory dir, DateTime Function() now);

void main() {
  final makers = <String, MakeCache>{
    'drift': (dir, now) => DriftLocalCache(SfmDatabase(NativeDatabase.memory()), downloadsDir: dir, downloadsLimit: 10, now: now),
    'memory': (dir, now) => MemoryLocalCache(downloadsDir: dir, downloadsLimit: 10, now: now),
  };

  for (final MapEntry(key: name, value: make) in makers.entries) {
    group(name, () {
      late Directory dir;
      late LocalCache cache;
      var clock = DateTime.utc(2026, 11, 22, 12);
      setUp(() async {
        dir = await Directory.systemTemp.createTemp('sfm-cache');
        clock = DateTime.utc(2026, 11, 22, 12);
        cache = make(dir, () => clock);
      });
      tearDown(() async {
        await cache.close();
        await dir.delete(recursive: true);
      });

      Future<void> download(String fileId, int size) async {
        final path = await cache.downloadTarget('s1', fileId, 'v1', '$fileId.bin');
        File(path).writeAsBytesSync(List.filled(size, 1));
        await cache.recordDownload('s1', fileId, 'v1', size);
        clock = clock.add(const Duration(minutes: 1));
      }

      test('entries are kept per server and key', () async {
        await cache.putEntry('s1', 'children:root:name', '{"items":[]}');
        expect((await cache.entry('s1', 'children:root:name'))!.json, '{"items":[]}');
        expect((await cache.entry('s1', 'children:root:name'))!.savedAt, DateTime.utc(2026, 11, 22, 12));
        expect(await cache.entry('s2', 'children:root:name'), isNull);
      });

      test('one current server at a time; forgetting a server drops its data', () async {
        final a = ServerRecord(id: 's1', baseUrl: Uri.parse('http://nas.local:8080'), name: 'nas.local', lastUsedAt: clock, current: true);
        await cache.saveServer(a);
        await cache.saveServer(ServerRecord(id: 's2', baseUrl: Uri.parse('https://files.example.com'), name: 'files', lastUsedAt: clock.add(const Duration(hours: 1)), current: true));
        expect((await cache.servers()).map((s) => (s.id, s.current)), [('s2', true), ('s1', false)]);
        await cache.putEntry('s1', 'me', '{}');
        await download('f1', 2);
        await cache.removeServer('s1');
        expect((await cache.servers()).map((s) => s.id), ['s2']);
        expect(await cache.entry('s1', 'me'), isNull);
        expect(await cache.downloadsSize(), 0);
      });

      test('evicts least recently used downloads beyond the limit', () async {
        await download('f1', 6);
        await download('f2', 3);
        expect(await cache.downloadedPath('s1', 'f1', 'v1'), isNotNull); // f1 is now the most recent
        clock = clock.add(const Duration(minutes: 1));
        await download('f3', 4); // 13 bytes > 10: f2 goes
        expect(await cache.downloadedPath('s1', 'f2', 'v1'), isNull);
        expect(await cache.downloadsSize(), 10);
        await cache.setDownloadsLimit(4);
        expect(await cache.downloadedPath('s1', 'f1', 'v1'), isNull);
        expect(await cache.downloadedPath('s1', 'f3', 'v1'), isNotNull);
      });

      test('a download deleted outside the app reads as missing', () async {
        await download('f1', 2);
        File((await cache.downloadedPath('s1', 'f1', 'v1'))!).deleteSync();
        expect(await cache.downloadedPath('s1', 'f1', 'v1'), isNull);
        expect(await cache.downloadsSize(), 0);
      });

      test('transfers and settings are stored as given', () async {
        await cache.saveTransfer('s1', 't1', '{"id":"t1"}');
        await cache.saveTransfer('s1', 't2', '{"id":"t2"}');
        await cache.saveTransfer('s1', 't1', '{"id":"t1","status":"paused"}');
        expect(await cache.transfers('s1'), ['{"id":"t1","status":"paused"}', '{"id":"t2"}']);
        await cache.deleteTransfer('t1');
        expect(await cache.transfers('s1'), ['{"id":"t2"}']);
        await cache.putSetting('settings.theme', 'dark');
        expect(await cache.setting('settings.theme'), 'dark');
      });
    });
  }

  test('the database file keeps everything across reopening', () async {
    final dir = await Directory.systemTemp.createTemp('sfm-db');
    addTearDown(() => dir.delete(recursive: true));
    final file = File('${dir.path}/sfm.sqlite');
    final first = DriftLocalCache(SfmDatabase(NativeDatabase(file)), downloadsDir: dir);
    await first.saveTransfer('s1', 't1', '{"id":"t1"}');
    await first.close();
    final second = DriftLocalCache(SfmDatabase(NativeDatabase(file)), downloadsDir: dir);
    expect(await second.transfers('s1'), ['{"id":"t1"}']);
    await second.close();
  });
}
```

Imports omitidos: `dart:io`, `package:drift/native.dart`, `package:flutter_test/flutter_test.dart`, `package:sfm_core/sfm_core.dart`, `package:sfm_core/testing.dart`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_core && flutter test test/local_cache_test.dart`
Expected: FAIL de compilação (`DriftLocalCache`, `MemoryLocalCache`, `SfmDatabase` não existem).

- [ ] **Step 3: Tables, generation and the two implementations**

`apps/shared/sfm_core/build.yaml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
targets:
  $default:
    builders:
      drift_dev:
        options:
          store_date_time_values_as_text: false
      source_gen:combining_builder:
        options:
          preamble: "// Code generated by build_runner. DO NOT EDIT."
```

No `Makefile`, o alvo `apps-generate` ganha a linha `cd apps/shared/sfm_core && dart run build_runner build --delete-conflicting-outputs`, antes da linha do `find ... dart format` (o código gerado sai sempre formatado com a largura de 100 colunas do workspace, e `apps-analyze` o confere junto com o resto). Escreva as tabelas e `SfmDatabase` em `database.dart` (com `part 'database.g.dart';`), rode `make apps-generate` e implemente `DriftLocalCache` e `MemoryLocalCache` conforme a interface. Se o `check-headers` acusar o `database.g.dart` (o drift não passar pelo construtor que aplica o `preamble`), acrescente a marca `GENERATED CODE - DO NOT MODIFY BY HAND` às aceitas por `scripts/check-license-headers.sh`, com um caso novo no teste dele, e registre em "Pendências de interface".

- [ ] **Step 4: Run test to verify it passes**

Run: `cd apps/shared/sfm_core && flutter test test/local_cache_test.dart`
Expected: PASS, 11 testes. Este é o primeiro teste que carrega o SQLite nativo pelo gancho de build: anote a linha 11 de "A verificar no início".

- [ ] **Step 5: Commit**

```bash
git add -A && make check-headers
git commit -s -m "feat(apps): add the drift-backed local cache with a size-limited download store"
```

---

### Task 10: Endereço local, servidores, sessão, ajustes e os provedores básicos

**Files:**
- Create: `apps/shared/sfm_core/lib/src/connection/local_address.dart`, `server_address.dart`, `servers.dart`
- Create: `apps/shared/sfm_core/lib/src/session/secure_token_store.dart`, `session_controller.dart`
- Create: `apps/shared/sfm_core/lib/src/settings/settings_controller.dart`, `apps/shared/sfm_core/lib/providers.dart`
- Modify: `apps/shared/sfm_core/lib/sfm_core.dart`
- Test: `apps/shared/sfm_core/test/support.dart`, `test/local_address_test.dart`, `test/session_controller_test.dart`, `test/settings_controller_test.dart`

**Interfaces:**
- Consumes: `SfmApi`, `TokenStore`, `MemoryTokenStore`, `SessionEndReason`, `SfmApiException` (Tasks 4 a 7); mapeadores e `PlatformServices` (Task 8); `LocalCache`, `ServerRecord` (Task 9).
- Produces:
  ```dart
  /// True when host is on the local network: IPv4 in 10/8, 172.16/12, 192.168/16, 127/8, 169.254/16 or
  /// 100.64/10; IPv6 ::1, fc00::/7 or fe80::/10 (IPv4-mapped addresses use the IPv4 rule); single-label
  /// names; names under local, lan, home.arpa or internal. Case and a trailing dot do not matter.
  /// The Apple platforms allow plain HTTP to all of these natively (P10), so the rule fits inside theirs.
  bool isLocalAddress(String host);

  enum ConnectionProblem { invalidAddress, httpNotAllowed, unreachable, notSfm, appTooOld }

  class ConnectionFailure implements Exception {
    const ConnectionFailure(this.problem, {this.minimumVersion});
    final ConnectionProblem problem;
    final String? minimumVersion; // for appTooOld
  }

  /// What the user typed ("nas.local:8080", "https://files.example.com/") as a base URL with no path.
  /// A scheme in the input wins over [https]. ConnectionFailure(invalidAddress) for anything that is not
  /// host[:port] with an optional "/"; ConnectionFailure(httpNotAllowed) for http to a host that is not local.
  Uri parseServerAddress(String input, {required bool https});

  /// Numeric x.y.z comparison; anything after "-" or "+" is ignored.
  bool versionAtLeast(String version, String minimum);

  /// GET /v1/server-info, then the version check. ConnectionFailure(unreachable | notSfm | appTooOld).
  Future<SfmServerInfo> probeServer(Uri baseUrl, {required String appVersion, HttpClientAdapter? adapter});

  class ServerConnectionState {
    const ServerConnectionState(this.servers);
    final List<ServerRecord> servers; // most recently used first
    ServerRecord? get current;
  }

  class ServerConnectionController extends AsyncNotifier<ServerConnectionState> {
    /// Makes the server current. A record with the same instance id is updated (same tokens), not duplicated.
    Future<ServerRecord> add(Uri baseUrl, SfmServerInfo info);
    Future<void> select(String id);
    Future<void> forget(String id); // its tokens and cached data go too
  }

  /// Tokens of one server in the system's secure storage, under "sfm.tokens.<serverId>".
  class SecureTokenStore implements TokenStore {
    SecureTokenStore(this.serverId, {FlutterSecureStorage storage = defaultSecureStorage});
    final String serverId;
  }
  /// On macOS the data-protection keychain needs a provisioning profile; the legacy keychain does not (P10).
  const FlutterSecureStorage defaultSecureStorage = FlutterSecureStorage(mOptions: MacOsOptions(usesDataProtectionKeychain: false));

  sealed class SessionState { const SessionState(); }
  final class NoServer extends SessionState { const NoServer(); }
  final class NeedsSetup extends SessionState { const NeedsSetup(this.server); final ServerRecord server; }
  final class SignedOut extends SessionState {
    const SignedOut(this.server, {this.reason});
    final ServerRecord server;
    final SessionEndReason? reason; // why the last session ended; null after an explicit sign-out
  }
  final class SignedIn extends SessionState {
    const SignedIn(this.server, this.user, {this.offline = false});
    final ServerRecord server;
    final SfmUser user;
    final bool offline; // the server could not be reached; the user and lists come from the cache
  }

  class SessionController extends AsyncNotifier<SessionState> {
    /// Probes, remembers the server as current and moves to NeedsSetup or SignedOut. Throws ConnectionFailure,
    /// httpNotAllowed included for http to a host that is not local (the screen checks too; this is the guard).
    Future<void> connect(Uri baseUrl);
    Future<void> createFirstAdmin({required String email, required String name, required String password});
    Future<void> signIn({required String email, required String password}); // throws SfmApiException
    Future<void> signOut();
    Future<void> switchServer(String serverId);
    Future<void> forgetServer(String serverId);
  }

  enum SfmThemeMode { system, light, dark }

  class SfmSettings {
    const SfmSettings({this.themeMode = SfmThemeMode.system, this.localeTag, this.downloadsLimit = defaultDownloadsLimit});
    final SfmThemeMode themeMode;
    final String? localeTag; // null follows the system; 'en' or 'pt'
    final int downloadsLimit;
  }

  class SettingsController extends AsyncNotifier<SfmSettings> {
    Future<void> setThemeMode(SfmThemeMode mode); // setting "settings.theme"
    Future<void> setLocaleTag(String? tag); // "settings.locale", "" for the system
    Future<void> setDownloadsLimit(int bytes); // "settings.downloads_limit"; also LocalCache.setDownloadsLimit
  }
  ```
  `package:sfm_core/providers.dart` (contrato §6.2; as Tasks 11 e 12 acrescentam os repositórios e o gerenciador de transferências):
  ```dart
  final platformServicesProvider = Provider<PlatformServices>((ref) => throw StateError('runSfm overrides platformServicesProvider'));
  final localCacheProvider = Provider<LocalCache>((ref) => throw StateError('runSfm overrides localCacheProvider'));
  final appVersionProvider = Provider<String>((ref) => '0.1.0');
  final clockProvider = Provider<DateTime Function()>((ref) => DateTime.now);
  final apiAdapterProvider = Provider<HttpClientAdapter?>((ref) => null); // tests put the fake server here
  final tokenStoreFactoryProvider = Provider<TokenStore Function(String serverId)>((ref) => SecureTokenStore.new);
  final serverConnectionProvider = AsyncNotifierProvider<ServerConnectionController, ServerConnectionState>(ServerConnectionController.new);
  final apiProvider = Provider<SfmApi?>(...); // for the current server, null without one; closed on dispose
  final sessionControllerProvider = AsyncNotifierProvider<SessionController, SessionState>(SessionController.new);
  final serverInfoProvider = FutureProvider<SfmServerInfo?>(...); // cached under "server-info"; the cached copy when unreachable
  final eventStreamProvider = StreamProvider<SfmServerEvent>(...); // only while SignedIn and online; stops on dispose
  final settingsControllerProvider = AsyncNotifierProvider<SettingsController, SfmSettings>(SettingsController.new);
  ```
  Regras de `SessionController.build()`: sem servidor atual, `NoServer`. Com servidor e sem tokens: `GET /v1/setup` dá `NeedsSetup` ou `SignedOut`; servidor inalcançável, `SignedOut`. Com tokens: `me()` dá `SignedIn` e grava o usuário na entrada `me` do cache; `SfmApiException` transitória com usuário no cache dá `SignedIn(offline: true)`; sem usuário no cache, `SignedOut`; `unauthenticated` dá `SignedOut` com o motivo. O controlador escuta `api.sessionEnded`: `signedOut` vira `SignedOut(reason: null)`, qualquer outro motivo vira `SignedOut(reason: <motivo>)`. O nome do aparelho mandado ao servidor é `Platform.localHostname` (ou o nome da plataforma, se ele for vazio ou `localhost`), e `platform` vem de `PlatformServices.platform`.

- [ ] **Step 1: Write the failing tests**

`apps/shared/sfm_core/test/support.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// A fake server, a cache and token stores shared by every container a test makes, like the
/// files and keychain of one device across app restarts.
class CoreHarness {
  CoreHarness._(this.server, this.dir, this.cache);
  static Future<CoreHarness> create() async {
    final dir = await Directory.systemTemp.createTemp('sfm-core');
    final server = SfmFakeServer();
    return CoreHarness._(server, dir, MemoryLocalCache(downloadsDir: dir, now: () => server.now));
  }

  final SfmFakeServer server;
  final Directory dir;
  final MemoryLocalCache cache;
  final Map<String, MemoryTokenStore> tokens = {};
  final FakePlatformServices platform = FakePlatformServices();
  HttpClientAdapter? adapter; // defaults to server.adapter()

  ProviderContainer container() => ProviderContainer.test(
        retry: (_, _) => null,
        overrides: [
          localCacheProvider.overrideWithValue(cache),
          apiAdapterProvider.overrideWithValue(adapter ?? server.adapter()),
          tokenStoreFactoryProvider.overrideWithValue((id) => tokens.putIfAbsent(id, MemoryTokenStore.new)),
          platformServicesProvider.overrideWithValue(platform),
          clockProvider.overrideWithValue(() => server.now),
        ],
      );

  Future<void> dispose() async {
    await server.close();
    await dir.delete(recursive: true);
  }
}

final nas = Uri.parse('http://nas.local:8080');

/// Connects and signs in as the seeded admin.
Future<void> signedIn(ProviderContainer c) async {
  await c.read(sessionControllerProvider.future);
  await c.read(sessionControllerProvider.notifier).connect(nas);
  await c.read(sessionControllerProvider.notifier).signIn(email: 'admin@example.com', password: SfmFakeServer.defaultPassword);
}
```

`apps/shared/sfm_core/test/local_address_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  test('isLocalAddress classifies hosts', () {
    const local = [
      '192.168.1.10', '10.0.0.5', '172.16.0.1', '172.31.255.255', '127.0.0.1', '169.254.10.20', '100.64.0.1',
      '100.127.255.254', '::1', 'fd12:3456::1', 'fe80::1', '::ffff:192.168.0.2', 'nas', 'localhost', 'nas.local',
      'NAS.LOCAL.', 'files.lan', 'nas.home.arpa', 'box.internal',
    ];
    const public = [
      '8.8.8.8', '172.32.0.1', '100.128.0.1', '203.0.113.5', '2001:db8::1', '::ffff:8.8.8.8', 'example.com',
      'nas.example.com', 'local.example.com', 'lan.example.org',
    ];
    for (final host in local) {
      expect(isLocalAddress(host), isTrue, reason: host);
    }
    for (final host in public) {
      expect(isLocalAddress(host), isFalse, reason: host);
    }
  });

  test('parseServerAddress builds a base URL and refuses http to public hosts', () {
    expect(parseServerAddress(' nas.local:8080 ', https: false).toString(), 'http://nas.local:8080');
    expect(parseServerAddress('https://files.example.com/', https: false).toString(), 'https://files.example.com');
    expect(parseServerAddress('192.168.1.10', https: true).toString(), 'https://192.168.1.10');
    Matcher failure(ConnectionProblem p) => throwsA(isA<ConnectionFailure>().having((f) => f.problem, 'problem', p));
    expect(() => parseServerAddress('203.0.113.5:8080', https: false), failure(ConnectionProblem.httpNotAllowed));
    expect(() => parseServerAddress('http://example.com', https: true), failure(ConnectionProblem.httpNotAllowed));
    expect(() => parseServerAddress('files.example.com/sfm', https: true), failure(ConnectionProblem.invalidAddress));
    expect(() => parseServerAddress('', https: true), failure(ConnectionProblem.invalidAddress));
    expect(() => parseServerAddress('nas.local:99999', https: false), failure(ConnectionProblem.invalidAddress));
  });

  test('versionAtLeast compares numerically', () {
    expect(versionAtLeast('0.1.0', '0.1.0'), isTrue);
    expect(versionAtLeast('0.1.0', '0.2.0'), isFalse);
    expect(versionAtLeast('1.10.0', '1.9.3'), isTrue);
    expect(versionAtLeast('0.1.0-dev+abc', '0.1.0'), isTrue);
  });
}
```

`apps/shared/sfm_core/test/session_controller_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  late CoreHarness h;
  setUp(() async => h = await CoreHarness.create());
  tearDown(() => h.dispose());

  test('with no server the session asks to connect', () async {
    expect(await h.container().read(sessionControllerProvider.future), isA<NoServer>());
  });

  test('an empty server asks for setup, and setup signs in', () async {
    final c = h.container();
    await c.read(sessionControllerProvider.future);
    await c.read(sessionControllerProvider.notifier).connect(nas);
    expect(await c.read(sessionControllerProvider.future), isA<NeedsSetup>());
    await c.read(sessionControllerProvider.notifier).createFirstAdmin(email: 'admin@example.com', name: 'Admin', password: SfmFakeServer.defaultPassword);
    final state = await c.read(sessionControllerProvider.future) as SignedIn;
    expect((state.user.email, state.user.isAdmin, state.offline, state.server.baseUrl), ('admin@example.com', true, false, nas));
  });

  test('an app older than the server minimum cannot connect', () async {
    h.server.minClientVersion = '9.0.0';
    final c = h.container();
    await c.read(sessionControllerProvider.future);
    await expectLater(
      c.read(sessionControllerProvider.notifier).connect(nas),
      throwsA(isA<ConnectionFailure>().having((f) => (f.problem, f.minimumVersion), 'failure', (ConnectionProblem.appTooOld, '9.0.0'))),
    );
    expect(await c.read(sessionControllerProvider.future), isA<NoServer>());
  });

  test('a wrong password keeps the user signed out with the server code', () async {
    h.server.seedAdmin();
    final c = h.container();
    await c.read(sessionControllerProvider.future);
    await c.read(sessionControllerProvider.notifier).connect(nas);
    await expectLater(
      c.read(sessionControllerProvider.notifier).signIn(email: 'admin@example.com', password: 'nope-nope'),
      throwsA(isA<SfmApiException>().having((e) => e.code, 'code', 'invalid_credentials')),
    );
    expect(await c.read(sessionControllerProvider.future), isA<SignedOut>());
  });

  test('startup with an unreachable server keeps the user signed in', () async {
    h.server.seedAdmin();
    final first = h.container();
    await signedIn(first);
    first.dispose();
    h.server.offline = true;
    final state = await h.container().read(sessionControllerProvider.future);
    expect(state, isA<SignedIn>().having((s) => (s.offline, s.user.email), 'state', (true, 'admin@example.com')));
  });

  test('a session revoked on the server signs out with the reason', () async {
    final admin = h.server.seedAdmin();
    final c = h.container();
    await signedIn(c);
    h.server.revokeSessionsOf(admin);
    h.server.expireAccessTokens();
    await expectLater(c.read(apiProvider)!.auth.me(), throwsA(isA<SfmApiException>()));
    await pumpEventQueue();
    expect(await c.read(sessionControllerProvider.future),
        isA<SignedOut>().having((s) => s.reason, 'reason', SessionEndReason.sessionEnded));
  });

  test('signing out clears the tokens and gives no reason', () async {
    h.server.seedAdmin();
    final c = h.container();
    await signedIn(c);
    await c.read(sessionControllerProvider.notifier).signOut();
    expect(await c.read(sessionControllerProvider.future), isA<SignedOut>().having((s) => s.reason, 'reason', isNull));
    expect(await h.tokens.values.single.read(), isNull);
  });

  test('servers are remembered and each keeps its own session', () async {
    final other = SfmFakeServer()..seedAdmin();
    addTearDown(other.close);
    h.server.seedAdmin();
    h.adapter = _ByHost({'nas.local': h.server.adapter(), 'files.lan': other.adapter()});
    final c = h.container();
    await signedIn(c); // nas.local
    await c.read(sessionControllerProvider.notifier).connect(Uri.parse('http://files.lan'));
    expect(await c.read(sessionControllerProvider.future), isA<SignedOut>());
    final servers = (await c.read(serverConnectionProvider.future)).servers;
    expect(servers.map((s) => (s.baseUrl.host, s.current)), [('files.lan', true), ('nas.local', false)]);
    await c.read(sessionControllerProvider.notifier).switchServer(servers.last.id);
    expect(await c.read(sessionControllerProvider.future), isA<SignedIn>());
  });
}

/// Sends each request to the fake server of its host.
class _ByHost implements HttpClientAdapter {
  _ByHost(this.byHost);
  final Map<String, HttpClientAdapter> byHost;
  @override
  Future<ResponseBody> fetch(RequestOptions options, Stream<Uint8List>? requestStream, Future<void>? cancelFuture) =>
      byHost[options.uri.host]!.fetch(options, requestStream, cancelFuture);
  @override
  void close({bool force = false}) {}
}
```

O falso de cada servidor tem `instance_id` próprio (um UUID novo por `SfmFakeServer`), o que este teste usa: os dois registros não se fundem.

`apps/shared/sfm_core/test/settings_controller_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  late CoreHarness h;
  setUp(() async => h = await CoreHarness.create());
  tearDown(() => h.dispose());

  test('defaults, then changes that survive a restart', () async {
    final first = h.container();
    expect(await first.read(settingsControllerProvider.future), const SfmSettings());
    await first.read(settingsControllerProvider.notifier).setThemeMode(SfmThemeMode.dark);
    await first.read(settingsControllerProvider.notifier).setLocaleTag('pt');
    first.dispose();
    expect(await h.container().read(settingsControllerProvider.future), const SfmSettings(themeMode: SfmThemeMode.dark, localeTag: 'pt'));
  });

  test('the downloads limit reaches the cache', () async {
    final c = h.container();
    await c.read(settingsControllerProvider.future);
    await c.read(settingsControllerProvider.notifier).setDownloadsLimit(5);
    expect(h.cache.downloadsLimit, 5);
  });

  test('the secure token store keeps tokens per server', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    FlutterSecureStorage.setMockInitialValues({});
    final tokens = AuthTokens(accessToken: 'a', refreshToken: 'r', accessExpiresAt: DateTime.utc(2026, 11, 22, 12, 15));
    await SecureTokenStore('s1').write(tokens);
    expect(await SecureTokenStore('s1').read(), tokens);
    expect(await SecureTokenStore('s2').read(), isNull);
    await SecureTokenStore('s1').clear();
    expect(await SecureTokenStore('s1').read(), isNull);
  });
}
```

Imports omitidos: `dart:io`, `dart:typed_data`, `package:dio/dio.dart`, `package:flutter_riverpod/flutter_riverpod.dart`, `package:flutter_secure_storage/flutter_secure_storage.dart`, `package:flutter_test/flutter_test.dart`, `package:sfm_api/sfm_api.dart`, `package:sfm_api/testing.dart`, `package:sfm_core/providers.dart`, `package:sfm_core/sfm_core.dart`, `package:sfm_core/testing.dart`, `support.dart`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd apps/shared/sfm_core && flutter test test/local_address_test.dart test/session_controller_test.dart test/settings_controller_test.dart`
Expected: FAIL de compilação (`isLocalAddress`, `sessionControllerProvider`, `SfmSettings` não existem).

- [ ] **Step 3: Implement**

Conforme as interfaces. `isLocalAddress` usa `InternetAddress.tryParse` para literais (sem consultar DNS); nomes, pelo sufixo. `probeServer` chama `SfmApi.probe` e traduz: `SfmApiException` de rede ou tempo esgotado → `unreachable`; `protocol` → `notSfm`; `api_version` diferente de `v1` → `notSfm`. `ServerRecord.id` é um UUID v4 feito com `Random.secure()` (sem pacote novo); `name` é o host. `apiProvider` monta a `SfmApi` com `tokenStoreFactoryProvider(server.id)`, `apiAdapterProvider` e `now: ref.watch(clockProvider)`, a reconstrói quando o servidor atual muda e a fecha no `onDispose`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd apps/shared/sfm_core && flutter test`
Expected: PASS (`local_address_test.dart` com 3 testes, `session_controller_test.dart` com 8, `settings_controller_test.dart` com 3, e os anteriores).

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add server connections, sessions, settings and the core providers"
```

---

### Task 11: Repositórios de nós, arquivos e tags, com cache e modo offline

**Files:**
- Create: `apps/shared/sfm_core/lib/src/repositories/fresh.dart`, `nodes_repository.dart`, `files_repository.dart`, `tags_repository.dart`
- Modify: `apps/shared/sfm_core/lib/providers.dart`, `apps/shared/sfm_core/lib/sfm_core.dart`
- Test: `apps/shared/sfm_core/test/repositories_test.dart`

**Interfaces:**
- Consumes: `SfmApi` com `nodes`, `files`, `tags` (Task 5); mapeadores (Task 8); `LocalCache` (Task 9); `apiProvider`, `localCacheProvider`, `serverConnectionProvider`, `CoreHarness`, `signedIn` (Task 10).
- Produces:
  ```dart
  /// A value, and whether it came from the cache because the server could not be reached.
  class Fresh<T> {
    const Fresh(this.value, {this.offline = false, this.savedAt});
    final T value;
    final bool offline;
    final DateTime? savedAt; // when the cached copy was saved
  }

  class SfmFileQuery {
    const SfmFileQuery({this.mediaKind, this.favorite = false, this.tag, this.sort = SfmFileSort.recent});
    final SfmMediaKind? mediaKind;
    final bool favorite;
    final String? tag;
    final SfmFileSort sort;
    String get cacheKey; // "files:<kind or any>:<favorite>:<tag>:<sort>"
  }

  class NodesRepository {
    NodesRepository({required SfmApi api, required LocalCache cache, required String serverId});
    Future<List<SfmSpace>> spaces(); // cache key "spaces"
    Future<String> personalRootId();
    Future<Fresh<SfmPage<SfmNode>>> children(String folderId, {SfmNodeSort sort = SfmNodeSort.name, String? cursor}); // "children:<id>:<sort>"
    Future<Fresh<SfmNode>> node(String id); // "node:<id>"
    Future<SfmNode> createFolder(String parentId, String name);
    Future<SfmNode> rename(String id, String name);
    Future<SfmNode> move(String id, String parentId);
    Future<SfmNode> copy(String id, String parentId);
    Future<void> trash(String id);
    Future<SfmNode> restore(String id);
    Future<SfmPage<SfmNode>> trashed({String? cursor});
    Future<void> purge(String id);
  }

  class FilesRepository {
    FilesRepository({required SfmApi api, required LocalCache cache, required String serverId});
    Future<Fresh<SfmPage<SfmFile>>> list(SfmFileQuery query, {String? cursor});
    Future<Fresh<SfmFile>> file(String id); // "file:<id>"
    Future<List<SfmVersion>> versions(String id);
    Future<SfmFile> restoreVersion(String fileId, String versionId);
    Future<void> setFavorite(String fileId, bool favorite);
    /// Thumbnail bytes, kept in memory (at most 200) per node, version and size; null when there is none.
    Future<Uint8List?> thumbnail(String nodeId, {String? versionId, int size = 256});
    /// The first maxBytes of the file as text (UTF-8; malformed bytes replaced) and whether it was cut.
    Future<({String text, bool truncated})> previewText(SfmFile file, {int maxBytes = 1048576});
    /// A local copy of the current version: the cached download, or a new one recorded in the cache.
    Future<String> localCopy(SfmFile file, {void Function(int received, int total)? onProgress});
  }

  class TagsRepository {
    TagsRepository({required SfmApi api, required String serverId, required Uri baseUrl});
    Future<List<SfmTagCount>> list({String? prefix});
    Future<SfmTagCount> create(String name);
    Future<SfmFile> setFileTags(String fileId, List<SfmTag> tags);
  }

  // providers.dart gains (each throws StateError without a current server; screens read them only when signed in):
  final nodesRepositoryProvider = Provider<NodesRepository>(...);
  final filesRepositoryProvider = Provider<FilesRepository>(...);
  final tagsRepositoryProvider = Provider<TagsRepository>(...);
  ```
  Regras: só a primeira página (sem cursor) de cada lista vai para o cache, como o JSON gerado (`toJson()` da página), e metadados de nó e arquivo também; o cache se lê de volta com `fromJson` e os mapeadores. `children` mapeia cada item com `nodeFromApi(item, baseUrl: api.baseUrl)`, da rede e do cache, para que cada arquivo da listagem traga o seu `SfmFile` (P02 parte A); os outros métodos de nó mapeiam sem `baseUrl`. Uma `SfmApiException` transitória com cópia no cache devolve `Fresh(..., offline: true, savedAt: ...)`; sem cópia, ou numa página com cursor, o erro sobe. `previewText` e `localCopy` usam a URL assinada do `SfmFile`; um 401 nela (venceu, 6 h) busca o arquivo de novo e tenta uma vez com a URL nova.

- [ ] **Step 1: Write the failing test**

`apps/shared/sfm_core/test/repositories_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  late CoreHarness h;
  late FakeAccount admin;
  late ProviderContainer c;
  setUp(() async {
    h = await CoreHarness.create();
    admin = h.server.seedAdmin();
    c = h.container();
    await signedIn(c);
  });
  tearDown(() => h.dispose());

  test('children are fetched and saved for later', () async {
    final docs = h.server.seedFolder(admin, admin.rootId, 'Docs');
    h.server.seedFile(admin, docs.id, 'a.txt', [1]);
    final page = await c.read(nodesRepositoryProvider).children(docs.id);
    expect(page.offline, isFalse);
    expect(page.value.items.map((n) => n.name), ['a.txt']);
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    expect(await h.cache.entry(serverId, 'children:${docs.id}:name'), isNotNull);
  });

  test('children come from the cache when the server is unreachable', () async {
    final docs = h.server.seedFolder(admin, admin.rootId, 'Docs');
    h.server.seedFile(admin, docs.id, 'a.txt', [1]);
    final repo = c.read(nodesRepositoryProvider);
    await repo.children(docs.id);
    h.server.offline = true;
    final page = await repo.children(docs.id);
    expect((page.offline, page.savedAt), (true, h.server.now));
    expect(page.value.items.map((n) => n.name), ['a.txt']);
  });

  test('each file of a listing carries its SfmFile, also from the cache', () async {
    final docs = h.server.seedFolder(admin, admin.rootId, 'Docs');
    final a = h.server.seedFile(admin, docs.id, 'a.txt', [1]);
    final repo = c.read(nodesRepositoryProvider);
    final online = (await repo.children(docs.id)).value.items.single.file!;
    expect(online.contentUrl.toString(), startsWith('http://nas.local:8080/v1/files/${a.id}/content?t='));
    h.server.offline = true;
    final cached = await repo.children(docs.id);
    expect((cached.offline, cached.value.items.single.file!.name), (true, 'a.txt'));
  });

  test('with nothing saved, an unreachable server is an error', () async {
    h.server.offline = true;
    await expectLater(
      c.read(nodesRepositoryProvider).children(admin.rootId),
      throwsA(isA<SfmApiException>().having((e) => e.kind, 'kind', SfmErrorKind.network)),
    );
  });

  test('file metadata carries an absolute signed content URL', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    expect(file.contentUrl.toString(), startsWith('http://nas.local:8080/v1/files/${a.id}/content?t='));
  });

  test('localCopy downloads once and then reuses the cached file', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
    final repo = c.read(filesRepositoryProvider);
    final file = (await repo.file(a.id)).value;
    final first = await repo.localCopy(file);
    final second = await repo.localCopy(file);
    expect((first, File(first).readAsStringSync()), (second, 'hello'));
    expect(h.server.requests.where((r) => r.uri.path == '/v1/files/${a.id}/content'), hasLength(1));
  });

  test('an expired content URL is renewed once', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
    final repo = c.read(filesRepositoryProvider);
    final file = (await repo.file(a.id)).value;
    h.server.advance(const Duration(hours: 7));
    expect((await repo.previewText(file)).text, 'hello');
    expect(h.server.count('GET', '/v1/files/${a.id}'), 2);
  });

  test('previewText cuts at maxBytes and says so', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('0123456789'));
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    final preview = await c.read(filesRepositoryProvider).previewText(file, maxBytes: 4);
    expect((preview.text, preview.truncated), ('0123', true));
  });

  test('thumbnails are fetched once per version and size', () async {
    final p = h.server.seedFile(admin, admin.rootId, 'p.png', [1, 2], mime: 'image/png');
    final repo = c.read(filesRepositoryProvider);
    await repo.thumbnail(p.id, versionId: 'v1');
    await repo.thumbnail(p.id, versionId: 'v1');
    await repo.thumbnail(p.id, versionId: 'v1', size: 1024);
    expect(h.server.requests.where((r) => r.uri.path == '/v1/files/${p.id}/thumbnail'), hasLength(2));
  });

  test('setFileTags keeps the AI tags the user did not remove', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final tags = c.read(tagsRepositoryProvider);
    await tags.setFileTags(a.id, const [SfmTag(name: 'aluguel', source: SfmTagSource.user), SfmTag(name: 'reajuste', source: SfmTagSource.ai)]);
    final file = await tags.setFileTags(a.id, const [SfmTag(name: 'reajuste', source: SfmTagSource.ai), SfmTag(name: '2023', source: SfmTagSource.user)]);
    expect(file.tags, const [SfmTag(name: 'reajuste', source: SfmTagSource.ai), SfmTag(name: '2023', source: SfmTagSource.user)]);
  });
}
```

Imports omitidos: `dart:convert`, `dart:io`, `package:flutter_riverpod/flutter_riverpod.dart`, `package:flutter_test/flutter_test.dart`, `package:sfm_api/sfm_api.dart`, `package:sfm_api/testing.dart`, `package:sfm_core/providers.dart`, `package:sfm_core/sfm_core.dart`, `support.dart`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_core && flutter test test/repositories_test.dart`
Expected: FAIL de compilação (`nodesRepositoryProvider` não existe).

- [ ] **Step 3: Implement the repositories and their providers**

Conforme a interface.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd apps/shared/sfm_core && flutter test`
Expected: PASS (`repositories_test.dart` com 10 testes).

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add node, file and tag repositories with an offline fallback"
```

---

### Task 12: Gerenciador de transferências

**Files:**
- Create: `apps/shared/sfm_core/lib/src/transfers/transfer.dart`, `folder_plan.dart`, `transfer_manager.dart`
- Modify: `apps/shared/sfm_core/lib/providers.dart`, `apps/shared/sfm_core/lib/sfm_core.dart`, `apps/shared/sfm_core/test/support.dart` (acrescenta a função `until` da Task 7, igual)
- Test: `apps/shared/sfm_core/test/transfer_manager_test.dart`

**Interfaces:**
- Consumes: `TusUploader`, `TusUpload`, `FilesEndpoints.downloadTo` (Tasks 5 e 6); `PlatformServices`, `BackgroundTransfers`, `PickedFile`, `PickedFolder`, `UploadTask`, `DownloadTask`, `TransferUpdate`, `TransferState`, `FakePlatformServices` (Task 8); `LocalCache` (Task 9); `CoreHarness`, `signedIn`, `apiProvider`, `serverConnectionProvider` (Task 10); `NodesRepository` (Task 11).
- Produces:
  ```dart
  enum TransferKind { upload, download }
  enum TransferStatus { queued, running, paused, completed, failed, canceled }

  class Transfer {
    const Transfer({required this.id, required this.kind, required this.status, required this.name, required this.localPath,
        required this.bytesDone, required this.bytesTotal, required this.createdAt, this.parentId, this.fileId, this.versionId,
        this.uploadUrl, this.clientMTime, this.onConflict = 'version', this.attempts = 0, this.errorCode});
    final String id; final TransferKind kind; final TransferStatus status; final String name;
    final String localPath; // source of an upload, destination of a download
    final int bytesDone; final int bytesTotal; final DateTime createdAt;
    final String? parentId; // upload target folder
    final String? fileId; final String? versionId; // the file an upload created, or the one being downloaded
    final Uri? uploadUrl; // the tus URL once created: the upload's credential
    final DateTime? clientMTime; final String onConflict; final int attempts; final String? errorCode;
    Map<String, Object?> toJson();
    factory Transfer.fromJson(Map<String, Object?> json);
    Transfer copyWith({...});
  }

  /// Folders of a picked folder in creation order (the folder itself first, as ""), then its files.
  class FolderPlan {
    const FolderPlan(this.folders, this.files);
    final List<String> folders; // relative paths: "", "2023", "2023/Q1", ...
    final List<PickedFolderEntry> files;
  }
  FolderPlan planFolderUpload(PickedFolder folder);

  class TransferManager {
    TransferManager({required SfmApi api, required LocalCache cache, required String serverId, required PlatformServices platform,
        DateTime Function()? now, int parallelUploads = 2, int parallelDownloads = 2, int chunkSize = TusUploader.defaultChunkSize,
        List<Duration> retryDelays = const [Duration(seconds: 2), Duration(seconds: 4), Duration(seconds: 8), Duration(seconds: 16), Duration(seconds: 32)]});
    /// The current list on every change; a new listener gets the latest list first.
    Stream<List<Transfer>> get transfers;
    List<Transfer> get current;
    /// Loads saved transfers; continues unfinished uploads from the offset the server reports
    /// (paused ones stay paused); listens to platform background updates.
    Future<void> start();
    Future<List<String>> uploadFiles(List<PickedFile> files, {required String parentId, String onConflict = 'version'});
    /// Recreates the folder tree under parentId (reusing folders that exist) and queues every file with its
    /// modification time as client_mtime and on_conflict version. Returns the transfer ids.
    Future<List<String>> uploadFolder(PickedFolder folder, {required String parentId});
    /// Downloads into the cache (destinationPath null) or to destinationPath (save as).
    Future<String> download(SfmFile file, {String? destinationPath});
    Future<void> pause(String id);
    Future<void> resume(String id);
    Future<void> cancel(String id); // an unfinished upload is also abandoned on the server
    Future<void> retry(String id);
    Future<void> clearFinished(); // drops completed and canceled ones
    Future<void> dispose();
  }

  // providers.dart gains: TransferManager for the current server, started on creation, disposed with it.
  final transferManagerProvider = Provider<TransferManager>(...);
  ```
  Regras:
  - Envio no app (`capabilities.backgroundTransfers` falso, como no Android do P08 e no desktop do P10): sem `uploadUrl`, cria o envio e grava a URL antes de mandar bytes; com ela, `status()` primeiro (404 `upload_not_found`: cria de novo do zero); depois `send` com `chunkSize`. Progresso no fluxo a cada pedaço.
  - Envio em segundo plano (`capabilities.backgroundTransfers` verdadeiro, P10): cria o envio (com o token), grava a URL e entrega `UploadTask(id, localPath, uploadUrl, size, offset, displayName)` a `platform.backgroundTransfers`; `updates` com o mesmo `taskId` viram status, bytes, `fileId` e `errorCode` da transferência. Download em segundo plano, do mesmo jeito, com `DownloadTask` e a URL assinada.
  - Falha transitória: nova tentativa depois de `retryDelays[attempts]`; avançar bytes zera a contagem; acabadas as esperas, `failed` com `upload_stalled` (ou `download_stalled`). Falha não transitória: `failed` com o código do servidor (`name_conflict`, `upload_too_large`, ...).
  - Pastas: `planFolderUpload` dá a ordem; cada pasta é criada com `createFolder`; um 409 `name_conflict` procura entre os filhos uma pasta com o mesmo nome (sem diferenciar maiúsculas) e a reusa; um arquivo com esse nome faz a pasta falhar com `name_conflict`. A API não tem data para pastas: estrutura e datas dos arquivos são preservadas, a data das pastas é a de criação no servidor (Pendências).
  - Toda mudança de status (e o progresso, no máximo a cada 2 s) é gravada no `LocalCache` como JSON; `pause` cancela o pedido em voo (`CancelToken`) ou chama `backgroundTransfers.cancel`.

- [ ] **Step 1: Write the failing test**

`apps/shared/sfm_core/test/transfer_manager_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  late CoreHarness h;
  late FakeAccount admin;
  late ProviderContainer c;
  late Directory src;
  setUp(() async {
    h = await CoreHarness.create();
    admin = h.server.seedAdmin();
    c = h.container();
    await signedIn(c);
    src = await Directory.systemTemp.createTemp('sfm-src');
  });
  tearDown(() async {
    await src.delete(recursive: true);
    await h.dispose();
  });

  List<int> bytes(int n) => List<int>.generate(n, (i) => i % 251);
  PickedFile picked(String relative, int size, DateTime modified) {
    final f = File('${src.path}/$relative')..createSync(recursive: true)..writeAsBytesSync(bytes(size));
    return PickedFile(path: f.path, name: relative.split('/').last, size: size, modified: modified);
  }

  Future<TransferManager> manager({int chunkSize = 16, List<Duration> retryDelays = const [Duration.zero, Duration.zero]}) async {
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    final m = TransferManager(api: c.read(apiProvider)!, cache: h.cache, serverId: serverId, platform: h.platform,
        now: () => h.server.now, chunkSize: chunkSize, retryDelays: retryDelays);
    addTearDown(m.dispose);
    await m.start();
    return m;
  }

  Future<Transfer> settled(TransferManager m, String id) => m.transfers
      .map((list) => list.firstWhere((t) => t.id == id))
      .firstWhere((t) => const {TransferStatus.completed, TransferStatus.failed, TransferStatus.paused}.contains(t.status));

  test('uploads a picked file with its modification time', () async {
    final m = await manager();
    final id = (await m.uploadFiles([picked('a.txt', 40, DateTime.utc(2023, 5, 1, 12))], parentId: admin.rootId)).single;
    final done = await settled(m, id);
    expect((done.status, done.bytesDone, done.bytesTotal), (TransferStatus.completed, 40, 40));
    expect(h.server.contentOf(done.fileId!), bytes(40));
    expect(h.server.nodeAt(admin, '/a.txt')!.clientMTime, DateTime.utc(2023, 5, 1, 12));
  });

  test('planFolderUpload lists folders before their files', () {
    final t = DateTime.utc(2024);
    final plan = planFolderUpload(PickedFolder(path: '/d/Docs', name: 'Docs', skipped: 0, entries: [
      PickedFolderEntry(relativePath: '2023', isDirectory: true, size: 0, modified: t),
      PickedFolderEntry(relativePath: '2023/contract.pdf', isDirectory: false, size: 5, modified: t),
      PickedFolderEntry(relativePath: '2023/Q1', isDirectory: true, size: 0, modified: t),
      PickedFolderEntry(relativePath: 'notes.txt', isDirectory: false, size: 3, modified: t),
    ]));
    expect(plan.folders, ['', '2023', '2023/Q1']);
    expect(plan.files.map((e) => e.relativePath), ['2023/contract.pdf', 'notes.txt']);
  });

  PickedFolder docsFolder() {
    picked('Docs/2023/contract.pdf', 5, DateTime.utc(2023, 5, 1));
    picked('Docs/notes.txt', 3, DateTime.utc(2024, 1, 2));
    return PickedFolder(path: '${src.path}/Docs', name: 'Docs', skipped: 0, entries: [
      PickedFolderEntry(relativePath: '2023', isDirectory: true, size: 0, modified: DateTime.utc(2023)),
      PickedFolderEntry(relativePath: '2023/contract.pdf', isDirectory: false, size: 5, modified: DateTime.utc(2023, 5, 1)),
      PickedFolderEntry(relativePath: 'notes.txt', isDirectory: false, size: 3, modified: DateTime.utc(2024, 1, 2)),
    ]);
  }

  test("uploadFolder recreates the tree and sends each file's modification time", () async {
    final m = await manager();
    final ids = await m.uploadFolder(docsFolder(), parentId: admin.rootId);
    for (final id in ids) {
      expect((await settled(m, id)).status, TransferStatus.completed);
    }
    expect(h.server.nodeAt(admin, '/Docs/2023/contract.pdf')!.clientMTime, DateTime.utc(2023, 5, 1));
    expect(h.server.nodeAt(admin, '/Docs/notes.txt')!.clientMTime, DateTime.utc(2024, 1, 2));
  });

  test('uploading the same folder again reuses the folders', () async {
    final m = await manager();
    for (var round = 0; round < 2; round++) {
      for (final id in await m.uploadFolder(docsFolder(), parentId: admin.rootId)) {
        expect((await settled(m, id)).status, TransferStatus.completed);
      }
    }
    final docs = await c.read(nodesRepositoryProvider).children(admin.rootId);
    expect(docs.value.items.map((n) => n.name), ['Docs']);
    expect(h.server.versionCountOf(h.server.nodeAt(admin, '/Docs/2023/contract.pdf')!.id), 2);
  });

  test('unfinished uploads resume at start from the server offset', () async {
    final api = c.read(apiProvider)!;
    final file = picked('big.bin', 40, DateTime.utc(2023));
    final created = await api.uploads.create(name: 'big.bin', length: 40, parentId: admin.rootId);
    h.server.failPatchAfter(16);
    await expectLater(api.uploads.send(created, file.path, chunkSize: 40), throwsA(isA<SfmApiException>()));
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    await h.cache.saveTransfer(serverId, 't1', jsonEncode(Transfer(id: 't1', kind: TransferKind.upload,
        status: TransferStatus.running, name: 'big.bin', localPath: file.path, bytesDone: 16, bytesTotal: 40,
        createdAt: h.server.now, parentId: admin.rootId, uploadUrl: created.url).toJson()));
    final m = await manager(chunkSize: 40);
    final done = await settled(m, 't1');
    expect(done.status, TransferStatus.completed);
    expect(h.server.contentOf(done.fileId!), bytes(40));
    expect(h.server.count('POST', '/v1/uploads'), 1);
    expect(h.server.requests.where((r) => r.method == 'PATCH').last.header('upload-offset'), '16');
  });

  test('a transient failure is retried; a refused upload fails with its code', () async {
    final m = await manager();
    h.server.failNext('POST', '/v1/uploads', FakeResponse.problem(503, 'unavailable'));
    final ok = (await m.uploadFiles([picked('b.txt', 4, DateTime.utc(2023))], parentId: admin.rootId)).single;
    expect((await settled(m, ok)).status, TransferStatus.completed);
    final refused = (await m.uploadFiles([picked('b.txt', 4, DateTime.utc(2023))], parentId: admin.rootId, onConflict: 'fail')).single;
    expect(((await settled(m, refused)).status, (await settled(m, refused)).errorCode), (TransferStatus.failed, 'name_conflict'));
  });

  test('an unreachable server stalls the upload after the retries', () async {
    final m = await manager();
    h.server.offline = true;
    final id = (await m.uploadFiles([picked('c.txt', 4, DateTime.utc(2023))], parentId: admin.rootId)).single;
    final failed = await settled(m, id);
    expect((failed.status, failed.errorCode, failed.attempts), (TransferStatus.failed, 'upload_stalled', 3));
  });

  test('pause keeps the server offset and resume continues from it', () async {
    final m = await manager();
    final id = (await m.uploadFiles([picked('d.bin', 64, DateTime.utc(2023))], parentId: admin.rootId)).single;
    await m.transfers.firstWhere((l) => l.single.bytesDone >= 16);
    await m.pause(id);
    expect((await settled(m, id)).status, TransferStatus.paused);
    await m.resume(id);
    final done = await m.transfers.map((l) => l.single).firstWhere((t) => t.status == TransferStatus.completed);
    expect(h.server.contentOf(done.fileId!), bytes(64));
    expect(h.server.count('POST', '/v1/uploads'), 1);
  });

  test('with background transfers the platform gets the upload URL, not the token', () async {
    h.platform.capabilities = const PlatformCapabilities(dragAndDrop: false, folderUpload: false, backgroundTransfers: true,
        shareIntake: true, revealInFileManager: false, saveAs: false);
    final m = await manager();
    final id = (await m.uploadFiles([picked('e.txt', 5, DateTime.utc(2023))], parentId: admin.rootId)).single;
    await until(() => h.platform.backgroundTransfers.uploads.isNotEmpty);
    final task = h.platform.backgroundTransfers.uploads.single;
    expect((task.id, task.size, task.offset, task.displayName), (id, 5, 0, 'e.txt'));
    expect(task.uploadUrl.toString(), startsWith('http://nas.local:8080/v1/uploads/'));
    expect(h.server.requests.where((r) => r.method == 'PATCH'), isEmpty);
    h.platform.backgroundTransfers.emit(TransferUpdate(taskId: id, state: TransferState.completed, bytesDone: 5, bytesTotal: 5, fileId: 'n1'));
    expect((await settled(m, id)).fileId, 'n1');
  });

  test('downloads go into the cache and count toward its limit', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    final m = await manager();
    final id = await m.download(file);
    expect((await settled(m, id)).status, TransferStatus.completed);
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    expect(File((await h.cache.downloadedPath(serverId, a.id, file.versionId))!).readAsStringSync(), 'hello');
    expect(await h.cache.downloadsSize(), 5);
  });
}
```

Imports omitidos: `dart:convert`, `dart:io`, `package:flutter_riverpod/flutter_riverpod.dart`, `package:flutter_test/flutter_test.dart`, `package:sfm_api/sfm_api.dart`, `package:sfm_api/testing.dart`, `package:sfm_core/platform.dart`, `package:sfm_core/providers.dart`, `package:sfm_core/sfm_core.dart`, `support.dart`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_core && flutter test test/transfer_manager_test.dart`
Expected: FAIL de compilação (`TransferManager`, `planFolderUpload` não existem).

- [ ] **Step 3: Implement `Transfer`, `planFolderUpload`, `TransferManager` and the provider**

Conforme a interface. O identificador de cada transferência é um UUID v4 (`Random.secure()`); `attempts` conta as tentativas seguidas sem avanço.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd apps/shared/sfm_core && flutter test`
Expected: PASS (`transfer_manager_test.dart` com 10 testes).

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add the transfer manager with resumable uploads, folders and retries"
```

---

### Task 13: Tokens, temas claro e escuro e larguras — a identidade visual proposta

**Files:**
- Create: `apps/shared/sfm_ui/lib/src/tokens.dart`, `theme.dart`, `type_scale.dart`, `breakpoints.dart`
- Create: `apps/shared/sfm_ui/lib/testing.dart`, `apps/shared/sfm_ui/lib/src/testing/tolerant_comparator.dart`, `reference_fonts.dart`
- Create: `apps/shared/sfm_ui/test/flutter_test_config.dart`
- Modify: `apps/shared/sfm_ui/lib/sfm_ui.dart`
- Test: `apps/shared/sfm_ui/test/theme_test.dart`

**Interfaces:**
- Consumes: material_ui (Task 1).
- Produces:
  - **A identidade visual é uma proposta**, para o dono reagir às imagens da Task 22: azul "Syvoray" `#3550DC` como semente do esquema Material 3 (variante tonal), violeta `#6A3DE8` reservado à IA (o P09 usa), verde e âmbar de estado, cantos amplos, tipografia um ponto acima da escala Material, movimento curto. Mudar a identidade é mudar os valores deste arquivo e regenerar as imagens.
  ```dart
  @immutable
  class SfmTokens extends ThemeExtension<SfmTokens> {
    const SfmTokens({required this.success, required this.onSuccess, required this.successContainer, required this.onSuccessContainer,
        required this.warning, required this.onWarning, required this.warningContainer, required this.onWarningContainer,
        required this.ai, required this.onAi, required this.aiContainer, required this.onAiContainer});
    final Color success, onSuccess, successContainer, onSuccessContainer;
    final Color warning, onWarning, warningContainer, onWarningContainer;
    final Color ai, onAi, aiContainer, onAiContainer;

    static const SfmTokens light = SfmTokens(
      success: Color(0xFF1E7B4E), onSuccess: Color(0xFFFFFFFF), successContainer: Color(0xFFC8F0D9), onSuccessContainer: Color(0xFF00391F),
      warning: Color(0xFF8A5100), onWarning: Color(0xFFFFFFFF), warningContainer: Color(0xFFFFDDB4), onWarningContainer: Color(0xFF2C1600),
      ai: Color(0xFF6A3DE8), onAi: Color(0xFFFFFFFF), aiContainer: Color(0xFFE8DDFF), onAiContainer: Color(0xFF22005D),
    );
    static const SfmTokens dark = SfmTokens(
      success: Color(0xFF7FD8A6), onSuccess: Color(0xFF00391F), successContainer: Color(0xFF005231), onSuccessContainer: Color(0xFFC8F0D9),
      warning: Color(0xFFFFB95C), onWarning: Color(0xFF4A2800), warningContainer: Color(0xFF6A3C00), onWarningContainer: Color(0xFFFFDDB4),
      ai: Color(0xFFCDBDFF), onAi: Color(0xFF3B0E9C), aiContainer: Color(0xFF5225C9), onAiContainer: Color(0xFFE8DDFF),
    );

    // Spacing, in multiples of 4.
    static const double space1 = 4, space2 = 8, space3 = 12, space4 = 16, space5 = 20, space6 = 24, space8 = 32,
        space10 = 40, space12 = 48, space16 = 64;
    // Wide corners.
    static const double radiusSmall = 8, radiusMedium = 12, radiusLarge = 16, radiusExtraLarge = 24, radiusDialog = 28;
    // Discreet motion.
    static const Duration motionShort = Duration(milliseconds: 120);
    static const Duration motionMedium = Duration(milliseconds: 220);
    static const Duration motionLong = Duration(milliseconds: 320);
    static const Curve motionCurve = Curves.easeOutCubic;

    static SfmTokens of(BuildContext context); // Theme.of(context).extension<SfmTokens>()!
    @override SfmTokens copyWith({...});
    @override SfmTokens lerp(SfmTokens? other, double t); // Color.lerp field by field
    // == and hashCode over the twelve colors (the tests compare tokens by value).
  }

  abstract final class SfmTheme {
    static const Color seed = Color(0xFF3550DC);
    static ThemeData light(); // Material 3, ColorScheme.fromSeed(seedColor: seed), SfmTypeScale, SfmTokens.light
    static ThemeData dark();
  }

  /// One step above the Material 3 scale for reading comfort; weights 600 for titles and labels.
  abstract final class SfmTypeScale {
    static TextTheme of(ColorScheme scheme);
  }

  enum SfmLayout { compact, medium, expanded }

  abstract final class SfmBreakpoints {
    static const double medium = 600; // navigation rail from here
    static const double expanded = 1200; // labelled sidebar from here
    static const double listDetail = 900; // list and detail side by side from here
    static SfmLayout layoutFor(double width);
    static bool showsListAndDetail(double width);
  }
  ```
  Escala (tamanho/altura de linha em px, peso): `displayLarge` 57/64 400, `displayMedium` 45/52 400, `displaySmall` 36/44 400, `headlineLarge` 32/40 600, `headlineMedium` 28/36 600, `headlineSmall` 24/32 600, `titleLarge` 22/28 600, `titleMedium` 18/24 600, `titleSmall` 15/20 600, `bodyLarge` 17/26 400, `bodyMedium` 15/22 400, `bodySmall` 13/18 400, `labelLarge` 15/20 600, `labelMedium` 13/18 600, `labelSmall` 12/16 600. Sem família própria: cada sistema usa a sua fonte (nenhuma fonte entra no pacote).
  Formas no tema: `CardThemeData` com raio 16 e elevação 0; `DialogThemeData` com raio 28; `InputDecorationTheme` preenchido, raio 12, sem borda; `ChipThemeData` com `StadiumBorder`; `NavigationBarThemeData` e `NavigationRailThemeData` com indicador em `StadiumBorder`.
  - `package:sfm_ui/testing.dart` (usado também pelos testes do `sfm_app`):
  ```dart
  /// LocalFileComparator that accepts up to [tolerance] of differing pixels, for antialiasing noise between machines.
  class TolerantGoldenComparator extends LocalFileComparator {
    TolerantGoldenComparator(super.testFile, {this.tolerance = 0.005});
    final double tolerance;
  }
  /// Roboto (regular, medium, bold) and MaterialIcons from the SDK's material_fonts cache, for reference images.
  Future<void> loadReferenceFonts();
  Directory referenceFontsDirectory(); // $FLUTTER_ROOT/bin/cache/artifacts/material_fonts
  ```
  `test/flutter_test_config.dart` troca o comparador de cada arquivo de teste por um `TolerantGoldenComparator` com o mesmo diretório (o bootstrap do `flutter test` 3.50.1 instala um `LocalFileComparator(testUrl)` antes de chamar `testExecutable`).

- [ ] **Step 1: Write the failing test**

`apps/shared/sfm_ui/test/theme_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

double contrast(Color a, Color b) {
  final la = a.computeLuminance(), lb = b.computeLuminance();
  return (math.max(la, lb) + 0.05) / (math.min(la, lb) + 0.05);
}

void main() {
  test('both themes are Material 3 from the brand seed and carry the tokens', () {
    for (final (theme, brightness, tokens) in [
      (SfmTheme.light(), Brightness.light, SfmTokens.light),
      (SfmTheme.dark(), Brightness.dark, SfmTokens.dark),
    ]) {
      expect(theme.useMaterial3, isTrue);
      expect(theme.colorScheme.brightness, brightness);
      expect(theme.colorScheme.primary, ColorScheme.fromSeed(seedColor: SfmTheme.seed, brightness: brightness).primary);
      expect(theme.extension<SfmTokens>(), tokens);
    }
  });

  test('the type scale is one step above Material', () {
    final text = SfmTheme.light().textTheme;
    expect([text.bodyLarge!.fontSize, text.bodyMedium!.fontSize, text.bodySmall!.fontSize, text.titleMedium!.fontSize, text.labelLarge!.fontSize],
        [17, 15, 13, 18, 15]);
    expect(text.bodyLarge!.height, closeTo(26 / 17, 0.001));
    expect(text.titleLarge!.fontWeight, FontWeight.w600);
  });

  test('text on every color pair keeps a 4.5:1 contrast', () {
    for (final theme in [SfmTheme.light(), SfmTheme.dark()]) {
      final s = theme.colorScheme;
      final t = theme.extension<SfmTokens>()!;
      for (final (fg, bg) in [
        (s.onSurface, s.surface), (s.onPrimary, s.primary), (s.onPrimaryContainer, s.primaryContainer),
        (t.onSuccess, t.success), (t.onSuccessContainer, t.successContainer), (t.onWarning, t.warning),
        (t.onWarningContainer, t.warningContainer), (t.onAi, t.ai), (t.onAiContainer, t.aiContainer),
      ]) {
        expect(contrast(fg, bg), greaterThanOrEqualTo(4.5), reason: '$fg on $bg (${s.brightness})');
      }
    }
  });

  test('spacing is in multiples of 4 and corners are wide', () {
    const spaces = [SfmTokens.space1, SfmTokens.space2, SfmTokens.space3, SfmTokens.space4, SfmTokens.space5,
      SfmTokens.space6, SfmTokens.space8, SfmTokens.space10, SfmTokens.space12, SfmTokens.space16];
    expect(spaces.every((s) => s % 4 == 0), isTrue);
    final card = SfmTheme.light().cardTheme.shape! as RoundedRectangleBorder;
    expect(card.borderRadius, BorderRadius.circular(16));
  });

  test('widths choose the navigation and the list-detail split', () {
    expect([599.0, 600.0, 1199.0, 1200.0].map(SfmBreakpoints.layoutFor),
        [SfmLayout.compact, SfmLayout.medium, SfmLayout.medium, SfmLayout.expanded]);
    expect((SfmBreakpoints.showsListAndDetail(899), SfmBreakpoints.showsListAndDetail(900)), (false, true));
  });

  test('tokens interpolate between themes', () {
    expect(SfmTokens.light.lerp(SfmTokens.dark, 1), SfmTokens.dark);
    expect(SfmTokens.light.lerp(SfmTokens.dark, 0).ai, SfmTokens.light.ai);
  });

  test('reference fonts load from the SDK', () async {
    expect(File('${referenceFontsDirectory().path}/Roboto-Regular.ttf').existsSync(), isTrue);
    await loadReferenceFonts();
  });
}
```

Imports omitidos: `dart:io`, `dart:math` (como `math`), `package:flutter_test/flutter_test.dart`, `package:material_ui/material_ui.dart`, `package:sfm_ui/sfm_ui.dart`, `package:sfm_ui/testing.dart`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_ui && flutter test test/theme_test.dart`
Expected: FAIL de compilação (`SfmTheme`, `SfmTokens` não existem).

- [ ] **Step 3: Implement tokens, theme, type scale, breakpoints and the test helpers**

Conforme as interfaces. `referenceFontsDirectory` lê `FLUTTER_ROOT` do ambiente; sem ele, sobe três diretórios a partir de `Platform.resolvedExecutable` (o `flutter_tester` mora em `bin/cache/artifacts/engine/<host>/`). `test/flutter_test_config.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_ui/testing.dart';

Future<void> testExecutable(FutureOr<void> Function() testMain) async {
  final current = goldenFileComparator;
  if (current is LocalFileComparator) {
    goldenFileComparator = TolerantGoldenComparator(current.basedir.resolve('flutter_test_config.dart'));
  }
  await testMain();
}
```

`compare` do comparador: `GoldenFileComparator.compareLists(imageBytes, await getGoldenBytes(golden))`; passa se `result.passed || result.diffPercent <= tolerance`; senão lança `FlutterError(await generateFailureOutput(result, golden, basedir))`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd apps/shared/sfm_ui && flutter test test/theme_test.dart`
Expected: PASS, 7 testes (anote as linhas 9 e 10 de "A verificar no início").

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add the design tokens, light and dark themes and breakpoints"
```

---

### Task 14: Componentes do sistema de design e a galeria

**Files:**
- Create: `apps/shared/sfm_ui/lib/src/components/adaptive_scaffold.dart`, `breadcrumbs.dart`, `file_tile.dart`, `file_row.dart`, `thumbnail.dart`, `chip.dart`, `status_badge.dart`, `search_field.dart`, `banner.dart`, `empty_state.dart`, `error_view.dart`, `command_palette.dart`, `tone.dart`
- Create: `apps/shared/sfm_ui/lib/gallery.dart`, `apps/shared/sfm_ui/lib/src/gallery.dart`
- Modify: `apps/shared/sfm_ui/lib/sfm_ui.dart`
- Test: `apps/shared/sfm_ui/test/components_test.dart`, `apps/shared/sfm_ui/test/gallery_golden_test.dart`
- Create (gerado pelo teste): `apps/shared/sfm_ui/test/goldens/gallery_light.png`, `gallery_dark.png`

**Interfaces:**
- Consumes: `SfmTokens`, `SfmTheme`, `SfmBreakpoints` (Task 13).
- Produces (contrato §6.3; nenhum componente tem texto próprio: tudo chega por parâmetro):
  ```dart
  enum SfmTone { neutral, info, success, warning, danger, ai }
  /// Background and foreground of a tone: surfaceContainerHighest/onSurfaceVariant, primaryContainer/onPrimaryContainer,
  /// the success, warning and ai containers of SfmTokens, and errorContainer/onErrorContainer.
  (Color background, Color foreground) toneColors(BuildContext context, SfmTone tone);

  class SfmDestination {
    const SfmDestination({required this.icon, required this.selectedIcon, required this.label});
    final IconData icon; final IconData selectedIcon; final String label;
  }

  /// NavigationBar below 600 px, NavigationRail from 600, a labelled sidebar (Key('sfm.sidebar')) from 1200.
  /// [status] widgets go to the app bar (compact), the rail's trailing area (medium) or the sidebar's foot (expanded).
  class SfmAdaptiveScaffold extends StatelessWidget {
    const SfmAdaptiveScaffold({super.key, required this.destinations, required this.selectedIndex, required this.onDestinationSelected,
        required this.body, this.title, this.actions = const [], this.status = const [], this.floatingActionButton});
  }

  class SfmCrumb { const SfmCrumb({required this.id, required this.label}); final String id; final String label; }
  /// With more than maxVisible items: the first, a "more" button (Key('sfm.breadcrumbs.more')) whose menu lists the
  /// hidden ones, and the last maxVisible - 2. Every crumb but the last can be tapped and is a drop target via [onDropOn].
  class SfmBreadcrumbs extends StatelessWidget {
    const SfmBreadcrumbs({super.key, required this.items, required this.onSelected, this.maxVisible = 4, this.dropTargetBuilder});
    final Widget Function(SfmCrumb crumb, Widget child)? dropTargetBuilder;
  }

  class SfmThumbnail extends StatelessWidget {
    const SfmThumbnail({super.key, this.image, required this.icon, this.size = 48, this.semanticLabel});
    final ImageProvider? image; // the icon shows while it loads and when it fails
  }

  /// Grid cell. Selected: a check badge and the primary container color; semantics selected.
  class SfmFileTile extends StatelessWidget {
    const SfmFileTile({super.key, required this.title, this.subtitle, required this.thumbnail, this.badges = const [],
        this.selected = false, this.onTap, this.onLongPress, this.onSecondaryTapDown});
    final void Function(TapDownDetails details)? onSecondaryTapDown; // right click: context menu at the pointer
  }

  /// List row with the same states as SfmFileTile and an optional trailing (size, date, menu).
  class SfmFileRow extends StatelessWidget {
    const SfmFileRow({super.key, required this.title, this.subtitle, required this.leading, this.badges = const [], this.trailing,
        this.selected = false, this.onTap, this.onLongPress, this.onSecondaryTapDown});
  }

  class SfmChip extends StatelessWidget {
    const SfmChip({super.key, required this.label, this.icon, this.tone = SfmTone.neutral, this.selected = false,
        this.onPressed, this.onDeleted, this.deleteTooltip});
  }

  class SfmStatusBadge extends StatelessWidget {
    const SfmStatusBadge({super.key, required this.label, this.tone = SfmTone.neutral, this.icon, this.busy = false});
  }

  /// Submits the trimmed text; a blank submission does nothing.
  class SfmSearchField extends StatefulWidget {
    const SfmSearchField({super.key, required this.hintText, this.onSubmitted, this.onChanged, this.controller, this.autofocus = false});
  }

  class SfmBanner extends StatelessWidget {
    const SfmBanner({super.key, required this.message, this.tone = SfmTone.info, this.icon, this.actions = const []});
  }

  class SfmEmptyState extends StatelessWidget {
    const SfmEmptyState({super.key, required this.icon, required this.title, this.message, this.action});
  }

  /// The retry button appears only with both onRetry and retryLabel.
  class SfmErrorView extends StatelessWidget {
    const SfmErrorView({super.key, required this.title, this.message, this.onRetry, this.retryLabel});
  }

  class SfmCommand {
    const SfmCommand({required this.id, required this.label, required this.icon, this.shortcutLabel, required this.onSelected});
    final String id; final String label; final IconData icon; final String? shortcutLabel; final VoidCallback onSelected;
  }

  abstract final class SfmCommandPalette {
    /// A dialog with a filter field and the commands whose label contains the text (ignoring case and accents).
    /// Enter runs the highlighted command (the first by default); arrows move the highlight; Escape closes.
    static Future<void> show(BuildContext context, {required List<SfmCommand> commands, required String hintText, required String emptyText});
  }
  ```
  ```dart
  // package:sfm_ui/gallery.dart
  /// Every component in both themes, for the owner to react to the visual identity. Its sample text is demo data,
  /// not interface text, so it does not go through the app's ARB files.
  class SfmGallery extends StatelessWidget { const SfmGallery({super.key}); }
  class SfmGalleryApp extends StatelessWidget { const SfmGalleryApp({super.key}); } // MaterialApp with a light/dark switch
  ```

- [ ] **Step 1: Write the failing tests**

`apps/shared/sfm_ui/test/components_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

Future<void> pumpIn(WidgetTester tester, Widget child, {Size size = const Size(390, 844), ThemeData? theme}) async {
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(MaterialApp(theme: theme ?? SfmTheme.light(), home: Scaffold(body: child)));
}

const destinations = [
  SfmDestination(icon: Icons.home_outlined, selectedIcon: Icons.home, label: 'Home'),
  SfmDestination(icon: Icons.folder_outlined, selectedIcon: Icons.folder, label: 'Files'),
];

void main() {
  testWidgets('the scaffold adapts its navigation to the width', (tester) async {
    int? tapped;
    Widget scaffold() => SfmAdaptiveScaffold(destinations: destinations, selectedIndex: 0, onDestinationSelected: (i) => tapped = i,
        body: const Text('body'), title: 'SFM', status: const [Text('status')]);
    for (final (width, finder) in [(390.0, find.byType(NavigationBar)), (800.0, find.byType(NavigationRail)), (1300.0, find.byKey(const Key('sfm.sidebar')))]) {
      tester.view.physicalSize = Size(width, 900);
      tester.view.devicePixelRatio = 1;
      await tester.pumpWidget(MaterialApp(theme: SfmTheme.light(), home: scaffold()));
      expect(finder, findsOneWidget, reason: '$width');
      expect(find.text('status'), findsOneWidget, reason: '$width');
    }
    await tester.tap(find.text('Files'));
    expect(tapped, 1);
    tester.view.reset();
  });

  testWidgets('breadcrumbs collapse the middle into a menu', (tester) async {
    String? selected;
    await pumpIn(tester, SfmBreadcrumbs(
      items: [for (final l in ['A', 'B', 'C', 'D', 'E', 'F']) SfmCrumb(id: l.toLowerCase(), label: l)],
      onSelected: (id) => selected = id,
    ));
    expect(['A', 'E', 'F'].map(find.text), everyElement(findsOneWidget));
    expect(find.text('C'), findsNothing);
    await tester.tap(find.byKey(const Key('sfm.breadcrumbs.more')));
    await tester.pumpAndSettle();
    expect(['B', 'C', 'D'].map(find.text), everyElement(findsOneWidget));
    await tester.tap(find.text('C'));
    await tester.pumpAndSettle();
    expect(selected, 'c');
  });

  testWidgets('file tiles and rows show selection, badges and both kinds of press', (tester) async {
    var longPressed = false;
    Offset? secondary;
    await pumpIn(tester, Column(children: [
      SizedBox(width: 160, height: 200, child: SfmFileTile(title: 'contrato.pdf', subtitle: 'Legal', selected: true,
          thumbnail: const SfmThumbnail(icon: Icons.picture_as_pdf), badges: const [SfmStatusBadge(label: 'Processing')])),
      SfmFileRow(title: 'notes.txt', leading: const SfmThumbnail(icon: Icons.description), onLongPress: () => longPressed = true,
          onSecondaryTapDown: (d) => secondary = d.globalPosition),
    ]));
    expect(find.byIcon(Icons.check_circle), findsOneWidget);
    expect(find.text('Processing'), findsOneWidget);
    await tester.longPress(find.text('notes.txt'));
    expect(longPressed, isTrue);
    await tester.tap(find.text('notes.txt'), buttons: kSecondaryMouseButton);
    expect(secondary, isNotNull);
  });

  testWidgets('a thumbnail falls back to its icon', (tester) async {
    await pumpIn(tester, const SfmThumbnail(icon: Icons.image));
    expect(find.byIcon(Icons.image), findsOneWidget);
    await pumpIn(tester, SfmThumbnail(icon: Icons.image, image: MemoryImage(Uint8List.fromList(onePixelPng))));
    expect(find.byType(Image), findsOneWidget);
  });

  testWidgets('chips, badges and banners take their colors from the tone', (tester) async {
    var deleted = false;
    await pumpIn(tester, Column(children: [
      SfmChip(label: 'reajuste', icon: Icons.auto_awesome, tone: SfmTone.ai, onDeleted: () => deleted = true, deleteTooltip: 'Remove'),
      const SfmStatusBadge(label: 'Processing', busy: true),
      const SfmBanner(message: 'Not encrypted', tone: SfmTone.warning, icon: Icons.lock_open),
    ]));
    final context = tester.element(find.text('reajuste'));
    expect(toneColors(context, SfmTone.ai), (SfmTokens.light.aiContainer, SfmTokens.light.onAiContainer));
    final banner = tester.widget<Material>(find.ancestor(of: find.text('Not encrypted'), matching: find.byType(Material)).first);
    expect(banner.color, SfmTokens.light.warningContainer);
    expect(find.byType(CircularProgressIndicator), findsOneWidget);
    await tester.tap(find.byTooltip('Remove'));
    expect(deleted, isTrue);
  });

  testWidgets('the search field submits trimmed text and ignores blanks', (tester) async {
    final submitted = <String>[];
    await pumpIn(tester, SfmSearchField(hintText: 'Search or ask…', onSubmitted: submitted.add));
    await tester.enterText(find.byType(TextField), '   ');
    await tester.testTextInput.receiveAction(TextInputAction.search);
    await tester.enterText(find.byType(TextField), '  reajuste 2023 ');
    await tester.testTextInput.receiveAction(TextInputAction.search);
    expect(submitted, ['reajuste 2023']);
  });

  testWidgets('empty state and error view show what they are given', (tester) async {
    var retried = false;
    await pumpIn(tester, Column(children: [
      const SfmEmptyState(icon: Icons.folder_open, title: 'Empty', message: 'Nothing here'),
      SfmErrorView(title: 'Failed', onRetry: () => retried = true, retryLabel: 'Try again'),
    ]));
    expect(['Empty', 'Nothing here', 'Failed'].map(find.text), everyElement(findsOneWidget));
    await tester.tap(find.text('Try again'));
    expect(retried, isTrue);
  });

  testWidgets('the command palette filters, runs with Enter and closes with Escape', (tester) async {
    final ran = <String>[];
    final commands = [
      for (final (id, label) in [('home', 'Home'), ('trash', 'Trash'), ('transfers', 'Transfers')])
        SfmCommand(id: id, label: label, icon: Icons.circle, onSelected: () => ran.add(id)),
    ];
    await pumpIn(tester, Builder(builder: (context) => TextButton(
      onPressed: () => SfmCommandPalette.show(context, commands: commands, hintText: 'Type a command', emptyText: 'No command'),
      child: const Text('open'),
    )));
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'TRA');
    await tester.pump();
    expect(find.text('Trash'), findsOneWidget);
    expect(find.text('Transfers'), findsOneWidget);
    expect(find.text('Home'), findsNothing);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(ran, ['trash']);
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(find.byType(TextField), findsNothing);
  });
}

/// A valid 1×1 PNG (one pixel of the brand blue), 70 bytes.
const onePixelPng = <int>[
  0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01,
  0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4, 0x89, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x44, 0x41,
  0x54, 0x78, 0xDA, 0x63, 0x30, 0x0D, 0xB8, 0xF3, 0x1F, 0x00, 0x04, 0x80, 0x02, 0x61, 0x80, 0xD0, 0x4B, 0x4B, 0x00, 0x00,
  0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE, 0x42, 0x60, 0x82,
];
```

`apps/shared/sfm_ui/test/gallery_golden_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  for (final (name, theme) in [('light', SfmTheme.light()), ('dark', SfmTheme.dark())]) {
    testWidgets('gallery in the $name theme', (tester) async {
      tester.view.physicalSize = const Size(1200, 2200);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(MaterialApp(debugShowCheckedModeBanner: false, theme: theme, home: const SfmGallery()));
      await tester.pump(); // the busy badge spins forever, so pumpAndSettle would never return
      await expectLater(find.byType(SfmGallery), matchesGoldenFile('goldens/gallery_$name.png'));
    });
  }
}
```

Imports omitidos: `dart:typed_data`, `package:flutter/gestures.dart` (para `kSecondaryMouseButton`), `package:flutter/services.dart`, `package:flutter_test/flutter_test.dart`, `package:material_ui/material_ui.dart`, `package:sfm_ui/gallery.dart`, `package:sfm_ui/sfm_ui.dart`.

Os mesmos 70 bytes (`iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mMwDbjzHwAEgAJhgNBLSwAAAABJRU5ErkJggg==` em base64) são a miniatura que o servidor falso devolve (`onePixelPng` de `package:sfm_api/testing.dart`, Task 5); o `sfm_ui` não depende do `sfm_api` e por isso guarda a sua cópia.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd apps/shared/sfm_ui && flutter test test/components_test.dart`
Expected: FAIL de compilação (`SfmAdaptiveScaffold` e os demais não existem).

- [ ] **Step 3: Implement the components and the gallery**

Conforme a interface. A paleta de comandos normaliza o texto com uma tabela de acentos do português e do inglês (`á à â ã ä é ê í ó ô õ ú ü ç` e maiúsculas) antes de comparar, sem pacote novo. A galeria mostra: o scaffold nas três larguras (em caixas de 390, 800 e 1300 px de largura, lado a lado e reduzidas), os componentes em cada tom e estado, e uma lista de arquivos de exemplo (`contrato-aluguel.pdf`, `reuniao-12-11.m4a`, `vistoria.mp4`) com miniaturas de ícone.

- [ ] **Step 4: Run tests to verify they pass and write the goldens**

Run: `cd apps/shared/sfm_ui && flutter test test/components_test.dart && flutter test --update-goldens test/gallery_golden_test.dart && flutter test`
Expected: PASS (`components_test.dart` com 8 testes; o segundo comando grava `test/goldens/gallery_light.png` e `gallery_dark.png`; o terceiro compara e passa). Abra as duas imagens e confira que nada está cortado nem sobreposto.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add the design system components, gallery and goldens"
```

---

### Task 15: `runSfm`, rotas, traduções, pontos de extensão e a casca adaptativa

**Files:**
- Create: `apps/shared/sfm_app/l10n.yaml`, `apps/shared/sfm_app/lib/l10n/app_en.arb`, `apps/shared/sfm_app/lib/l10n/app_pt.arb`
- Create (gerado): `apps/shared/sfm_app/lib/src/l10n/sfm_localizations.dart`, `sfm_localizations_en.dart`, `sfm_localizations_pt.dart`
- Create: `apps/shared/sfm_app/lib/extension_points.dart`, `lib/src/app.dart`, `lib/src/router.dart`, `lib/src/formatting.dart`
- Create: `apps/shared/sfm_app/lib/src/shell/app_shell.dart`, `status_area.dart`, `commands.dart`, `search_unavailable.dart`
- Create: `apps/shared/sfm_app/lib/src/widgets/file_badges.dart`
- Create (esqueletos que as Tasks 16 a 20 preenchem; cada um é um `ConsumerWidget` com um `Scaffold` e o título da tela): `lib/src/screens/connect/connect_screen.dart`, `setup/setup_screen.dart`, `login/login_screen.dart`, `home/home_screen.dart`, `browse/browse_screen.dart`, `file/file_detail_screen.dart`, `file/tabs.dart` (`PreviewTab`, `DetailsTab`, `VersionsTab`), `favorites/favorites_screen.dart`, `trash/trash_screen.dart`, `transfers/transfers_screen.dart`, `settings/settings_screen.dart`, `admin/users_screen.dart`
- Modify: `apps/shared/sfm_app/lib/sfm_app.dart`, `Makefile` (alvo `apps-generate`)
- Test: `apps/shared/sfm_app/test/support/harness.dart`, `test/l10n_test.dart`, `test/router_test.dart`, `test/shell_test.dart`, `test/formatting_test.dart`

**Interfaces:**
- Consumes: os provedores de `sfm_core` (Tasks 10 a 12); `SfmTheme`, os componentes e `SfmCommandPalette` (Tasks 13 e 14); `FakePlatformServices`, `MemoryLocalCache` (Tasks 8 e 9); `SfmFakeServer` (Tasks 3 a 7).
- Produces:
  ```dart
  // package:sfm_app/sfm_app.dart (contract §6.2)
  /// Initialises the binding before touching services (the platform constructors touch no channel), opens the
  /// local cache and runs the app.
  Future<void> runSfm(PlatformServices services);
  /// The whole app; tests pump it inside a ProviderScope with their overrides.
  class SfmApp extends ConsumerWidget { const SfmApp({super.key}); }
  ```
  ```dart
  // package:sfm_app/extension_points.dart — exactly the contract §6.2 block, with these P08 defaults:
  //   fileDetailTabsProvider: preview, details, versions (PreviewTab, DetailsTab, VersionsTab)
  //   fileBadgeBuildersProvider: [pipelineBadge]
  //   shellStatusBuildersProvider: [the not-encrypted indicator, the offline indicator]
  //   adminSectionsProvider: [AdminSection(route: '/admin/users', label: <adminUsersTitle>, icon: Icons.group_outlined)]
  //   searchSubmitHandlerProvider: shows SearchUnavailableDialog (a full-screen dialog; P09 replaces it with /search)
  ```
  ```dart
  // lib/src/router.dart
  final routerProvider = Provider<GoRouter>(...); // refreshListenable follows sessionControllerProvider

  /// Where the session sends a location; null keeps it. No value yet: null (the app shows a splash).
  /// NoServer -> /connect; NeedsSetup -> /setup (or /connect); SignedOut -> /login (or /connect);
  /// SignedIn at /connect (without ?add=1), /setup or /login -> /home; SignedIn non-admin at /admin/... -> /home;
  /// an error -> /connect.
  String? redirectFor(AsyncValue<SessionState> session, Uri location);

  /// The query of /file/:nodeId: tab, page (PDF, 1-based) and t (media position in milliseconds).
  class FileRouteArgs {
    const FileRouteArgs({required this.nodeId, this.tab, this.page, this.position});
    final String nodeId; final String? tab; final int? page; final Duration? position;
    factory FileRouteArgs.fromUri(String nodeId, Uri uri); // values that are not positive integers are ignored
    String toLocation(); // /file/<id>?tab=...&page=...&t=...
    static FileRouteArgs? of(BuildContext context); // set by the file detail screen for its tabs
  }

  // lib/src/formatting.dart
  String formatBytes(int bytes, String locale); // 1024-based, one decimal from KB up: 1536 -> "1.5 KB" (en), "1,5 KB" (pt)
  String formatDateTime(DateTime time, String locale); // DateFormat.yMMMd(locale).add_Hm(), local time

  // lib/src/widgets/file_badges.dart
  /// processing -> SfmStatusBadge(icon: Icons.hourglass_top, tone: info), a still icon: a busy spinner in a list never
  /// lets pumpAndSettle finish; partial -> SfmStatusBadge(warning); ready, unknown or none -> null.
  /// P09 replaces it in fileBadgeBuildersProvider with its richer pipeline badge (P09, Task 10).
  Widget? pipelineBadge(BuildContext context, SfmFile file);
  ```
  Rotas (go_router): `/connect`, `/setup`, `/login` fora da casca; dentro de um `StatefulShellRoute.indexedStack` (`AppShell`), um ramo por destino: `/home`; `/browse/:nodeId` e `/file/:nodeId` (o mesmo ramo, Arquivos); `/favorites`; `/trash`; `/transfers`; `/settings`; `/admin/users` (o P09 acrescenta as suas rotas `/admin/*` a este ramo). `/browse/root` abre a raiz do espaço pessoal.
  Casca: abaixo de 600 px, barra inferior com Início, Arquivos, Envios e Ajustes (Favoritos e Lixeira ficam no menu da tela Arquivos, e Administração na tela Ajustes); de 600 px em diante, Início, Arquivos, Favoritos, Lixeira, Envios, Ajustes e, para admins, Administração. A área de status mostra os `shellStatusBuildersProvider`. `Ctrl+K` (e `⌘K`) abre a paleta com os destinos visíveis e "Sair".
  `SfmApp`: `MaterialApp.router` com `onGenerateTitle` (`appTitle`), `SfmTheme.light()` e `.dark()`, `themeMode` e `locale` de `settingsControllerProvider` (`null` segue o sistema), `supportedLocales` de `SfmLocalizations`, e `localizationsDelegates: [SfmLocalizations.delegate, ...GlobalMaterialLocalizations.delegates]` com o `GlobalMaterialLocalizations` de material_ui (não a lista do arquivo gerado, que traz o delegado do Material antigo). Enquanto a sessão não tem valor, um `MaterialApp` com uma tela de abertura (o logotipo de texto `SFM` e um `CircularProgressIndicator`).

Chaves ARB desta tarefa (`app_en.arb` / `app_pt.arb`; as Tasks 16 a 20 acrescentam as suas):

| Chave | en | pt |
|---|---|---|
| `appTitle` | SFM | SFM |
| `navHome` | Home | Início |
| `navFiles` | Files | Arquivos |
| `navFavorites` | Favorites | Favoritos |
| `navTrash` | Trash | Lixeira |
| `navTransfers` | Transfers | Envios |
| `navSettings` | Settings | Ajustes |
| `navAdmin` | Admin | Administração |
| `adminUsersTitle` | Users | Usuários |
| `commandPaletteHint` | Type a command | Digite um comando |
| `commandPaletteEmpty` | No matching command | Nenhum comando encontrado |
| `actionSignOut` | Sign out | Sair |
| `actionRetry` | Try again | Tentar de novo |
| `actionCancel` | Cancel | Cancelar |
| `actionClose` | Close | Fechar |
| `insecureBadge` | Not encrypted | Sem criptografia |
| `insecureTooltip` | This server is reached over plain HTTP on your local network. | Este servidor é acessado por HTTP, sem criptografia, na sua rede local. |
| `offlineBadge` | Offline | Sem conexão |
| `offlineBanner` | Offline. Showing what was saved on this device. | Sem conexão. Mostrando o que está salvo neste aparelho. |
| `errorGeneric` | Something went wrong. | Algo deu errado. |
| `errorNetwork` | Can't reach the server. | Não foi possível falar com o servidor. |
| `searchUnavailableTitle` | Search is not available | A busca não está disponível |
| `searchUnavailableBody` | Searching needs the server's search feature, which this server does not offer yet. | A busca precisa do recurso de busca do servidor, que ele ainda não oferece. |
| `pipelineProcessing` | Processing | Processando |
| `pipelinePartial` | Partly processed | Processado em parte |
| `fileTabPreview` | Preview | Prévia |
| `fileTabDetails` | Details | Detalhes |
| `fileTabVersions` | Versions | Versões |

`apps/shared/sfm_app/l10n.yaml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
arb-dir: lib/l10n
template-arb-file: app_en.arb
output-dir: lib/src/l10n
output-localization-file: sfm_localizations.dart
output-class: SfmLocalizations
nullable-getter: false
format: true
header: "// Code generated by flutter gen-l10n. DO NOT EDIT.\n// SPDX-License-Identifier: Apache-2.0"
```

- [ ] **Step 1: Write the failing tests**

`apps/shared/sfm_app/test/support/harness.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// The whole app over the fake server, the in-memory cache and fake platform services.
class AppHarness {
  AppHarness._(this.server, this.cache, this.dir, this.baseUrl);

  /// Creates the harness (real file I/O, so inside runAsync); with signedIn, seeds the account and signs it in.
  static Future<AppHarness> create(WidgetTester tester,
      {bool signedIn = true, bool admin = true, String baseUrl = 'http://nas.local:8080', List<String> features = const ['files']}) async {
    final h = (await tester.runAsync(() async {
      final dir = await Directory.systemTemp.createTemp('sfm-app');
      final server = SfmFakeServer()..features = features;
      return AppHarness._(server, MemoryLocalCache(downloadsDir: dir, now: () => server.now), dir, Uri.parse(baseUrl));
    }))!;
    addTearDown(() => tester.runAsync(() async {
          await h.server.close();
          await h.dir.delete(recursive: true);
        }));
    if (signedIn) {
      final admin0 = h.server.seedAdmin();
      h.account = admin ? admin0 : h.server.seedUser(email: 'user@example.com');
      const serverId = 'server-1';
      await h.cache.saveServer(ServerRecord(id: serverId, baseUrl: h.baseUrl, name: h.baseUrl.host, lastUsedAt: h.server.now, current: true));
      final api = SfmApi(baseUrl: h.baseUrl, tokens: h.tokens.putIfAbsent(serverId, MemoryTokenStore.new), adapter: h.server.adapter());
      await api.auth.login(email: h.account!.email, password: SfmFakeServer.defaultPassword, deviceName: 'test', platform: ApiPlatform.android);
      api.close();
    }
    return h;
  }

  final SfmFakeServer server;
  final MemoryLocalCache cache;
  final Directory dir;
  final Uri baseUrl;
  final Map<String, MemoryTokenStore> tokens = {};
  final FakePlatformServices platform = FakePlatformServices();
  FakeAccount? account;
  bool liveEvents = false; // the event stream is empty unless a test asks for it

  List<Override> get overrides => [
        platformServicesProvider.overrideWithValue(platform),
        localCacheProvider.overrideWithValue(cache),
        apiAdapterProvider.overrideWithValue(server.adapter()),
        tokenStoreFactoryProvider.overrideWithValue((id) => tokens.putIfAbsent(id, MemoryTokenStore.new)),
        clockProvider.overrideWithValue(() => server.now),
        if (!liveEvents) eventStreamProvider.overrideWith((ref) => const Stream<SfmServerEvent>.empty()),
      ];

  Future<void> pump(WidgetTester tester, {String location = '/home', Size size = const Size(390, 844), List<Override> extra = const []}) async {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(ProviderScope(retry: (_, _) => null, overrides: [...overrides, ...extra], child: const SfmApp()));
    await tester.pumpAndSettle();
    tester.container().read(routerProvider).go(location);
    await tester.pumpAndSettle();
  }

  String locationOf(WidgetTester tester) => tester.container().read(routerProvider).routerDelegate.currentConfiguration.uri.toString();
}
```

`apps/shared/sfm_app/test/l10n_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

Map<String, Object?> arb(String name) => jsonDecode(File('lib/l10n/$name').readAsStringSync()) as Map<String, Object?>;

void main() {
  test('en and pt have the same keys, none empty, with the same placeholders', () {
    final en = arb('app_en.arb'), pt = arb('app_pt.arb');
    final keys = en.keys.where((k) => !k.startsWith('@')).toSet();
    expect(pt.keys.where((k) => !k.startsWith('@')).toSet(), keys);
    final placeholder = RegExp(r'\{(\w+)');
    for (final key in keys) {
      expect((en[key]! as String).trim(), isNotEmpty, reason: key);
      expect((pt[key]! as String).trim(), isNotEmpty, reason: key);
      expect(placeholder.allMatches(pt[key]! as String).map((m) => m[1]).toSet(),
          placeholder.allMatches(en[key]! as String).map((m) => m[1]).toSet(), reason: key);
    }
  });

  test('no interface text outside the ARB files', () {
    final literal = RegExp(r'''(?:\b(?:Text|SelectableText)\(\s*|\b(?:tooltip|labelText|hintText|helperText|title|message|semanticLabel|label):\s*)['"][^'"$]*[A-Za-zÀ-ÿ]''');
    final offenders = <String>[];
    for (final file in Directory('lib').listSync(recursive: true).whereType<File>()) {
      if (!file.path.endsWith('.dart') || file.path.contains('/l10n/')) continue;
      final lines = file.readAsLinesSync();
      for (var i = 0; i < lines.length; i++) {
        if (literal.hasMatch(lines[i])) offenders.add('${file.path}:${i + 1}: ${lines[i].trim()}');
      }
    }
    expect(offenders, isEmpty);
  });
}
```

`apps/shared/sfm_app/test/router_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  final server = ServerRecord(id: 's', baseUrl: Uri.parse('http://nas.local:8080'), name: 'nas.local', lastUsedAt: DateTime.utc(2026));
  final admin = SfmUser(id: 'u', email: 'a@x', name: 'A', role: SfmUserRole.admin, locale: 'en', disabled: false, createdAt: DateTime.utc(2026));
  final user = SfmUser(id: 'v', email: 'b@x', name: 'B', role: SfmUserRole.user, locale: 'en', disabled: false, createdAt: DateTime.utc(2026));
  String? go(SessionState s, String location) => redirectFor(AsyncData(s), Uri.parse(location));

  test('the session decides where a location goes', () {
    expect(go(const NoServer(), '/home'), '/connect');
    expect(go(const NoServer(), '/connect'), isNull);
    expect(go(NeedsSetup(server), '/home'), '/setup');
    expect(go(NeedsSetup(server), '/connect'), isNull);
    expect(go(SignedOut(server), '/browse/root'), '/login');
    expect(go(SignedIn(server, admin), '/login'), '/home');
    expect(go(SignedIn(server, admin), '/connect'), '/home');
    expect(go(SignedIn(server, admin), '/connect?add=1'), isNull);
    expect(go(SignedIn(server, user), '/admin/users'), '/home');
    expect(go(SignedIn(server, admin), '/admin/users'), isNull);
    expect(redirectFor(const AsyncLoading(), Uri.parse('/home')), isNull);
    expect(redirectFor(AsyncError(StateError('x'), StackTrace.empty), Uri.parse('/home')), '/connect');
  });

  test('file route arguments come from the query', () {
    final args = FileRouteArgs.fromUri('n1', Uri.parse('/file/n1?tab=versions&page=3&t=754000'));
    expect((args.tab, args.page, args.position), ('versions', 3, const Duration(milliseconds: 754000)));
    final bad = FileRouteArgs.fromUri('n1', Uri.parse('/file/n1?page=-2&t=abc'));
    expect((bad.page, bad.position), (null, null));
    expect(const FileRouteArgs(nodeId: 'n1', tab: 'preview', page: 2).toLocation(), '/file/n1?tab=preview&page=2');
  });

  testWidgets('a user who is not an admin cannot open the admin pages', (tester) async {
    final h = await AppHarness.create(tester, admin: false);
    await h.pump(tester, location: '/admin/users');
    expect(h.locationOf(tester), '/home');
  });
}
```

`apps/shared/sfm_app/test/shell_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  testWidgets('a phone shows four destinations at the bottom', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    final bar = find.byType(NavigationBar);
    expect(bar, findsOneWidget);
    for (final label in ['Home', 'Files', 'Transfers', 'Settings']) {
      expect(find.descendant(of: bar, matching: find.text(label)), findsOneWidget);
    }
    expect(find.descendant(of: bar, matching: find.text('Trash')), findsNothing);
  });

  testWidgets('a desktop sidebar adds favorites, trash and, for admins, admin', (tester) async {
    for (final (admin, expectAdmin) in [(true, findsOneWidget), (false, findsNothing)]) {
      final h = await AppHarness.create(tester, admin: admin);
      await h.pump(tester, size: const Size(1440, 900));
      final sidebar = find.byKey(const Key('sfm.sidebar'));
      for (final label in ['Home', 'Files', 'Favorites', 'Trash', 'Transfers', 'Settings']) {
        expect(find.descendant(of: sidebar, matching: find.text(label)), findsOneWidget);
      }
      expect(find.descendant(of: sidebar, matching: find.text('Admin')), expectAdmin);
    }
  });

  testWidgets('the shell shows the not-encrypted indicator for http servers', (tester) async {
    final http = await AppHarness.create(tester);
    await http.pump(tester);
    expect(find.text('Not encrypted'), findsOneWidget);
    final https = await AppHarness.create(tester, baseUrl: 'https://files.example.com');
    await https.pump(tester);
    expect(find.text('Not encrypted'), findsNothing);
  });

  testWidgets('Ctrl+K opens the command palette', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, size: const Size(1440, 900));
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyK);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();
    expect(find.text('Type a command'), findsOneWidget);
    await tester.enterText(find.byType(TextField), 'trash');
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/trash');
  });

  testWidgets('the P08 extension points have their defaults', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    final c = tester.container();
    expect(c.read(fileDetailTabsProvider).map((t) => t.id), ['preview', 'details', 'versions']);
    expect(c.read(adminSectionsProvider).map((s) => s.route), ['/admin/users']);
    expect(c.read(fileBadgeBuildersProvider), hasLength(1));
    expect(c.read(shellStatusBuildersProvider), hasLength(2));
    c.read(searchSubmitHandlerProvider)(tester.element(find.byType(NavigationBar)), 'reajuste');
    await tester.pumpAndSettle();
    expect(find.text('Search is not available'), findsOneWidget);
  });

  testWidgets('the pipeline badge shows processing and partial, nothing when ready', (tester) async {
    SfmFile withStatus(SfmPipelineStatus? s) => SfmFile(id: 'f', spaceId: 's', parentId: 'p', name: 'a', path: '/a', size: 1,
        mime: 'text/plain', sha256: 'x', versionId: 'v', versionNo: 1, createdAt: DateTime.utc(2026), updatedAt: DateTime.utc(2026),
        favorite: false, tags: const [], contentUrl: Uri.parse('http://x/c'),
        pipeline: s == null ? null : SfmPipeline(versionId: 'v', status: s, stages: const {}));
    await tester.pumpWidget(MaterialApp(
      localizationsDelegates: [SfmLocalizations.delegate, ...GlobalMaterialLocalizations.delegates],
      home: Builder(builder: (context) => Column(children: [
        for (final s in [SfmPipelineStatus.processing, SfmPipelineStatus.partial, SfmPipelineStatus.ready, null])
          pipelineBadge(context, withStatus(s)) ?? const Text('none'),
      ])),
    ));
    expect(find.text('Processing'), findsOneWidget);
    expect(find.text('Partly processed'), findsOneWidget);
    expect(find.text('none'), findsNWidgets(2));
    expect(find.byType(CircularProgressIndicator), findsNothing);
  });
}
```

`apps/shared/sfm_app/test/formatting_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  test('sizes are 1024-based with one decimal and the locale separator', () {
    expect([0, 1023, 1024, 1536, 1048576, 53687091200].map((b) => formatBytes(b, 'en')),
        ['0 B', '1023 B', '1.0 KB', '1.5 KB', '1.0 MB', '50.0 GB']);
    expect(formatBytes(1536, 'pt'), '1,5 KB');
  });
}
```

Os testes importam `package:sfm_app/src/...` diretamente quando precisam de algo interno (`redirectFor`, `routerProvider`, `formatBytes`, `pipelineBadge`). Imports omitidos: `dart:convert`, `dart:io`, `package:flutter/services.dart`, `package:flutter_riverpod/flutter_riverpod.dart`, `package:flutter_riverpod/misc.dart`, `package:flutter_test/flutter_test.dart`, `package:material_ui/material_ui.dart`, `package:sfm_api/sfm_api.dart`, `package:sfm_api/testing.dart`, `package:sfm_app/extension_points.dart`, `package:sfm_app/sfm_app.dart`, `package:sfm_core/providers.dart`, `package:sfm_core/sfm_core.dart`, `package:sfm_core/testing.dart`, `support/harness.dart`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd apps/shared/sfm_app && flutter test`
Expected: FAIL (`lib/l10n/app_en.arb` não existe; `SfmApp`, `redirectFor` não existem).

- [ ] **Step 3: ARB, generation and implementation**

Escreva os dois ARB com as chaves da tabela (o `app_en.arb` com `"@@locale": "en"` e uma descrição `@<chave>` só onde o sentido não é óbvio; o `app_pt.arb` com `"@@locale": "pt"`). No `Makefile`, o alvo `apps-generate` ganha a linha `cd apps/shared/sfm_app && $(FLUTTER) gen-l10n`, antes da linha do `find ... dart format`; rode `make apps-generate` (anote a linha 6 de "A verificar no início"). Implemente o resto conforme as interfaces. `formatDateTime` usa `intl`; o app chama `initializeDateFormatting` de `package:intl/date_symbol_data_local.dart` em `runSfm` e no `AppHarness` não precisa (os símbolos de `en` e `pt` são carregados pelos delegados de localização).

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd apps/shared/sfm_app && flutter test`
Expected: PASS (`l10n_test.dart` 2, `router_test.dart` 3, `shell_test.dart` 6, `formatting_test.dart` 1).

- [ ] **Step 5: Analyze and commit**

Run: `make apps-analyze && git add -A && make check-headers`
Expected: código 0.

```bash
git commit -s -m "feat(apps): add runSfm, routes, translations, extension points and the adaptive shell"
```

---

### Task 16: Conectar, criar o primeiro admin e entrar

**Files:**
- Modify: `apps/shared/sfm_app/lib/src/screens/connect/connect_screen.dart`, `setup/setup_screen.dart`, `login/login_screen.dart`
- Create: `apps/shared/sfm_app/lib/src/screens/error_messages.dart`
- Modify: `apps/shared/sfm_app/lib/l10n/app_en.arb`, `app_pt.arb` (e o gerado)
- Test: `apps/shared/sfm_app/test/screens/onboarding_test.dart`

**Interfaces:**
- Consumes: `parseServerAddress`, `ConnectionFailure`, `SessionController` e os estados (Task 10); `SfmBanner`, `SfmErrorView` (Task 14); `AppHarness`, rotas e `SfmLocalizations` (Task 15).
- Produces:
  ```dart
  // lib/src/screens/error_messages.dart: the one place that turns errors into text.
  String messageForConnection(SfmLocalizations l10n, ConnectionFailure failure);
  /// Known server codes get their own text (invalid_credentials, account_disabled, rate_limited, name_conflict,
  /// setup_done, invalid_email, invalid_password, invalid_name, last_admin, email_taken); transient errors get
  /// errorNetwork; anything else errorGeneric.
  String messageForError(SfmLocalizations l10n, Object error);
  ```
  - `/connect`: campo de endereço (`Key('connect.address')`), escolha HTTPS/HTTP num `SegmentedButton` (`Key('connect.scheme')`, HTTPS por padrão), o aviso `connectHttpWarning` num `SfmBanner` de tom `warning` sempre que HTTP está escolhido (antes de conectar), botão `Key('connect.submit')`. Erro de `parseServerAddress` aparece sem tocar na rede. Conectado, o redirecionamento leva a `/setup` ou `/login`. Com `?add=1` (vindo de Ajustes), um botão de voltar retorna a `/settings`.
  - `/setup`: nome, e-mail, senha (`Key('setup.name')`, `setup.email`, `setup.password`; a senha oculta, com `fieldPasswordHelp`), botão `Key('setup.submit')`. `setup_done` mostra `setupDone` e reavalia a sessão (vai para `/login`).
  - `/login`: e-mail, senha (`Key('login.email')`, `login.password`), botão `Key('login.submit')`, botão "trocar de servidor" para `/connect`; com `SignedOut.reason` diferente de `null`, `sessionEndedNotice` num `SfmBanner`. `rate_limited` usa `SfmApiException.retryAfter` (segundos inteiros, arredondados para cima; 60 sem cabeçalho).

Chaves ARB:

| Chave | en | pt |
|---|---|---|
| `connectTitle` | Connect to a server | Conectar a um servidor |
| `connectAddressLabel` | Server address | Endereço do servidor |
| `connectAddressHint` | nas.local:8080 | nas.local:8080 |
| `connectSecure` | HTTPS | HTTPS |
| `connectInsecure` | HTTP | HTTP |
| `connectSubmit` | Connect | Conectar |
| `connectHttpWarning` | HTTP sends your password and your files without encryption. Use it only on your own network. | O HTTP envia sua senha e seus arquivos sem criptografia. Use só na sua própria rede. |
| `connectHttpRefused` | Plain HTTP is only accepted for addresses on your local network. Use HTTPS. | HTTP sem criptografia só é aceito para endereços da sua rede local. Use HTTPS. |
| `connectInvalidAddress` | Enter an address such as nas.local:8080. | Informe um endereço como nas.local:8080. |
| `connectUnreachable` | Can't reach this address. | Não foi possível acessar esse endereço. |
| `connectNotSfm` | This address does not answer as an SFM server. | Esse endereço não responde como um servidor SFM. |
| `connectAppTooOld` | This server needs version {version} of the app or newer. | Este servidor exige a versão {version} do app ou mais nova. |
| `setupTitle` | Create the first administrator | Criar o primeiro administrador |
| `setupIntro` | This server has no accounts yet. The account you create here will manage it. | Este servidor ainda não tem contas. A conta criada aqui vai administrá-lo. |
| `fieldName` | Name | Nome |
| `fieldEmail` | Email | E-mail |
| `fieldPassword` | Password | Senha |
| `fieldPasswordHelp` | At least 8 characters | Pelo menos 8 caracteres |
| `setupSubmit` | Create account | Criar conta |
| `setupDone` | This server already has an administrator. Sign in instead. | Este servidor já tem um administrador. Entre com a sua conta. |
| `errorInvalidEmail` | Enter a valid email. | Informe um e-mail válido. |
| `errorInvalidPassword` | The password needs at least 8 characters. | A senha precisa de pelo menos 8 caracteres. |
| `errorInvalidName` | Enter a name. | Informe um nome. |
| `loginTitle` | Sign in | Entrar |
| `loginSubmit` | Sign in | Entrar |
| `loginInvalid` | Wrong email or password. | E-mail ou senha incorretos. |
| `loginDisabled` | This account is disabled. | Esta conta está desativada. |
| `loginRateLimited` | Too many attempts. Try again in {seconds} s. | Tentativas demais. Tente de novo em {seconds} s. |
| `loginChangeServer` | Change server | Trocar de servidor |
| `sessionEndedNotice` | Your session ended. Sign in again. | Sua sessão terminou. Entre de novo. |

`{version}` é `String`; `{seconds}` é `int`.

- [ ] **Step 1: Write the failing test**

`apps/shared/sfm_app/test/screens/onboarding_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

Future<void> connect(WidgetTester tester, String address, {bool http = true}) async {
  if (http) await tester.tap(find.text('HTTP'));
  await tester.enterText(find.byKey(const Key('connect.address')), address);
  await tester.tap(find.byKey(const Key('connect.submit')));
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('http to a public address is refused and a LAN address shows the warning', (tester) async {
    final h = await AppHarness.create(tester, signedIn: false);
    await h.pump(tester, location: '/connect');
    expect(find.textContaining('without encryption'), findsNothing);
    await tester.tap(find.text('HTTP'));
    await tester.pump();
    expect(find.text('HTTP sends your password and your files without encryption. Use it only on your own network.'), findsOneWidget);
    await connect(tester, '203.0.113.5:8080', http: false);
    expect(find.text('Plain HTTP is only accepted for addresses on your local network. Use HTTPS.'), findsOneWidget);
    expect(h.server.requests, isEmpty);
    await connect(tester, 'nas.local:8080', http: false);
    expect(h.locationOf(tester), '/setup');
  });

  testWidgets('an app older than the server minimum is told which version it needs', (tester) async {
    final h = await AppHarness.create(tester, signedIn: false);
    h.server.minClientVersion = '9.0.0';
    await h.pump(tester, location: '/connect');
    await connect(tester, 'nas.local:8080');
    expect(find.text('This server needs version 9.0.0 of the app or newer.'), findsOneWidget);
  });

  testWidgets('an address that is not an SFM server is reported', (tester) async {
    final h = await AppHarness.create(tester, signedIn: false);
    h.server.failNext('GET', '/v1/server-info', FakeResponse.text(200, '<html>router</html>', contentType: 'text/html'));
    await h.pump(tester, location: '/connect');
    await connect(tester, 'router.lan');
    expect(find.text('This address does not answer as an SFM server.'), findsOneWidget);
  });

  testWidgets('setup creates the first admin and lands on home', (tester) async {
    final h = await AppHarness.create(tester, signedIn: false);
    await h.pump(tester, location: '/connect');
    await connect(tester, 'nas.local:8080');
    await tester.enterText(find.byKey(const Key('setup.name')), 'Ana');
    await tester.enterText(find.byKey(const Key('setup.email')), 'ana@example.com');
    await tester.enterText(find.byKey(const Key('setup.password')), 'correct horse battery staple');
    await tester.tap(find.byKey(const Key('setup.submit')));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/home');
    expect(h.server.accountByEmail('ana@example.com')!.role, 'admin');
  });

  testWidgets('login explains wrong passwords and rate limiting', (tester) async {
    final h = await AppHarness.create(tester, signedIn: false);
    h.server.seedAdmin();
    await h.pump(tester, location: '/connect');
    await connect(tester, 'nas.local:8080');
    expect(h.locationOf(tester), '/login');
    Future<void> signIn(String password) async {
      await tester.enterText(find.byKey(const Key('login.email')), 'admin@example.com');
      await tester.enterText(find.byKey(const Key('login.password')), password);
      await tester.tap(find.byKey(const Key('login.submit')));
      await tester.pumpAndSettle();
    }
    await signIn('wrong-password');
    expect(find.text('Wrong email or password.'), findsOneWidget);
    h.server.failNext('POST', '/v1/auth/login', FakeResponse.problem(429, 'rate_limited', headers: {'Retry-After': '6'}));
    await signIn(SfmFakeServer.defaultPassword);
    expect(find.text('Too many attempts. Try again in 6 s.'), findsOneWidget);
    await signIn(SfmFakeServer.defaultPassword);
    expect(h.locationOf(tester), '/home');
  });

  testWidgets('the login page says why the last session ended', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    h.server.revokeSessionsOf(h.account!);
    h.server.expireAccessTokens();
    await expectLater(tester.container().read(apiProvider)!.auth.me(), throwsA(isA<SfmApiException>()));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/login');
    expect(find.text('Your session ended. Sign in again.'), findsOneWidget);
  });
}
```

Imports omitidos: os da Task 15.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_app && flutter test test/screens/onboarding_test.dart`
Expected: FAIL (as telas da Task 15 são esqueletos: `connect.address` não existe).

- [ ] **Step 3: Implement the three screens and `error_messages.dart`**

Conforme a interface; acrescente as chaves aos dois ARB e rode `make apps-generate`. Os formulários usam `AutofillGroup` e `autofillHints` (`email`, `password`, `newPassword` no setup) para o gerenciador de senhas do sistema preencher.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd apps/shared/sfm_app && flutter test`
Expected: PASS (`onboarding_test.dart` com 6 testes, e os anteriores, inclusive `no interface text outside the ARB files`).

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add the connect, first-admin setup and sign-in screens"
```

---

### Task 17: Início, atalhos por tipo, favoritos e as linhas de arquivo

**Files:**
- Modify: `apps/shared/sfm_app/lib/src/screens/home/home_screen.dart`, `favorites/favorites_screen.dart`
- Create: `apps/shared/sfm_app/lib/src/widgets/file_list.dart`, `thumbnail_image.dart`, `file_icons.dart`, `offline_banner.dart`
- Create: `apps/shared/sfm_app/lib/src/providers.dart`
- Modify: `apps/shared/sfm_app/test/support/harness.dart` (método `api()`), os dois ARB
- Test: `apps/shared/sfm_app/test/screens/home_test.dart`

**Interfaces:**
- Consumes: `filesRepositoryProvider`, `SfmFileQuery`, `Fresh` (Task 11); `transferManagerProvider` (Task 12); `fileBadgeBuildersProvider`, `searchSubmitHandlerProvider`, `pipelineBadge`, `formatBytes`, `formatDateTime` (Task 15); `SfmSearchField`, `SfmFileRow`, `SfmThumbnail`, `SfmChip`, `SfmEmptyState`, `SfmBanner` (Task 14).
- Produces:
  ```dart
  // lib/src/providers.dart (internal to sfm_app; Tasks 18 to 20 add to it)
  final filesListProvider = FutureProvider.family<Fresh<SfmPage<SfmFile>>, SfmFileQuery>(...);
  final fileProvider = FutureProvider.family<Fresh<SfmFile>, String>(...);

  // lib/src/widgets/file_list.dart
  /// One file as an SfmFileRow: thumbnail, name, "<size> · <date>", the badges of fileBadgeBuildersProvider.
  class FileListItem extends ConsumerWidget {
    const FileListItem({super.key, required this.file, this.onTap, this.trailing});
  }

  // lib/src/widgets/thumbnail_image.dart
  /// An ImageProvider that loads through FilesRepository.thumbnail (bearer token, refresh, memory cache).
  class RepositoryThumbnail extends ImageProvider<RepositoryThumbnail> {
    const RepositoryThumbnail(this.repository, this.nodeId, {this.versionId, this.size = 256});
  }
  /// SfmThumbnail with RepositoryThumbnail for images and videos, and the kind's icon otherwise.
  class FileThumbnail extends ConsumerWidget {
    const FileThumbnail({super.key, required this.nodeId, this.versionId, this.mediaKind, required this.mime, this.isFolder = false, this.size = 48});
  }

  // lib/src/widgets/file_icons.dart
  IconData iconForFile({required bool isFolder, SfmMediaKind? mediaKind, required String mime});

  // lib/src/widgets/offline_banner.dart
  /// SfmBanner with offlineBanner when the data on screen came from the cache.
  class OfflineBanner extends StatelessWidget { const OfflineBanner({super.key}); }
  ```
  ```dart
  // test/support/harness.dart gains: an SfmApi signed in as the harness account, for seeding through the API.
  SfmApi api();
  ```
  - `/home`: `SfmSearchField` (`homeSearchHint`) que chama `searchSubmitHandlerProvider`; atalhos por tipo como `SfmChip` (Documentos, Fotos, Áudio, Vídeo) que alternam `/home?kind=document|image|audio|video`; a lista "Recentes" (`SfmFileQuery(sort: recent, mediaKind: <kind>)`), com `OfflineBanner` quando veio do cache; um botão flutuante "Enviar arquivos" que escolhe pelo `PlatformServices` e envia para a raiz do espaço pessoal; `SfmEmptyState` com `homeEmpty` sem arquivos. Tocar num arquivo abre `/file/<id>`.
  - `/favorites`: `SfmFileQuery(favorite: true)`; cada linha tem uma estrela (`Key('favorite.<id>')`) que tira o favorito; `favoritesEmpty` sem nenhum.

Chaves ARB:

| Chave | en | pt |
|---|---|---|
| `homeSearchHint` | Search or ask… | Busque ou pergunte… |
| `homeRecent` | Recent | Recentes |
| `kindDocuments` | Documents | Documentos |
| `kindPhotos` | Photos | Fotos |
| `kindAudio` | Audio | Áudio |
| `kindVideo` | Video | Vídeo |
| `homeEmpty` | Files you upload show up here. | Os arquivos que você enviar aparecem aqui. |
| `actionUploadFiles` | Upload files | Enviar arquivos |
| `uploadsStarted` | {count, plural, =1{1 upload started} other{{count} uploads started}} | {count, plural, =1{1 envio iniciado} other{{count} envios iniciados}} |
| `fileSubtitle` | {size} · {date} | {size} · {date} |
| `favoritesEmpty` | Mark files as favorites to find them here. | Marque arquivos como favoritos para encontrá-los aqui. |
| `actionUnfavorite` | Remove from favorites | Remover dos favoritos |

- [ ] **Step 1: Write the failing test**

Em `test/support/harness.dart`, acrescente a `AppHarness`:

```dart
  /// An SfmApi signed in as the harness account (the same tokens the app uses).
  SfmApi api() => SfmApi(baseUrl: baseUrl, tokens: tokens['server-1']!, adapter: server.adapter(), now: () => server.now);
```

`apps/shared/sfm_app/test/screens/home_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  testWidgets('home lists recent files with the pipeline badge', (tester) async {
    final h = await AppHarness.create(tester);
    final root = h.account!.rootId;
    h.server.seedFile(h.account!, root, 'reuniao.m4a', [1, 2, 3], mime: 'audio/mp4',
        pipeline: {'version_id': 'v', 'status': 'processing', 'stages': {'probe': {'state': 'running', 'updated_at': '2026-11-22T12:00:00Z'}}});
    h.server.seedFile(h.account!, root, 'contrato.pdf', [1], mime: 'application/pdf',
        pipeline: {'version_id': 'v', 'status': 'ready', 'stages': <String, Object?>{}});
    await h.pump(tester);
    expect(find.text('reuniao.m4a'), findsOneWidget);
    expect(find.text('contrato.pdf'), findsOneWidget);
    expect(find.text('Processing'), findsOneWidget);
    await tester.tap(find.text('contrato.pdf'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), startsWith('/file/'));
  });

  testWidgets('type shortcuts filter the list', (tester) async {
    final h = await AppHarness.create(tester);
    h.server.seedFile(h.account!, h.account!.rootId, 'foto.png', [1], mime: 'image/png');
    h.server.seedFile(h.account!, h.account!.rootId, 'doc.pdf', [1], mime: 'application/pdf');
    await h.pump(tester);
    await tester.tap(find.text('Photos'));
    await tester.pumpAndSettle();
    expect(find.text('foto.png'), findsOneWidget);
    expect(find.text('doc.pdf'), findsNothing);
    expect(h.locationOf(tester), '/home?kind=image');
  });

  testWidgets('submitting the search field calls the search handler', (tester) async {
    final h = await AppHarness.create(tester);
    final queries = <String>[];
    await h.pump(tester, extra: [searchSubmitHandlerProvider.overrideWithValue((context, q) => queries.add(q))]);
    await tester.enterText(find.byType(TextField).first, 'reajuste 2023');
    await tester.testTextInput.receiveAction(TextInputAction.search);
    await tester.pumpAndSettle();
    expect(queries, ['reajuste 2023']);
  });

  testWidgets('without a search feature the field explains it', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    await tester.enterText(find.byType(TextField).first, 'reajuste');
    await tester.testTextInput.receiveAction(TextInputAction.search);
    await tester.pumpAndSettle();
    expect(find.text('Searching needs the server\'s search feature, which this server does not offer yet.'), findsOneWidget);
  });

  testWidgets('uploading from home queues the picked files for the personal root', (tester) async {
    final h = await AppHarness.create(tester);
    h.platform.pickFilesResults.add([PickedFile(path: '${h.dir.path}/a.txt', name: 'a.txt', size: 3, modified: DateTime.utc(2023))]);
    await h.pump(tester);
    await tester.tap(find.byTooltip('Upload files'));
    await tester.pumpAndSettle();
    final transfer = tester.container().read(transferManagerProvider).current.single;
    expect((transfer.name, transfer.parentId), ('a.txt', h.account!.rootId));
    expect(find.text('1 upload started'), findsOneWidget);
  });

  testWidgets('favorites list favorite files and remove one', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    await h.api().files.setFavorite(a.id, true);
    await h.pump(tester, location: '/favorites');
    expect(find.text('a.txt'), findsOneWidget);
    await tester.tap(find.byKey(Key('favorite.${a.id}')));
    await tester.pumpAndSettle();
    expect(find.text('a.txt'), findsNothing);
    expect(find.text('Mark files as favorites to find them here.'), findsOneWidget);
  });
}
```

Imports omitidos: os da Task 15, mais `package:sfm_core/platform.dart`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_app && flutter test test/screens/home_test.dart`
Expected: FAIL (a tela de início é o esqueleto da Task 15).

- [ ] **Step 3: Implement the home and favorites screens and the shared widgets**

Conforme a interface; chaves nos ARB e `make apps-generate`. `RepositoryThumbnail` decodifica com `instantiateImageCodecFromBuffer`; enquanto carrega e quando falha, `SfmThumbnail` mostra o ícone. O botão flutuante tem `tooltip` `actionUploadFiles`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd apps/shared/sfm_app && flutter test`
Expected: PASS (`home_test.dart` com 6 testes, e os anteriores).

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add the home screen, type shortcuts, favorites and file rows"
```

---

### Task 18: Navegador de pastas

**Files:**
- Modify: `apps/shared/sfm_app/lib/src/screens/browse/browse_screen.dart`
- Create: `apps/shared/sfm_app/lib/src/screens/browse/node_actions.dart`, `folder_picker.dart`, `name_dialog.dart`, `selection.dart`, `drag_and_drop.dart`
- Create: `apps/shared/sfm_app/lib/src/incoming/incoming_shares.dart`
- Modify: `apps/shared/sfm_app/lib/src/providers.dart`, `lib/src/shell/app_shell.dart` (escuta de compartilhamentos e de eventos), os dois ARB
- Test: `apps/shared/sfm_app/test/screens/browse_test.dart`

**Interfaces:**
- Consumes: `nodesRepositoryProvider`, `filesRepositoryProvider` (Task 11); `transferManagerProvider` (Task 12); `platformServicesProvider`, `eventStreamProvider` (Task 10); `IncomingShare` e formas (Task 8); `SfmBreadcrumbs`, `SfmFileTile`, `SfmFileRow` (Task 14); `FileThumbnail`, `OfflineBanner`, `messageForError` (Tasks 16 e 17).
- Produces:
  ```dart
  // lib/src/providers.dart gains:
  class ChildrenQuery {
    const ChildrenQuery(this.folderId, {this.sort = SfmNodeSort.name});
    final String folderId; final SfmNodeSort sort; // == and hashCode
  }
  final childrenProvider = FutureProvider.family<Fresh<SfmPage<SfmNode>>, ChildrenQuery>(...);
  final nodeProvider = FutureProvider.family<Fresh<SfmNode>, String>(...);
  /// Grid or list, kept in the setting "browse.view".
  final browseViewProvider = NotifierProvider<BrowseViewController, BrowseView>(BrowseViewController.new);
  enum BrowseView { list, grid }
  /// The folder the browser shows, so shares and drops land there; null outside the browser.
  final currentFolderProvider = NotifierProvider<CurrentFolder, SfmNode?>(CurrentFolder.new);

  // lib/src/incoming/incoming_shares.dart
  /// Listens to PlatformServices.incomingShares and offers to upload what arrives into the current folder
  /// (or the personal root): files and folders through TransferManager; text as "shared-text-<yyyyMMdd-HHmmss>.txt".
  class IncomingSharesListener extends ConsumerStatefulWidget {
    const IncomingSharesListener({super.key, required this.child});
  }
  ```
  - `/browse/:nodeId` (`root` abre a raiz do espaço pessoal e troca a rota pelo id): `SfmBreadcrumbs` com os ancestrais (a raiz como `rootFolderName`), alternância lista/grade (`Key('browse.view')`), menu de ordem (nome, recentes, tamanho), menu da tela (Nova pasta, Enviar arquivos, Enviar pasta quando `capabilities.folderUpload`, e, abaixo de 600 px, Favoritos e Lixeira); itens com pastas primeiro, mais itens ao rolar (cursor); a linha e o ladrilho de um arquivo com as insígnias de `fileBadgeBuildersProvider` aplicadas a `node.file` (sem os nulos), como o `FileListItem` da Task 17, sem pedido a mais (o `file` vem na listagem, P02 parte A); `OfflineBanner` quando a página veio do cache; puxar para atualizar.
  - Abrir e selecionar: abaixo de 900 px, um toque abre a pasta ou o arquivo e um toque longo entra em seleção; a partir de 900 px, um clique seleciona (Ctrl/Shift+clique soma à seleção) e um clique duplo abre. A barra de seleção mostra `selectedCount` e Mover, Copiar, Baixar (só arquivos), Mover para a lixeira e, com um item só, Renomear.
  - Menu de contexto por item (botão `Key('node.menu.<id>')`, clique direito, ou toque longo fora da seleção no desktop): Abrir, Renomear, Mover, Copiar, Baixar (arquivos), Mover para a lixeira. Mover e Copiar abrem o `FolderPickerDialog` (navega da raiz; botões `moveHere`/`copyHere`).
  - Arrastar e soltar interno: `Draggable` (a partir de 900 px) ou `LongPressDraggable` (abaixo, fora da seleção) de um item ou da seleção sobre uma pasta da lista ou um nível do caminho move os itens. Arrastar de fora do app chega por `incomingShares` (P10) e cai no `IncomingSharesListener`.
  - Botão flutuante com o `tooltip` `actionUploadFiles`, que escolhe pelo `PlatformServices` e envia para a pasta aberta; na barra, botões de ícone com `tooltip` para Nova pasta (`actionNewFolder`) e, quando `capabilities.folderUpload`, Enviar pasta (`actionUploadFolder`). As ações da barra de seleção também são botões de ícone com `tooltip`. Erros por `messageForError` num `SnackBar` (`name_conflict` → `errorNameConflict`).
  - Quando um envio termina, os filhos da pasta de destino são invalidados (sem esperar o evento do servidor).
  - Teclado (atalhos de desktop da spec §14.2): `Delete` manda a seleção para a lixeira, `F2` renomeia o item selecionado, `Ctrl+A` (`⌘A`) seleciona tudo, `Esc` sai da seleção, `Enter` abre.
  - `AppShell` (Task 15) passa a: envolver o corpo em `IncomingSharesListener`; escutar `eventStreamProvider` e, a cada `node.changed`, `pipeline.progress` (o tipo de mídia e o estado do pipeline mudam sem `node.changed`, P02B) ou `sfm.reconnected`, invalidar `childrenProvider`, `nodeProvider`, `fileProvider` e `filesListProvider` depois de 300 ms sem eventos novos (um `Timer` cancelado no `dispose`).

Chaves ARB:

| Chave | en | pt |
|---|---|---|
| `rootFolderName` | My files | Meus arquivos |
| `browseEmpty` | This folder is empty. | Esta pasta está vazia. |
| `browseViewGrid` | Grid | Grade |
| `browseViewList` | List | Lista |
| `sortName` | Name | Nome |
| `sortRecent` | Recent | Recentes |
| `sortSize` | Size | Tamanho |
| `selectedCount` | {count, plural, =1{1 selected} other{{count} selected}} | {count, plural, =1{1 selecionado} other{{count} selecionados}} |
| `actionOpen` | Open | Abrir |
| `actionRename` | Rename | Renomear |
| `actionMove` | Move | Mover |
| `actionCopy` | Copy | Copiar |
| `actionDownload` | Download | Baixar |
| `actionMoveToTrash` | Move to trash | Mover para a lixeira |
| `actionNewFolder` | New folder | Nova pasta |
| `actionUploadFolder` | Upload folder | Enviar pasta |
| `actionCreate` | Create | Criar |
| `actionSave` | Save | Salvar |
| `actionUpload` | Upload | Enviar |
| `folderNameLabel` | Folder name | Nome da pasta |
| `nameLabel` | Name | Nome |
| `moveHere` | Move here | Mover para cá |
| `copyHere` | Copy here | Copiar para cá |
| `errorNameConflict` | An item with this name already exists here. | Já existe um item com esse nome aqui. |
| `shareUploadTitle` | {count, plural, =1{Upload 1 item to {folder}?} other{Upload {count} items to {folder}?}} | {count, plural, =1{Enviar 1 item para {folder}?} other{Enviar {count} itens para {folder}?}} |

- [ ] **Step 1: Write the failing test**

`apps/shared/sfm_app/test/screens/browse_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  late AppHarness h;
  late FakeNode docs;
  late FakeNode a;
  Future<void> open(WidgetTester tester, {Size size = const Size(390, 844)}) async {
    h = await AppHarness.create(tester);
    docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    h.server.seedFolder(h.account!, docs.id, 'Taxes');
    a = h.server.seedFile(h.account!, docs.id, 'a.txt', utf8.encode('abc'));
    h.server.seedFile(h.account!, docs.id, 'c.txt', utf8.encode('0123456789'));
    await h.pump(tester, location: '/browse/${docs.id}', size: size);
  }

  Future<void> menuAction(WidgetTester tester, String nodeId, String action) async {
    await tester.tap(find.byKey(Key('node.menu.$nodeId')));
    await tester.pumpAndSettle();
    await tester.tap(find.text(action).last);
    await tester.pumpAndSettle();
  }

  testWidgets('lists children folders first, as a list and as a grid', (tester) async {
    await open(tester);
    final names = tester.widgetList<SfmFileRow>(find.byType(SfmFileRow)).map((r) => r.title).toList();
    expect(names, ['Taxes', 'a.txt', 'c.txt']);
    await tester.tap(find.byKey(const Key('browse.view')));
    await tester.pumpAndSettle();
    expect(find.byType(SfmFileTile), findsNWidgets(3));
  });

  testWidgets('files in the listing show their badges without another request', (tester) async {
    h = await AppHarness.create(tester);
    final photo = h.server.seedFile(h.account!, h.account!.rootId, 'foto.jpg', [1], mime: 'image/jpeg',
        pipeline: {'version_id': 'v', 'status': 'partial', 'stages': <String, Object?>{}});
    await h.pump(tester, location: '/browse/root');
    expect(find.descendant(of: find.widgetWithText(SfmFileRow, 'foto.jpg'), matching: find.byType(SfmStatusBadge)), findsOneWidget);
    expect(h.server.count('GET', '/v1/files/${photo.id}'), 0);
  });

  testWidgets('breadcrumbs lead back up', (tester) async {
    await open(tester);
    await tester.tap(find.text('Taxes'));
    await tester.pumpAndSettle();
    await tester.tap(find.descendant(of: find.byType(SfmBreadcrumbs), matching: find.text('Docs')));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/browse/${docs.id}');
    expect(find.descendant(of: find.byType(SfmBreadcrumbs), matching: find.text('My files')), findsOneWidget);
  });

  testWidgets('a new folder appears in the list', (tester) async {
    await open(tester);
    await tester.tap(find.byTooltip('New folder'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).last, '2024');
    await tester.tap(find.text('Create'));
    await tester.pumpAndSettle();
    expect(find.text('2024'), findsOneWidget);
    expect(h.server.nodeAt(h.account!, '/Docs/2024')!.kind, 'folder');
  });

  testWidgets('renaming onto an existing name shows the conflict', (tester) async {
    await open(tester);
    await menuAction(tester, a.id, 'Rename');
    await tester.enterText(find.byType(TextField).last, 'C.TXT');
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(find.text('An item with this name already exists here.'), findsOneWidget);
    expect(h.server.nodeAt(h.account!, '/Docs/a.txt'), isNotNull);
  });

  testWidgets('multi-select sends items to the trash', (tester) async {
    await open(tester);
    await tester.longPress(find.text('a.txt'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('c.txt'));
    await tester.pumpAndSettle();
    expect(find.text('2 selected'), findsOneWidget);
    await tester.tap(find.byTooltip('Move to trash'));
    await tester.pumpAndSettle();
    expect(find.text('a.txt'), findsNothing);
    expect(find.text('c.txt'), findsNothing);
    expect(h.server.nodeAt(h.account!, '/Docs/a.txt'), isNull);
  });

  testWidgets('move uses the folder picker', (tester) async {
    await open(tester);
    await menuAction(tester, a.id, 'Move');
    await tester.tap(find.descendant(of: find.byType(Dialog), matching: find.text('Taxes')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Move here'));
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/Docs/Taxes/a.txt'), isNotNull);
  });

  testWidgets('uploading picks through PlatformServices into this folder', (tester) async {
    await open(tester);
    h.platform.pickFilesResults.add([PickedFile(path: '${h.dir.path}/n.txt', name: 'n.txt', size: 3, modified: DateTime.utc(2023))]);
    await tester.tap(find.byTooltip('Upload files'));
    await tester.pumpAndSettle();
    final t = tester.container().read(transferManagerProvider).current.single;
    expect((t.name, t.parentId), ('n.txt', docs.id));
  });

  testWidgets('the browser shows saved items and the offline banner', (tester) async {
    await open(tester);
    h.server.offline = true;
    tester.container().invalidate(childrenProvider);
    await tester.pumpAndSettle();
    expect(find.text('Offline. Showing what was saved on this device.'), findsOneWidget);
    expect(find.text('a.txt'), findsOneWidget);
  });

  testWidgets('items shared into the app are offered for the open folder', (tester) async {
    await open(tester);
    h.platform.share([IncomingFile(PickedFile(path: '${h.dir.path}/s.pdf', name: 's.pdf', size: 4, modified: DateTime.utc(2023)))]);
    await tester.pumpAndSettle();
    expect(find.text('Upload 1 item to Docs?'), findsOneWidget);
    await tester.tap(find.text('Upload'));
    await tester.pumpAndSettle();
    final t = tester.container().read(transferManagerProvider).current.single;
    expect((t.name, t.parentId), ('s.pdf', docs.id));
  });

  testWidgets('on a desktop, Delete trashes the selection and F2 renames', (tester) async {
    await open(tester, size: const Size(1440, 900));
    await tester.tap(find.text('c.txt'));
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.f2);
    await tester.pumpAndSettle();
    expect(find.text('Rename'), findsWidgets);
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.delete);
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/Docs/c.txt'), isNull);
  });

  testWidgets('dragging a file onto a folder moves it', (tester) async {
    await open(tester, size: const Size(1440, 900));
    final drag = await tester.startGesture(tester.getCenter(find.text('a.txt')), kind: PointerDeviceKind.mouse);
    await tester.pump(kLongPressTimeout);
    await drag.moveTo(tester.getCenter(find.text('Taxes')));
    await tester.pump();
    await drag.up();
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/Docs/Taxes/a.txt'), isNotNull);
  });

  testWidgets('a change on the server refreshes the open folder', (tester) async {
    h = await AppHarness.create(tester);
    h.liveEvents = true;
    docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    await h.pump(tester, location: '/browse/${docs.id}');
    h.server.seedFile(h.account!, docs.id, 'new.txt', [1]);
    h.server.emit('node.changed', {'space_id': h.account!.spaceId, 'node_id': 'x', 'op': 'node_created', 'seq': 1});
    await tester.pump(const Duration(milliseconds: 350));
    await tester.pumpAndSettle();
    expect(find.text('new.txt'), findsOneWidget);
  });
}
```

O último teste liga os eventos reais do falso (`liveEvents`); como o `EventStream` usa `Timer` para o tempo de inatividade, o teste termina com o widget desmontado pelo próprio `testWidgets`, o que para o fluxo no `dispose` do provedor. Imports omitidos: os da Task 15, mais `dart:convert`, `package:flutter/gestures.dart` e `package:sfm_core/platform.dart`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_app && flutter test test/screens/browse_test.dart`
Expected: FAIL (a tela é o esqueleto da Task 15).

- [ ] **Step 3: Implement the browser, its dialogs, the drop and share handling, and the shell additions**

Conforme a interface; chaves nos ARB e `make apps-generate`. O diálogo de renomear seleciona o nome sem a extensão. A tela marca `currentFolderProvider` ao abrir e o limpa ao sair.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd apps/shared/sfm_app && flutter test`
Expected: PASS (`browse_test.dart` com 13 testes, e os anteriores).

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add the folder browser with selection, menus, moves, uploads and shares"
```

---

### Task 19: Detalhe do arquivo e prévias

**Files:**
- Modify: `apps/shared/sfm_app/lib/src/screens/file/file_detail_screen.dart`, `file/tabs.dart`
- Create: `apps/shared/sfm_app/lib/src/screens/file/details_tab.dart`, `versions_tab.dart`, `tag_editor.dart`
- Create: `apps/shared/sfm_app/lib/src/preview/preview_spec.dart`, `preview_builders.dart`, `legacy_material_scope.dart`, `image_preview.dart`, `pdf_preview.dart`, `audio_preview.dart`, `video_preview.dart`, `text_preview.dart`, `markdown_preview.dart`, `code_preview.dart`, `other_preview.dart`
- Modify: os dois ARB
- Test: `apps/shared/sfm_app/test/preview_spec_test.dart`, `apps/shared/sfm_app/test/screens/file_detail_test.dart`

**Interfaces:**
- Consumes: `fileProvider` (Task 17); `filesRepositoryProvider` com `previewText`, `localCopy`, `versions`, `restoreVersion`, `setFavorite`, e `tagsRepositoryProvider` (Task 11); `transferManagerProvider` (Task 12); `fileDetailTabsProvider`, `FileRouteArgs`, `fileBadgeBuildersProvider` (Task 15); `childrenProvider` e a lista do navegador (Task 18); `SfmChip` com tom `ai` (Task 14).
- Produces:
  ```dart
  enum PreviewKind { image, pdf, audio, video, text, markdown, code, none }

  class PreviewSpec {
    const PreviewSpec(this.kind, {this.language}); // == and hashCode
    final PreviewKind kind;
    final String? language; // re_highlight language name, for code
  }

  /// By MIME first, then by name: image/* (but image/svg+xml is code "xml"), application/pdf, audio/*, video/*;
  /// .md and .markdown are markdown; known code extensions and names (Dockerfile, Makefile) are code;
  /// application/json, xml and yaml are code; other text/* is text; everything else none.
  PreviewSpec previewSpecOf(SfmFile file);

  class PreviewRequest {
    const PreviewRequest({this.page, this.position, this.language});
    final int? page; // from the route, PDF only
    final Duration? position; // from the route, audio and video
    final String? language;
  }

  typedef PreviewBuilder = Widget Function(BuildContext context, SfmFile file, PreviewRequest request);

  /// One builder per kind. Tests replace the plugin-backed ones (PDF, audio, video).
  final previewBuildersProvider = Provider<Map<PreviewKind, PreviewBuilder>>(...);

  /// Gives widgets from packages that still use package:flutter/material.dart (flutter_markdown_plus, video_player)
  /// the old Theme and MaterialLocalizations, mapped from ours by MaterialUiCompatibilityBridge. The only place
  /// in the app with `// ignore: deprecated_member_use`.
  class LegacyMaterialScope extends StatelessWidget {
    const LegacyMaterialScope({super.key, required this.child});
  }
  ```
  - `/file/:nodeId`: cabeçalho com nome, insígnias, favorito (`Key('file.favorite')`), Baixar e Abrir com; abas de `fileDetailTabsProvider` num `TabBar` (a de `FileRouteArgs.tab`, ou a primeira se o id não existe); `FileRouteArgs` disponível às abas por `FileRouteArgs.of`. A partir de 900 px, a lista da pasta do arquivo à esquerda (a mesma do navegador) e o detalhe à direita.
  - Prévias: imagem com `InteractiveViewer` (zoom até 8×) sobre `Image.network` da URL assinada; PDF com `PdfViewer.uri(contentUrl, initialPageNumber: page ?? 1)`; áudio com audioplayers (`setSourceUrl`, depois `seek(position)`; tocar/pausar e barra de posição); vídeo com `VideoPlayerController.networkUrl(contentUrl)`, `initialize`, `seekTo(position)`, `VideoPlayer` e controles, dentro de `LegacyMaterialScope` — no Linux não há reprodutor que cumpra a regra de licença, e a prévia de vídeo mostra `previewUnavailableOnPlatform`, a miniatura e Abrir com; texto com `previewText` (1 MiB) em `SelectableText` monoespaçado (`Key('preview.text')`), com `previewTruncated` quando cortado; Markdown com `MarkdownBody(data:, selectable: true)` dentro de `LegacyMaterialScope`; código com re_highlight (`githubTheme` ou `githubDarkTheme` conforme o brilho) em `SelectableText.rich` (`Key('preview.code')`); outros formatos com `fileNoPreview`, os metadados e os botões Abrir com (`Key('file.openWith')`: `localCopy` e `PlatformServices.openWith`) e Baixar.
  - Detalhes: local, tamanho, tipo, modificado (data no cliente, senão `updated_at`), adicionado, versão; tags num `TagEditor`: tags do usuário como `SfmChip` com remoção; tags da IA como `SfmChip(tone: ai, icon: Icons.auto_awesome)` com `tagAiTooltip`, também removíveis (o servidor as marca rejeitadas); um campo para acrescentar (`Key('tags.add')`). A troca manda a lista inteira com as fontes (`TagsRepository.setFileTags`).
  - Versões: a lista (mais nova primeiro), `versionCurrent` na atual, `versionRestore` nas outras.

Chaves ARB:

| Chave | en | pt |
|---|---|---|
| `fileNoPreview` | No preview for this kind of file. | Não há prévia para este tipo de arquivo. |
| `previewTruncated` | Showing the first {size}. | Mostrando os primeiros {size}. |
| `previewUnavailableOnPlatform` | Video can't play inside the app on this system. Open it with another app. | O vídeo não toca dentro do app neste sistema. Abra com outro app. |
| `actionOpenWith` | Open with… | Abrir com… |
| `actionFavorite` | Add to favorites | Adicionar aos favoritos |
| `actionPlay` | Play | Reproduzir |
| `actionPause` | Pause | Pausar |
| `detailsPath` | Location | Local |
| `detailsSize` | Size | Tamanho |
| `detailsType` | Type | Tipo |
| `detailsModified` | Modified | Modificado |
| `detailsCreated` | Added | Adicionado |
| `detailsVersion` | Version | Versão |
| `detailsTags` | Tags | Tags |
| `tagAddHint` | Add a tag | Adicionar tag |
| `tagAiTooltip` | Applied by the AI | Aplicada pela IA |
| `versionLabel` | Version {number} | Versão {number} |
| `versionCurrent` | Current | Atual |
| `versionRestore` | Restore this version | Restaurar esta versão |

- [ ] **Step 1: Write the failing tests**

`apps/shared/sfm_app/test/preview_spec_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

SfmFile named(String name, String mime) => SfmFile(id: 'f', spaceId: 's', parentId: 'p', name: name, path: '/$name',
    size: 1, mime: mime, sha256: 'x', versionId: 'v', versionNo: 1, createdAt: DateTime.utc(2026), updatedAt: DateTime.utc(2026),
    favorite: false, tags: const [], contentUrl: Uri.parse('http://nas.local/c'));

void main() {
  test('previews are chosen by type, then by name', () {
    const code = PreviewKind.code;
    final cases = <(String, String), PreviewSpec>{
      ('photo.jpg', 'image/jpeg'): const PreviewSpec(PreviewKind.image),
      ('logo.svg', 'image/svg+xml'): const PreviewSpec(code, language: 'xml'),
      ('contract.pdf', 'application/pdf'): const PreviewSpec(PreviewKind.pdf),
      ('call.m4a', 'audio/mp4'): const PreviewSpec(PreviewKind.audio),
      ('clip.mp4', 'video/mp4'): const PreviewSpec(PreviewKind.video),
      ('README.md', 'text/plain'): const PreviewSpec(PreviewKind.markdown),
      ('main.py', 'text/x-python'): const PreviewSpec(code, language: 'python'),
      ('app.dart', 'application/octet-stream'): const PreviewSpec(code, language: 'dart'),
      ('data.json', 'application/json'): const PreviewSpec(code, language: 'json'),
      ('Dockerfile', 'text/plain'): const PreviewSpec(code, language: 'dockerfile'),
      ('notes.txt', 'text/plain; charset=utf-8'): const PreviewSpec(PreviewKind.text),
      ('archive.zip', 'application/zip'): const PreviewSpec(PreviewKind.none),
      ('report.docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'): const PreviewSpec(PreviewKind.none),
    };
    cases.forEach((input, expected) => expect(previewSpecOf(named(input.$1, input.$2)), expected, reason: input.$1));
  });
}
```

`apps/shared/sfm_app/test/screens/file_detail_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  testWidgets('the route chooses the tab', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', utf8.encode('one'));
    h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', utf8.encode('two'));
    await h.pump(tester, location: '/file/${a.id}?tab=versions');
    for (final text in ['Version 2', 'Current', 'Version 1']) {
      expect(find.text(text), findsOneWidget, reason: text);
    }
  });

  testWidgets('text preview shows the start of the file and says when it is cut', (tester) async {
    final h = await AppHarness.create(tester);
    final big = h.server.seedFile(h.account!, h.account!.rootId, 'big.txt', List.filled(1048577, 0x61));
    await h.pump(tester, location: '/file/${big.id}');
    expect(find.byKey(const Key('preview.text')), findsOneWidget);
    expect(find.text('Showing the first 1.0 MB.'), findsOneWidget);
  });

  testWidgets('markdown preview renders inside the legacy scope', (tester) async {
    final h = await AppHarness.create(tester);
    final md = h.server.seedFile(h.account!, h.account!.rootId, 'README.md', utf8.encode('# Title\n\nSome *text*.'), mime: 'text/markdown');
    await h.pump(tester, location: '/file/${md.id}');
    expect(find.byType(LegacyMaterialScope), findsOneWidget);
    expect(find.textContaining('Title'), findsWidgets);
    expect(tester.takeException(), isNull);
  });

  testWidgets('code preview highlights by extension', (tester) async {
    final h = await AppHarness.create(tester);
    final py = h.server.seedFile(h.account!, h.account!.rootId, 'main.py', utf8.encode('def f():\n    return 1\n'), mime: 'text/x-python');
    await h.pump(tester, location: '/file/${py.id}');
    final code = tester.widget<SelectableText>(find.byKey(const Key('preview.code')));
    expect(code.textSpan!.children!.length, greaterThan(1));
  });

  testWidgets('pdf and media previews receive the page and the position from the route', (tester) async {
    final h = await AppHarness.create(tester);
    final pdf = h.server.seedFile(h.account!, h.account!.rootId, 'c.pdf', utf8.encode('%PDF-1.4'), mime: 'application/pdf');
    final video = h.server.seedFile(h.account!, h.account!.rootId, 'v.mp4', [0, 0, 0, 24], mime: 'video/mp4');
    final seen = <PreviewKind, PreviewRequest>{};
    PreviewBuilder capture(PreviewKind kind) => (context, file, request) {
          seen[kind] = request;
          return const SizedBox();
        };
    final builders = [previewBuildersProvider.overrideWith((ref) => {
          for (final kind in PreviewKind.values) kind: capture(kind),
        })];
    await h.pump(tester, location: '/file/${pdf.id}?page=3', extra: builders);
    await h.pump(tester, location: '/file/${video.id}?t=754000', extra: builders);
    expect(seen[PreviewKind.pdf]!.page, 3);
    expect(seen[PreviewKind.video]!.position, const Duration(milliseconds: 754000));
  });

  testWidgets('on Linux a video falls back to open with', (tester) async {
    debugDefaultTargetPlatformOverride = TargetPlatform.linux;
    addTearDown(() => debugDefaultTargetPlatformOverride = null);
    final h = await AppHarness.create(tester);
    final video = h.server.seedFile(h.account!, h.account!.rootId, 'v.mp4', [0, 0, 0, 24], mime: 'video/mp4');
    await h.pump(tester, location: '/file/${video.id}');
    expect(find.text("Video can't play inside the app on this system. Open it with another app."), findsOneWidget);
    expect(find.byKey(const Key('file.openWith')), findsOneWidget);
  });

  testWidgets('other formats open with the platform', (tester) async {
    final h = await AppHarness.create(tester);
    final zip = h.server.seedFile(h.account!, h.account!.rootId, 'archive.zip', [80, 75, 3, 4], mime: 'application/zip');
    await h.pump(tester, location: '/file/${zip.id}');
    expect(find.text('No preview for this kind of file.'), findsOneWidget);
    await tester.runAsync(() async {
      await tester.tap(find.byKey(const Key('file.openWith')));
      for (var i = 0; i < 100 && h.platform.openedWith.isEmpty; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
    });
    expect(h.platform.openedWith.single, endsWith('archive.zip'));
  });

  testWidgets('restoring an old version makes it current', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', utf8.encode('one'));
    h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', utf8.encode('two'));
    await h.pump(tester, location: '/file/${a.id}?tab=versions');
    await tester.tap(find.text('Restore this version'));
    await tester.pumpAndSettle();
    expect(find.text('Version 3'), findsOneWidget);
    expect(utf8.decode(h.server.contentOf(a.id)!), 'one');
  });

  testWidgets('details show size and type, mark AI tags and add a tag', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', List.filled(1536, 0x61));
    await h.api().tags.setFileTags(a.id, [ApiTagInput(name: 'reajuste', source: ApiTagSource.ai)]);
    await h.pump(tester, location: '/file/${a.id}?tab=details');
    expect(find.text('1.5 KB'), findsOneWidget);
    expect(find.text('text/plain'), findsOneWidget);
    expect(find.byTooltip('Applied by the AI'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('tags.add')), 'aluguel');
    await tester.testTextInput.receiveAction(TextInputAction.done);
    await tester.pumpAndSettle();
    expect((await h.api().files.file(a.id)).tags.map((t) => (t.name, t.source)),
        [('reajuste', ApiTagSource.ai), ('aluguel', ApiTagSource.user)]);
  });

  testWidgets('the favorite button toggles the favorite', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    await h.pump(tester, location: '/file/${a.id}');
    await tester.tap(find.byKey(const Key('file.favorite')));
    await tester.pumpAndSettle();
    expect((await h.api().files.file(a.id)).favorite, isTrue);
  });

  testWidgets('wide screens show the folder list beside the detail', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    h.server.seedFile(h.account!, h.account!.rootId, 'b.txt', [2]);
    await h.pump(tester, location: '/file/${a.id}', size: const Size(1440, 900));
    expect(find.text('b.txt'), findsOneWidget);
    expect(find.text('Preview'), findsOneWidget);
  });
}
```

O `seedFile` com o mesmo nome cria a versão 2 do mesmo nó (Task 5). Imports omitidos: os da Task 15, mais `dart:convert`, `package:flutter/foundation.dart` e `package:sfm_api/models.dart`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd apps/shared/sfm_app && flutter test test/preview_spec_test.dart test/screens/file_detail_test.dart`
Expected: FAIL de compilação (`previewSpecOf`, `previewBuildersProvider`, `LegacyMaterialScope` não existem).

- [ ] **Step 3: Implement the detail screen, the tabs and the previews**

Conforme a interface; chaves nos ARB e `make apps-generate`. `legacy_material_scope.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
import 'package:material_ui/material_ui.dart';

class LegacyMaterialScope extends StatelessWidget {
  const LegacyMaterialScope({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) =>
      // flutter_markdown_plus 1.0.12 and video_player 2.14.1 still use package:flutter/material.dart; remove
      // this scope when they move to material_ui.
      // ignore: deprecated_member_use
      MaterialUiCompatibilityBridge(child: child);
}
```

As linguagens registradas no re_highlight são só as do mapa de `previewSpecOf` (não `builtinAllLanguages`, que pesa no pacote). Os players são liberados no `dispose` das prévias.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd apps/shared/sfm_app && flutter test`
Expected: PASS (`preview_spec_test.dart` 1, `file_detail_test.dart` 11, e os anteriores). O teste de Markdown confirma o que "A verificar no início" deixou para a execução: o tema e as localizações chegam aos widgets do Material antigo.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add the file detail with previews, details, tags and versions"
```

---

### Task 20: Lixeira, envios, ajustes e administração de usuários

**Files:**
- Modify: `apps/shared/sfm_app/lib/src/screens/trash/trash_screen.dart`, `transfers/transfers_screen.dart`, `settings/settings_screen.dart`, `admin/users_screen.dart`
- Create: `apps/shared/sfm_app/lib/src/screens/settings/servers_section.dart`, `sessions_section.dart`, `downloads_section.dart`, `apps/shared/sfm_app/lib/src/screens/admin/user_dialogs.dart`
- Modify: `apps/shared/sfm_app/lib/src/providers.dart`, os dois ARB
- Test: `apps/shared/sfm_app/test/screens/trash_transfers_settings_admin_test.dart`

**Interfaces:**
- Consumes: `NodesRepository.trashed`, `restore`, `purge` (Task 11); `TransferManager` (Task 12); `SettingsController`, `ServerConnectionController`, `SessionController`, `apiProvider` (`auth.sessions`, `auth.revokeSession`, `admin.*`) e `serverInfoProvider` (Task 10); `adminSectionsProvider` (Task 15); `messageForError` (Task 16).
- Produces:
  ```dart
  // lib/src/providers.dart gains:
  final trashProvider = FutureProvider<SfmPage<SfmNode>>(...);
  final sessionsProvider = FutureProvider<List<SfmSession>>(...);
  final usersProvider = FutureProvider<List<SfmUser>>(...); // every page
  ```
  - `/trash`: cada item com Restaurar (`Key('trash.restore.<id>')`) e Excluir para sempre (`Key('trash.purge.<id>')`, com diálogo de confirmação `trashPurgeConfirm`); `trashEmpty` sem itens.
  - `/transfers`: uma linha por transferência com nome, barra de progresso (`bytesDone / bytesTotal`), `transferProgress` e o estado; botões conforme o estado: Pausar e Cancelar (fila ou andamento), Retomar (pausada), Tentar de novo (falhou), Abrir com (download concluído); "Limpar concluídos". O motivo de uma falha: `upload_stalled`/`download_stalled` → `transferStalled`, `upload_too_large` → `transferTooLarge`, `name_conflict` → `errorNameConflict`, outro → `errorGeneric`.
  - `/settings`: Tema (Sistema, Claro, Escuro) e Idioma (Sistema, English, Português (Brasil)) em `SegmentedButton`; Arquivos baixados (`settingsDownloadsUsage` com `formatBytes`; limite em 256 MiB, 1 GiB, 4 GiB ou 16 GiB; Limpar); Servidores (o atual marcado; tocar troca; Esquecer com confirmação; Adicionar servidor → `/connect?add=1`); Sessões (a atual como `sessionThisDevice`, as outras com Encerrar sessão); abaixo de 600 px e para admins, as entradas de `adminSectionsProvider`; Sair; Sobre (`aboutVersions` com a versão do app e a do servidor).
  - `/admin/users`: a lista (nome, e-mail, papel, `userDisabled`), botão "Novo usuário" (nome, e-mail, senha, papel) e, ao tocar num usuário, a edição (papel, conta ativa, nova senha). `last_admin` → `adminLastAdmin`; `email_taken` → `adminEmailTaken`.

Chaves ARB:

| Chave | en | pt |
|---|---|---|
| `trashEmpty` | The trash is empty. | A lixeira está vazia. |
| `actionRestore` | Restore | Restaurar |
| `actionDeleteForever` | Delete forever | Excluir para sempre |
| `trashPurgeConfirm` | Delete "{name}" forever? This cannot be undone. | Excluir "{name}" para sempre? Não dá para desfazer. |
| `transfersEmpty` | No transfers. | Nenhuma transferência. |
| `transferQueued` | Waiting | Na fila |
| `transferPaused` | Paused | Pausado |
| `transferCompleted` | Done | Concluído |
| `transferCanceled` | Canceled | Cancelado |
| `transferFailed` | Failed: {reason} | Falhou: {reason} |
| `transferProgress` | {done} of {total} | {done} de {total} |
| `transferStalled` | no progress after several tries | sem avanço depois de várias tentativas |
| `transferTooLarge` | the file is larger than the server accepts | o arquivo é maior do que o servidor aceita |
| `actionResume` | Resume | Retomar |
| `transfersClear` | Clear finished | Limpar concluídos |
| `settingsTheme` | Theme | Tema |
| `themeSystem` | System | Sistema |
| `themeLight` | Light | Claro |
| `themeDark` | Dark | Escuro |
| `settingsLanguage` | Language | Idioma |
| `languageSystem` | System | Sistema |
| `languageEnglish` | English | English |
| `languagePortuguese` | Português (Brasil) | Português (Brasil) |
| `settingsDownloads` | Downloaded files | Arquivos baixados |
| `settingsDownloadsUsage` | {used} of {limit} | {used} de {limit} |
| `actionClear` | Clear | Limpar |
| `settingsServers` | Servers | Servidores |
| `settingsAddServer` | Add server | Adicionar servidor |
| `actionForget` | Forget | Esquecer |
| `settingsSessions` | Sessions | Sessões |
| `sessionThisDevice` | This device | Este aparelho |
| `sessionRevoke` | End session | Encerrar sessão |
| `settingsAbout` | About | Sobre |
| `aboutVersions` | App {app} · Server {server} | App {app} · Servidor {server} |
| `adminUserCreate` | New user | Novo usuário |
| `fieldRole` | Role | Papel |
| `roleAdmin` | Administrator | Administrador |
| `roleUser` | User | Usuário |
| `userDisabled` | Disabled | Desativado |
| `userAccountActive` | Account enabled | Conta ativa |
| `fieldNewPassword` | New password | Nova senha |
| `adminLastAdmin` | The server needs at least one active administrator. | O servidor precisa de pelo menos um administrador ativo. |
| `adminEmailTaken` | This email is already in use. | Este e-mail já está em uso. |

- [ ] **Step 1: Write the failing test**

`apps/shared/sfm_app/test/screens/trash_transfers_settings_admin_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  testWidgets('trash restores one item and deletes another forever after confirming', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    final b = h.server.seedFile(h.account!, h.account!.rootId, 'b.txt', [2]);
    await h.api().nodes.trash(a.id);
    await h.api().nodes.trash(b.id);
    await h.pump(tester, location: '/trash');
    await tester.tap(find.byKey(Key('trash.restore.${a.id}')));
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/a.txt'), isNotNull);
    await tester.tap(find.byKey(Key('trash.purge.${b.id}')));
    await tester.pumpAndSettle();
    expect(find.text('Delete "b.txt" forever? This cannot be undone.'), findsOneWidget);
    await tester.tap(find.text('Delete forever').last);
    await tester.pumpAndSettle();
    expect(find.text('The trash is empty.'), findsOneWidget);
  });

  testWidgets('a stalled upload shows why and can be retried', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/transfers');
    h.server.offline = true;
    await tester.container().read(transferManagerProvider).uploadFiles(
        [PickedFile(path: '${h.dir.path}/a.txt', name: 'a.txt', size: 3, modified: DateTime.utc(2023))], parentId: h.account!.rootId);
    await tester.pump(const Duration(seconds: 63)); // 2 + 4 + 8 + 16 + 32 s of retries
    await tester.pumpAndSettle();
    expect(find.text('Failed: no progress after several tries'), findsOneWidget);
    h.server.offline = false;
    await tester.tap(find.text('Try again'));
    await tester.pump();
    expect(tester.container().read(transferManagerProvider).current.single.status,
        isIn([TransferStatus.queued, TransferStatus.running]));
  });

  testWidgets('theme and language change at once and are kept', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/settings');
    await tester.tap(find.text('Dark'));
    await tester.pumpAndSettle();
    expect(tester.widget<MaterialApp>(find.byType(MaterialApp)).themeMode, ThemeMode.dark);
    await tester.tap(find.text('Português (Brasil)'));
    await tester.pumpAndSettle();
    expect(find.text('Início'), findsOneWidget);
    expect((await h.cache.setting('settings.theme'), await h.cache.setting('settings.locale')), ('dark', 'pt'));
  });

  testWidgets('downloaded files show their usage and can be cleared', (tester) async {
    final h = await AppHarness.create(tester);
    await tester.runAsync(() async {
      final path = await h.cache.downloadTarget('server-1', 'f1', 'v1', 'a.bin');
      File(path).writeAsBytesSync(List.filled(1536, 1));
      await h.cache.recordDownload('server-1', 'f1', 'v1', 1536);
    });
    await h.pump(tester, location: '/settings');
    expect(find.text('1.5 KB of 1.0 GB'), findsOneWidget);
    await tester.runAsync(() async => tester.tap(find.text('Clear')));
    await tester.pumpAndSettle();
    expect(find.text('0 B of 1.0 GB'), findsOneWidget);
  });

  testWidgets('sessions mark this device and end another one', (tester) async {
    final h = await AppHarness.create(tester);
    final laptop = SfmApi(baseUrl: h.baseUrl, tokens: MemoryTokenStore(), adapter: h.server.adapter());
    await laptop.auth.login(email: h.account!.email, password: SfmFakeServer.defaultPassword, deviceName: 'Laptop', platform: ApiPlatform.linux);
    await h.pump(tester, location: '/settings');
    await tester.scrollUntilVisible(find.text('Laptop'), 200);
    expect(find.text('This device'), findsOneWidget);
    await tester.tap(find.text('End session'));
    await tester.pumpAndSettle();
    expect(find.text('Laptop'), findsNothing);
    await expectLater(laptop.auth.me(), throwsA(isA<SfmApiException>()));
    laptop.close();
  });

  testWidgets('adding a server goes to the connect page', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/settings');
    await tester.scrollUntilVisible(find.text('Add server'), 200);
    await tester.tap(find.text('Add server'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/connect?add=1');
  });

  testWidgets('an admin creates a user and cannot demote the last admin', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/admin/users');
    await tester.tap(find.text('New user'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('user.name')), 'Bob');
    await tester.enterText(find.byKey(const Key('user.email')), 'bob@example.com');
    await tester.enterText(find.byKey(const Key('user.password')), '12345678');
    await tester.tap(find.text('Create'));
    await tester.pumpAndSettle();
    expect(find.text('bob@example.com'), findsOneWidget);
    await tester.tap(find.text('admin@example.com'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('User').last);
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(find.text('The server needs at least one active administrator.'), findsOneWidget);
  });
}
```

O segundo teste avança o relógio do `testWidgets` pelas esperas da Task 12 (`2 + 4 + 8 + 16 + 32` s); o envio nunca lê o arquivo, porque a criação já falha. Imports omitidos: os da Task 15, mais `dart:io` e `package:sfm_core/platform.dart`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd apps/shared/sfm_app && flutter test test/screens/trash_transfers_settings_admin_test.dart`
Expected: FAIL (as quatro telas são esqueletos).

- [ ] **Step 3: Implement the four screens**

Conforme a interface; chaves nos ARB e `make apps-generate`. Os campos do diálogo de usuário têm as chaves `user.name`, `user.email`, `user.password` e `user.newPassword`; o papel é um `SegmentedButton` com `roleAdmin` e `roleUser`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd apps/shared/sfm_app && flutter test`
Expected: PASS (7 testes neste arquivo, e os anteriores).

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(apps): add the trash, transfers, settings and user administration screens"
```

---

### Task 21: Projeto Android mínimo e o teste de integração no emulador

**Files:**
- Create (por `flutter create`, depois editados): `apps/android/` inteiro
- Create: `apps/android/lib/main.dart`, `apps/android/lib/android_platform_services.dart`, `apps/android/lib/gallery_main.dart`
- Modify: `apps/android/pubspec.yaml`, `apps/android/analysis_options.yaml`, `apps/android/android/app/build.gradle.kts`, `apps/android/android/app/src/main/AndroidManifest.xml`
- Create: `apps/android/android/app/src/main/kotlin/com/syvoray/sfm/MainActivity.kt` (movido do pacote que o `flutter create` gera)
- Modify: `apps/pubspec.yaml` (membro `android`), `Makefile`, `apps/README.md`
- Test: `apps/android/test/android_platform_services_test.dart`, `apps/android/integration_test/app_flow_test.dart`, `apps/android/integration_test/two_page_pdf.dart`

**Interfaces:**
- Consumes: `runSfm` (Task 15); `PlatformServices`, `UnsupportedBackgroundTransfers`, `FakePlatformServices`, `PickedFile`, `defaultSecureStorage` (Tasks 8 e 10); `SfmGalleryApp` (Task 14); `SfmFakeServer.serve` (Task 3); todas as telas (Tasks 16 a 20).
- Produces:
  ```dart
  // apps/android/lib/android_platform_services.dart — minimal; P10 replaces the class (contract §6.2).
  class AndroidPlatformServices implements PlatformServices {
    AndroidPlatformServices(); // touches no channel
    // platform: android; capabilities: all false (transfers run in the app, in the foreground);
    // incomingShares: empty; pickFiles: file_picker (copies into the cache with a stream, real paths;
    // size and modified time read from the copy); pickFolder and pickSaveLocation: null;
    // openWith: open_file (StateError with the plugin's message unless ResultType.done);
    // revealInFileManager: UnsupportedError; backgroundTransfers: UnsupportedBackgroundTransfers();
    // ensureMicrophonePermission: false (voice notes are P09, the permission P10); notify: nothing.
  }
  ```
  - Projeto `sfm_android`, id e `namespace` `com.syvoray.sfm`, nome exibido `SFM`, `MainActivity` em `kotlin/com/syvoray/sfm/` com `package com.syvoray.sfm` (para o P10: `<kotlin-dir>` = `com/syvoray/sfm`, `<kotlin-package>` = `com.syvoray.sfm`).
  - `main.dart` é só `void main() => runSfm(AndroidPlatformServices());`; `gallery_main.dart` é só `void main() => runApp(const SfmGalleryApp());` (a galeria roda com `flutter run -t lib/gallery_main.dart`).
  - Alvos `make apps-build-android` (`flutter build apk --release`, assinado com a chave de depuração como no modelo) e `make apps-integration-android` (`flutter test integration_test/app_flow_test.dart -d $(ANDROID_DEVICE)`, padrão `emulator-5554`). `android` entra em `APPS_FLUTTER` (testes) e as suas pastas `lib`, `test` e `integration_test` no `dart format` de `apps-analyze`.

- [ ] **Step 1: Criar o projeto**

```bash
cd apps
flutter create --platforms=android --org com.syvoray --project-name sfm_android --empty --no-pub android
rm -f android/test/widget_test.dart
```

Expected: `apps/android/android/app/build.gradle.kts` com `applicationId = "com.syvoray.sfm_android"` e `MainActivity.kt` em `apps/android/android/app/src/main/kotlin/com/syvoray/sfm_android/` (ver "Fatos verificados" do P10). Acrescente `- android` à lista `workspace:` de `apps/pubspec.yaml`.

- [ ] **Step 2: Write the failing tests**

`apps/android/test/android_platform_services_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  test('constructing the services needs no binding and touches no channel', () {
    expect(AndroidPlatformServices.new, returnsNormally);
  });

  test('the minimal Android services pick files and transfer in the foreground', () async {
    final services = AndroidPlatformServices();
    final c = services.capabilities;
    expect(services.platform, SfmPlatform.android);
    expect((c.dragAndDrop, c.folderUpload, c.backgroundTransfers, c.shareIntake, c.revealInFileManager, c.saveAs),
        (false, false, false, false, false, false));
    expect((await services.pickFolder(), await services.pickSaveLocation('a.txt')), (null, null));
    expect(services.backgroundTransfers, isA<UnsupportedBackgroundTransfers>());
    expect(await services.incomingShares.isEmpty, isTrue);
  });
}
```

`apps/android/integration_test/two_page_pdf.dart` (cabeçalho SPDX): `List<int> twoPagePdf()`, um PDF de duas páginas escrito à mão ("Page one", "Page two", Helvetica, 200×200 pt), com os deslocamentos da tabela `xref` calculados. É o algoritmo que define o arquivo, por isso vai aqui por inteiro; o mesmo documento, gerado em Python com os mesmos passos, tem 844 bytes e foi lido como duas páginas pelo pypdf 6.19.0 (modo estrito) e pelo MuPDF:

```dart
List<int> twoPagePdf() {
  String stream(String body) => '<< /Length ${body.length} >>\nstream\n$body\nendstream';
  final objects = <String>[
    '<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Kids [3 0 R 5 0 R] /Count 2 >>',
    for (final (contents, text) in [(4, 'Page one'), (6, 'Page two')]) ...[
      '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 7 0 R >> >> /Contents $contents 0 R >>',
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
```

`apps/android/integration_test/app_flow_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

Future<void> _forgetEverything() async {
  final docs = await getApplicationDocumentsDirectory();
  for (final name in ['sfm.sqlite', 'sfm.sqlite-wal', 'sfm.sqlite-shm']) {
    final file = File('${docs.path}/$name');
    if (file.existsSync()) file.deleteSync();
  }
  await defaultSecureStorage.deleteAll();
}

Future<void> _until(WidgetTester tester, bool Function() condition) async {
  for (var i = 0; i < 300 && !condition(); i++) {
    await tester.pump(const Duration(milliseconds: 100));
  }
  expect(condition(), isTrue, reason: 'condition not met within 30 s');
}

Future<void> _menu(WidgetTester tester, String nodeId, String action) async {
  await tester.tap(find.byKey(Key('node.menu.$nodeId')));
  await tester.pumpAndSettle();
  await tester.tap(find.text(action).last);
  await tester.pumpAndSettle();
}

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('first run over plain HTTP: connect, set up, upload, preview, rename, favorite, trash, restore, sign out', (tester) async {
    final server = SfmFakeServer();
    final base = await server.serve(); // http://127.0.0.1:<port>, inside the emulator
    addTearDown(server.close);
    await _forgetEverything();
    final tmp = await getTemporaryDirectory();
    final notes = File('${tmp.path}/notes.txt')..writeAsStringSync('first line\nsecond line\n');
    final pdf = File('${tmp.path}/two-pages.pdf')..writeAsBytesSync(twoPagePdf());
    final services = FakePlatformServices()
      ..pickFilesResults.add([
        PickedFile(path: notes.path, name: 'notes.txt', size: notes.lengthSync(), modified: DateTime.utc(2023, 5, 1)),
        PickedFile(path: pdf.path, name: 'two-pages.pdf', size: pdf.lengthSync(), modified: DateTime.utc(2023, 5, 2)),
      ]);

    await runSfm(services);
    await tester.pumpAndSettle();

    await tester.tap(find.text('HTTP'));
    await tester.pumpAndSettle();
    expect(find.textContaining('without encryption'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('connect.address')), '127.0.0.1:${base.port}');
    await tester.tap(find.byKey(const Key('connect.submit')));
    await tester.pumpAndSettle();

    await tester.enterText(find.byKey(const Key('setup.name')), 'Ana');
    await tester.enterText(find.byKey(const Key('setup.email')), 'ana@example.com');
    await tester.enterText(find.byKey(const Key('setup.password')), 'correct horse battery staple');
    await tester.tap(find.byKey(const Key('setup.submit')));
    await tester.pumpAndSettle();
    expect(find.text('Recent'), findsOneWidget);
    expect(find.text('Not encrypted'), findsOneWidget);

    await tester.tap(find.text('Files'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Upload files'));
    await tester.pumpAndSettle();
    final ana = server.accountByEmail('ana@example.com')!;
    await _until(tester, () => server.nodeAt(ana, '/notes.txt') != null && server.nodeAt(ana, '/two-pages.pdf') != null);
    expect(server.nodeAt(ana, '/notes.txt')!.clientMTime, DateTime.utc(2023, 5, 1));
    final notesId = server.nodeAt(ana, '/notes.txt')!.id;
    final pdfId = server.nodeAt(ana, '/two-pages.pdf')!.id;

    await tester.pumpAndSettle();
    await tester.tap(find.text('notes.txt'));
    await tester.pumpAndSettle();
    expect(find.textContaining('first line'), findsOneWidget);
    await tester.tap(find.byKey(const Key('file.favorite')));
    await tester.pumpAndSettle();

    GoRouter.of(tester.element(find.byType(Scaffold).first)).go('/file/$pdfId?page=2');
    await tester.pumpAndSettle();
    expect(find.byType(PdfViewer), findsOneWidget);
    expect(tester.takeException(), isNull);

    GoRouter.of(tester.element(find.byType(Scaffold).first)).go('/browse/root');
    await tester.pumpAndSettle();
    await _menu(tester, notesId, 'Rename');
    await tester.enterText(find.byType(TextField).last, 'notes-2023.txt');
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(server.nodeAt(ana, '/notes-2023.txt'), isNotNull);

    await _menu(tester, notesId, 'Move to trash');
    expect(server.nodeAt(ana, '/notes-2023.txt'), isNull);
    GoRouter.of(tester.element(find.byType(Scaffold).first)).go('/trash');
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(Key('trash.restore.$notesId')));
    await tester.pumpAndSettle();
    expect(server.nodeAt(ana, '/notes-2023.txt'), isNotNull);

    await tester.tap(find.text('Settings'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Sign out'), 200);
    await tester.tap(find.text('Sign out'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('login.submit')), findsOneWidget);
  });
}
```

Imports omitidos: `dart:convert`, `dart:io`, `package:flutter_test/flutter_test.dart`, `package:go_router/go_router.dart`, `package:integration_test/integration_test.dart`, `package:material_ui/material_ui.dart`, `package:path_provider/path_provider.dart`, `package:pdfrx/pdfrx.dart`, `package:sfm_api/testing.dart`, `package:sfm_app/sfm_app.dart`, `package:sfm_core/platform.dart`, `package:sfm_core/providers.dart`, `package:sfm_core/sfm_core.dart`, `package:sfm_core/testing.dart`, `package:sfm_android/android_platform_services.dart`, `two_page_pdf.dart`.

- [ ] **Step 3: Run the unit test to verify it fails**

Run: `cd apps/android && flutter test test/android_platform_services_test.dart`
Expected: FAIL de compilação (`android_platform_services.dart` não existe e o `pubspec.yaml` ainda é o do modelo).

- [ ] **Step 4: Pubspec, Gradle, manifesto, `MainActivity` e os serviços**

`apps/android/pubspec.yaml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: sfm_android
description: The SFM app for Android. Only the platform services and native configuration live here.
publish_to: none
version: 0.1.0+1
resolution: workspace

environment:
  sdk: ^3.14.0
  flutter: ">=3.50.0"

dependencies:
  flutter:
    sdk: flutter
  sfm_app:
    path: ../shared/sfm_app
  sfm_core:
    path: ../shared/sfm_core
  sfm_ui:
    path: ../shared/sfm_ui
  file_picker: 13.4.1
  material_ui: 1.11.1
  open_file: 4.0.0

dev_dependencies:
  flutter_test:
    sdk: flutter
  integration_test:
    sdk: flutter
  flutter_lints: 6.0.0
  go_router: 18.1.4
  path_provider: 2.1.6
  pdfrx: 3.1.0
  sfm_api:
    path: ../shared/sfm_api

flutter:
  uses-material-design: true
```

`apps/android/analysis_options.yaml`: o cabeçalho e `include: ../analysis_options.yaml`.

Em `apps/android/android/app/build.gradle.kts`, `namespace` e `applicationId` passam a `"com.syvoray.sfm"`. Mova `MainActivity.kt` para `app/src/main/kotlin/com/syvoray/sfm/`, com o cabeçalho SPDX em comentário `//` e `package com.syvoray.sfm` (o corpo continua `class MainActivity : FlutterActivity()`), e apague o diretório antigo.

`apps/android/android/app/src/main/AndroidManifest.xml`: o do modelo da 3.50.1 (ver "Fatos verificados") com o cabeçalho SPDX em comentários XML depois da declaração `<?xml version="1.0" encoding="utf-8"?>`, mais `<uses-permission android:name="android.permission.INTERNET" />` antes de `<application>`; em `<application>`, `android:label="SFM"`, `android:allowBackup="false"` (tokens não saem do aparelho num backup) e `android:usesCleartextTraffic="true"` com o comentário `<!-- SFM servers on a home network often speak plain HTTP. The app decides which addresses are local and warns before using HTTP (isLocalAddress in sfm_core); the native players must not block those connections. P10 replaces this with a network security config. -->`; e, em `<queries>`, ao lado do `PROCESS_TEXT`, `<intent><action android:name="android.intent.action.VIEW" /><data android:mimeType="*/*" /></intent>` para o "abrir com".

`lib/main.dart`, `lib/gallery_main.dart` e `lib/android_platform_services.dart` conforme a interface, com o cabeçalho. Para o seletor, `FilePicker.pickFiles()` quando `allowMultiple`, senão `FilePicker.pickFile()`; itens sem `path` (cópia que falhou) são descartados.

No `Makefile`, troque a linha `APPS_FLUTTER` da Task 1 pela primeira abaixo e acrescente o resto:

```make
APPS_FLUTTER := shared/sfm_core shared/sfm_ui shared/sfm_app android
APPS_FORMAT := $(APPS_SHARED) android/lib android/test android/integration_test
ANDROID_DEVICE ?= emulator-5554

.PHONY: apps-build-android apps-integration-android

apps-build-android:
	cd apps/android && $(FLUTTER) build apk --release

apps-integration-android:
	cd apps/android && $(FLUTTER) test integration_test/app_flow_test.dart -d $(ANDROID_DEVICE)
```

e, em `apps-analyze`, troque `$(APPS_SHARED)` por `$(APPS_FORMAT)` no `dart format`.

Run: `cd apps && flutter pub get && cd android && flutter test test/android_platform_services_test.dart`
Expected: PASS, 2 testes.

- [ ] **Step 5: Build and run the integration test on an emulator**

```bash
make apps-build-android
"$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager" "system-images;android-34;google_apis;arm64-v8a" "emulator"
"$ANDROID_HOME/cmdline-tools/latest/bin/avdmanager" create avd -n sfm34 -k "system-images;android-34;google_apis;arm64-v8a"
"$ANDROID_HOME/emulator/emulator" -avd sfm34 -no-window -no-audio &
adb wait-for-device && make apps-integration-android
```

Expected: o APK em `apps/android/build/app/outputs/flutter-apk/app-release.apk` (o primeiro build baixa o NDK pelo Gradle e os binários do SQLite e do PDFium pelos ganchos); `All tests passed!` no teste de integração. A imagem `arm64-v8a` é a do Mac de Apple Silicon; o CI usa `x86_64` (Task 22). Sem `cmdline-tools` no SDK, instale-os pelo SDK Manager do Android Studio.

- [ ] **Step 6: Commit**

```bash
git add -A && make check-headers
git commit -s -m "feat(android): add the minimal Android app, its platform services and the emulator flow test"
```

---

### Task 22: CI dos apps, `make ci`, o passo novo do `smoke.sh` e as imagens de referência

**Files:**
- Create: `.github/workflows/apps.yml`
- Create: `apps/shared/sfm_api/tool/api_smoke.dart`
- Create: `apps/shared/sfm_ui/dart_test.yaml`, `apps/shared/sfm_ui/test/reference/gallery_reference_test.dart`
- Create: `apps/shared/sfm_app/dart_test.yaml`, `apps/shared/sfm_app/test/reference/screens_reference_test.dart`
- Create (gerado pelos testes): `apps/shared/sfm_ui/test/reference/*.png`, `apps/shared/sfm_app/test/reference/*.png`
- Modify: `infra/scripts/smoke.sh`, `.github/workflows/repo.yml`, `Makefile` (`ci`, `shellcheck`, `apps-reference-images`), `apps/README.md`, `CONTRIBUTING.md`

**Interfaces:**
- Consumes: todos os alvos `make apps-*` (Tasks 1, 2, 9, 15, 21); `smoke.sh` com `$api`, `$admin_email`, `$admin_password` e `fail` (P01, P02A; linha 14 de "A verificar no início"); `loadReferenceFonts` (Task 13); `AppHarness` (Task 15).
- Produces:
  - Workflow `apps` (GitHub Actions), com filtro de caminho `apps/**`, `api/**`, `Makefile` e o próprio arquivo, e `workflow_dispatch`: job `check` (Java 17, Flutter de `apps/.fvmrc`; `apps-bootstrap`, `apps-check-generated`, `apps-analyze`, `apps-test`; em falha, sobe `apps/shared/*/test/failures/` como artefato), job `android` (`apps-build-android`) e job `android-integration` (KVM liberado, emulador API 34 `x86_64` `google_apis` pela `android-emulator-runner`, `make apps-integration-android`). O passo que instala o Flutter é o mesmo nos três (o P10 o reusa): `subosito/flutter-action@v2` com `flutter-version-file: apps/.fvmrc` e `cache: true`.
  - `apps/shared/sfm_api/tool/api_smoke.dart`: o cliente Dart contra a pilha de verdade, lendo `SFM_SMOKE_URL`, `SFM_SMOKE_EMAIL` e `SFM_SMOKE_PASSWORD`; imprime `dart api smoke ok` e sai com 0, ou `dart api smoke failed: <passo>: <erro>` e sai com 1.
  - Passo novo do `smoke.sh` (número N+1, depois do último existente): roda a ferramenta acima com o admin que o P02A criou.
  - `make apps-reference-images`: grava as imagens de referência (fontes reais) de `sfm_ui` e `sfm_app`; elas não são comparadas em `apps-test` (tag `reference`).
  - `make ci` acrescenta, antes de `smoke`: `apps-bootstrap apps-check-generated apps-analyze apps-test apps-build-android`. `make shellcheck` passa a incluir `apps/tool/*.sh apps/tool/tests/*.sh`.
  - O Compose não muda: o contrato §3.5 não dá serviço ao P08.

- [ ] **Step 1: Write the failing smoke step**

Em `infra/scripts/smoke.sh`, logo antes de `echo "SMOKE PASS"`, com N+1 no lugar do número:

```bash
echo "N+1. the Dart API client of the apps against the stack (tokens, tus, content, events)"
command -v dart >/dev/null || fail "dart is required (install Flutter as apps/README.md says)"
( cd "$root/apps/shared/sfm_api" \
  && SFM_SMOKE_URL="$api" SFM_SMOKE_EMAIL="$admin_email" SFM_SMOKE_PASSWORD="$admin_password" \
     dart run tool/api_smoke.dart ) || fail "the Dart API client"
```

Run: `make smoke`
Expected: os passos anteriores passam e o novo falha com `SMOKE FAIL: the Dart API client` (a ferramenta não existe).

- [ ] **Step 2: Implement `tool/api_smoke.dart`**

Passos, cada um com um nome que vai na mensagem de falha: `probe` (`SfmApi.probe`: `api_version` v1 e `files` em `features`); `login` (aparelho `dart-smoke`, plataforma `cli`); `folder` (`spaces().first.rootId`, cria `Dart smoke <instante UTC em ISO 8601 sem ":">`); `events` (inicia `api.events()` e espera um `node.changed` da pasta em até 10 s, criando uma subpasta depois de conectado); `upload` (307.200 bytes gerados, `i % 251`, com `chunkSize` de 131.072: três `PATCH`; o resultado tem `fileId`); `content` (`readRange` dos 16 primeiros bytes e `downloadTo` num diretório temporário, comparados byte a byte); `refresh` (duas `SfmApi` com o mesmo `MemoryTokenStore`, tokens gravados com `accessExpiresAt` no passado, `me()` nas duas ao mesmo tempo: as duas respondem, pela tolerância de 60 s do servidor); `trash` (lixeira e restauração da pasta); `logout` (depois dele, `me()` com o token antigo falha com `unauthenticated`). A senha só entra por variável de ambiente, nunca por argumento, e nunca é impressa.

Run: `cd apps && flutter pub get && cd .. && make smoke`
Expected: `dart api smoke ok` no passo novo e `SMOKE PASS` no fim.

- [ ] **Step 3: Reference images**

`apps/shared/sfm_ui/dart_test.yaml` e `apps/shared/sfm_app/dart_test.yaml` (com o cabeçalho SPDX):

```yaml
tags:
  reference:
    description: Reference images with real fonts, written by make apps-reference-images and never compared.
```

`apps/shared/sfm_ui/test/reference/gallery_reference_test.dart`: `@Tags(['reference'])`, `loadReferenceFonts()` em `setUpAll`, e a galeria nos dois temas a 1200×2200, montada com um `pump()` (não `pumpAndSettle()`, pelo indicador ocupado que gira sem fim, como no teste de regressão da Task 14) e gravada em `gallery_light.png` e `gallery_dark.png` deste diretório.

`apps/shared/sfm_app/test/reference/screens_reference_test.dart`: `@Tags(['reference'])`, `loadReferenceFonts()`, o `AppHarness` com uma coleção de exemplo (pastas `Documentos`, `Fotos`, `Trabalho`; arquivos `contrato-aluguel.pdf`, `reuniao-12-11.m4a` com pipeline `processing`, `vistoria.mp4`, `notas.md`), e uma imagem por tela e formato: `home_phone_light.png`, `home_phone_dark.png` (390×844), `browse_phone_light.png`, `connect_http_phone_light.png`, `login_phone_dark.png`, `file_details_desktop_light.png`, `file_details_desktop_dark.png` e `browse_grid_desktop_light.png` (1440×900), todas em português (`settings.locale` = `pt` no cache antes de montar).

No `Makefile`:

```make
.PHONY: apps-reference-images

apps-reference-images:
	cd apps/shared/sfm_ui && $(FLUTTER) test --tags reference --update-goldens
	cd apps/shared/sfm_app && $(FLUTTER) test --tags reference --update-goldens
```

Run: `make apps-reference-images && make apps-test`
Expected: as dez imagens gravadas; `apps-test` continua verde e não roda a tag `reference`. Abra as imagens: são o material para o dono reagir à identidade visual (spec §14.2).

- [ ] **Step 4: Workflows, `make ci` and docs**

`.github/workflows/apps.yml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: apps
on:
  push:
    branches: [main]
    paths: ["apps/**", "api/**", "Makefile", ".github/workflows/apps.yml"]
  pull_request:
    paths: ["apps/**", "api/**", "Makefile", ".github/workflows/apps.yml"]
  workflow_dispatch:
permissions:
  contents: read
jobs:
  check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-java@v6
        with:
          distribution: temurin
          java-version: "17"
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - run: make apps-bootstrap
      - run: make apps-check-generated
      - run: make apps-analyze
      - run: make apps-test
      - if: failure()
        uses: actions/upload-artifact@v7
        with:
          name: golden-failures
          path: apps/shared/*/test/failures/
          if-no-files-found: ignore
  android:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-java@v6
        with:
          distribution: temurin
          java-version: "17"
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - run: make apps-bootstrap
      - run: make apps-build-android
  android-integration:
    runs-on: ubuntu-latest
    timeout-minutes: 45
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-java@v6
        with:
          distribution: temurin
          java-version: "17"
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - name: Enable KVM
        run: |
          echo 'KERNEL=="kvm", GROUP="kvm", MODE="0666", OPTIONS+="static_node=kvm"' | sudo tee /etc/udev/rules.d/99-kvm4all.rules
          sudo udevadm control --reload-rules
          sudo udevadm trigger --name-match=kvm
      - run: make apps-bootstrap
      - uses: reactivecircus/android-emulator-runner@v2
        with:
          api-level: 34
          arch: x86_64
          target: google_apis
          disable-animations: true
          script: make apps-integration-android ANDROID_DEVICE=emulator-5554
```

Em `.github/workflows/repo.yml`, no job `smoke`, antes de `make smoke`: os passos `actions/setup-java@v6` (temurin 17), `subosito/flutter-action@v2` (mesmos parâmetros) e `run: make apps-bootstrap` (o passo novo do `smoke.sh` roda o cliente Dart).

No `Makefile`, acrescente à lista de `ci`, antes de `smoke`, `apps-bootstrap apps-check-generated apps-analyze apps-test apps-build-android`, e ao `shellcheck` os caminhos `apps/tool/*.sh apps/tool/tests/*.sh`.

`apps/README.md`: o que cada alvo `apps-*` faz; como rodar o app (`cd apps/android && flutter run`) e a galeria (`flutter run -t lib/gallery_main.dart`); onde estão as imagens de referência e como regravá-las; o teste de integração num emulador. `CONTRIBUTING.md`: pré-requisitos dos apps (Flutter na versão de `apps/.fvmrc`, Java 17, Android SDK) e a regra de que `make ci` agora precisa deles.

- [ ] **Step 5: Run the full local gate**

Run: `make actionlint && git add -A && make ci`
Expected: `actionlint` sem achados nos três workflows; `make ci` com código 0: os alvos do P01 e do P02, `apps-bootstrap` (`flutter 3.50.1 ok`), `apps-check-generated` sem diferenças, `apps-analyze` com `No issues found!`, `apps-test` verde, `apps-build-android` com o APK, e `SMOKE PASS` com `dart api smoke ok` no passo novo.

- [ ] **Step 6: Commit**

```bash
git add -A && make check-headers
git commit -s -m "ci(apps): add the apps workflow, the Dart client smoke step and reference images"
```

---

## Pendências de interface

O que este plano precisou e o contrato não dá, onde ele se afasta do contrato, e o que presume de outros planos. Cada linha diz o que muda se a outra parte decidir diferente.

1. **material_ui (Flutter 3.50).** O contrato fala em "Material 3"; na 3.50 o Material saiu do framework para o pacote material_ui, com tipos próprios. `sfm_ui` e `sfm_app` importam `package:material_ui/material_ui.dart`; os dois pacotes que ainda usam o Material antigo (flutter_markdown_plus e video_player) ficam dentro de `LegacyMaterialScope`. O P09 e o P10 devem importar material_ui, não `package:flutter/material.dart`.
2. **`sfm_ui` depende de `flutter_test`** (dependência normal, não só de desenvolvimento), para exportar `package:sfm_ui/testing.dart` (comparador tolerante de imagens e fontes de referência) aos testes do `sfm_app` e do P09.
3. **Fachada `SfmApi`.** Além dos grupos do contrato (`auth`, `nodes`, `files`, `tags`, `admin`), `TusUploader` (`uploads`) e `EventStream` (`events()`), a fachada tem `serverInfo()`, `probe()`, `resolve()`, `sessionEnded` e os tipos `AuthTokens`, `TokenStore`, `MemoryTokenStore`, `SfmApiException`, `SfmErrorKind`, `SessionEndReason`, `TusUpload`, `SfmServerEvent`. Os tipos gerados levam o prefixo `Api` (`ApiFile`, `ApiPlatform`…) para não colidir com `dart:io`; o P09 acrescenta os seus grupos no mesmo estilo.
4. **Provedores além dos do contrato (§6.2):** `appVersionProvider`, `clockProvider`, `apiAdapterProvider` e `tokenStoreFactoryProvider` (o servidor falso e o relógio nos testes), em `sfm_core`; `routerProvider`, `childrenProvider`, `nodeProvider`, `fileProvider`, `filesListProvider`, `trashProvider`, `sessionsProvider`, `usersProvider`, `browseViewProvider`, `currentFolderProvider` e `previewBuildersProvider`, internos ao `sfm_app`. `settingsControllerProvider` é um `AsyncNotifierProvider` (os ajustes vêm do cache).
5. **Pontos de extensão.** As formas são as do contrato. Os valores padrão do P08: `fileBadgeBuildersProvider` já traz `pipelineBadge` (o estado do pipeline do P02B como insígnia simples, com ícone parado, como a tarefa do P08 pede; o contrato marca esse estado como do P09, e o P09, Task 10, tira `pipelineBadge` da lista e põe a sua insígnia no lugar, de modo que depois dele há um dono só); `shellStatusBuildersProvider` já traz o indicador de "sem criptografia" e o de "sem conexão", e o P09 acrescenta o da origem da IA depois deles; `searchSubmitHandlerProvider` abre um diálogo de tela cheia, não uma rota (o P08 não tem rota de busca). As abas recebem a rota por `FileRouteArgs.of(context)`, já que o construtor de `FileDetailTab` só recebe `(BuildContext, SfmFile)`.
6. **Insígnias no navegador. Resolvido:** o P02 parte A (Task 13, contrato §4.5) põe em cada arquivo de `GET /v1/nodes/{id}/children` o campo `file`, o mesmo `File` de `GET /v1/files/{id}`. `SfmNode.file` o carrega (Tasks 8 e 11), e o navegador mostra as insígnias de `fileBadgeBuildersProvider` sobre ele, sem pedido a mais (Task 18), como as listas de `GET /v1/files` e o detalhe.
7. **Data das pastas.** `CreateFolderRequest` não tem `client_mtime`: num envio de pasta, a estrutura e as datas dos arquivos são preservadas, mas a data de cada pasta é a de criação no servidor (pedido ao P02).
8. **`AndroidPlatformServices` mora em `apps/android/lib/`**, como o contrato §6.2 diz, e não em `sfm_core` (a tarefa do P08 a lista entre as coisas de `sfm_core`). Ela usa file_picker 13.4.1 e open_file 4.0.0 (a mesma versão do P10). **Aviso ao P10, resolvido:** file_selector_android 0.5.2+11 lê o arquivo escolhido inteiro para a memória antes de copiá-lo (`new byte[size]`, com o tamanho como `int`), o que derruba o app com vídeos grandes; a cópia do android_file_picker 2.2.1 é por fluxo. O P10 (Task 7) mantém o file_picker como seletor do Android (`androidFilePickers`) e usa o file_selector só no iOS e no desktop.
9. **Regra de endereço local** (`isLocalAddress`, Task 10): IPv4 privado (10/8, 172.16/12, 192.168/16), loopback, link-local, 100.64/10; IPv6 `::1`, fc00::/7, fe80::/10; nomes sem ponto; `.local`, `.lan`, `.home.arpa`, `.internal`. Cabe dentro do que o P10 libera no iOS e no macOS (todo IP literal, nomes sem ponto, `.local` e esses três domínios). Um nome público que resolve para IP privado (`nas.example.com`) não é local para o app, nem para o ATS.
10. **Vídeo no Linux e no Windows. Resolvido no P10.** O video_player não tem implementação para Linux nem Windows. No Windows, o P10 (Task 11) acrescenta `video_player_win` 3.3.2 (BSD-3-Clause, Media Foundation do sistema) ao projeto `windows`, com um teste que o prende. No Linux, todo reprodutor disponível usa a libmpv do sistema, que o Debian distribui sob GPL-3+, ou a libmdk, de licença comercial; a prévia de vídeo ali é a miniatura e "abrir com" (Task 19), e o P10 registra a limitação na documentação de distribuição (Task 16 dele). Áudio funciona nas cinco plataformas pelo audioplayers (GStreamer do sistema no Linux, LGPL por ligação dinâmica, como a spec §4 permite; o P10 instala os cabeçalhos do GStreamer nos builds de Linux e o deb depende das bibliotecas).
11. **HTTP no Android. Resolvido no P10.** O manifesto mínimo usa `android:usesCleartextTraffic="true"` para os reprodutores nativos alcançarem um servidor HTTP na rede local; o P10 troca pelo `network_security_config.xml` dele (Task 7 do P10), com o mesmo efeito.
12. **`runSfm`.** Inicializa o binding antes de qualquer membro de `PlatformServices` e abre o cache (`DriftLocalCache.open`, arquivo `sfm.sqlite` no diretório de documentos do app). Os construtores de plataforma não tocam canal (o teste da Task 21 prende isso no Android).
13. **Armazenamento seguro.** `defaultSecureStorage` usa `MacOsOptions(usesDataProtectionKeychain: false)` (pedido do P10); os tokens ficam em `sfm.tokens.<serverId>`.
14. **Verificação de licença dos pacotes Dart.** O P08 conferiu cada licença à mão (ver "Fatos verificados") e não acrescenta um verificador automático: o `check-pub-licenses.sh` é do P10 (Task 1 dele), que lê o `apps/pubspec.lock` deste plano.
15. **Imagens de referência e imagens de regressão.** As de regressão (galeria, fonte de teste) são comparadas em todo `apps-test` com até 0,5 % de pixels diferentes; as de referência (fontes reais, telas em português) só são gravadas por `make apps-reference-images` e não entram na comparação, porque a renderização de fontes muda entre sistemas.
16. **Verificador de licenças do P10 e o pacote `html`. Resolvido no P10.** O `html` 0.15.7, que o video_player traz, sai como `unknown` na API do pub.dev; o LICENSE dele é MIT (ver "Fatos verificados"). O `apps/tool/license-overrides.txt` do P10 (Task 1 dele) traz a linha `html MIT` (e a `console MIT`, de uma dependência do msix do P10), com a origem citada, e o teste do verificador confere que ela existe.
17. **`check-license-headers.sh`.** Se o drift não aplicar o `preamble` do build_runner (Task 9), o P08 acrescenta a marca `GENERATED CODE - DO NOT MODIFY BY HAND` às aceitas pelo script do P01, com um caso novo no teste dele.

## Fora do escopo

- Tudo que depende das APIs do P04 ao P07: busca, Perguntar, insights, notas de texto e de voz, origem da IA, assistente e administração da IA, uso e orçamento, fila, índice e taxonomia (P09). O campo "Busque ou pergunte" existe e chama o ponto de extensão.
- Rótulos traduzidos das categorias da taxonomia (P09): o P08 não mostra categoria.
- Os projetos `ios`, `macos`, `windows` e `linux`, a versão completa do `android` (compartilhar para o app, transferências em segundo plano, notificações, microfone), empacotamento, assinatura e releases (P10).
- Envio de pasta inteira no Android: o sistema não dá uma árvore com datas; `pickFolder` devolve `null` e `folderUpload` é falso. O código de pasta inteira fica pronto para o desktop do P10.
- Modo offline completo: só listas e metadados vistos e arquivos baixados ficam no aparelho (spec §14.2).
- Espaços compartilhados (spec §3, não-objetivos): o app mostra só o espaço pessoal.
- Tela de importação: a API não tem rota de importação (o P02B a deixa no `sfm admin import`); a tela da fila (`/admin/queue`) é do P09.
- Edição de arquivos, sincronização de pastas, cliente web.
- Verificação automática de licenças dos pacotes Dart (P10, Task 1).
- Push e pull request: o plano termina com o branch `p08-apps-foundation` local e `make ci` verde.
