# SFM P10 — Apps: plataformas — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Entregar os cinco apps do SFM como produtos instaláveis: criar os projetos `ios`, `macos`, `windows` e `linux`, completar o `android`, implementar `PlatformServices` e `BackgroundTransfers` em cada um, configurar o que é nativo (permissões, HTTP em rede local, compartilhamento, arrastar e soltar, menu, janela), empacotar (AAB/APK, IPA, DMG, MSIX, AppImage/deb) e, numa tag de versão, anexar os pacotes pelo CI à release que o workflow do P11 cria (contrato §5), com assinatura guiada só por segredos.

**Architecture:** Cada projeto de plataforma continua fino: `main.dart` de uma linha, uma classe `<Plataforma>PlatformServices`, o diretório nativo e a configuração. O que é comum às cinco implementações mora num pacote Dart novo deste plano, `apps/shared/sfm_platform` (sem telas): seletores de arquivo, percurso de pasta, envio tus retomável sobre o plugin de transferência em segundo plano, notificações, abrir e revelar arquivos, as caixas de entrada de compartilhamento e de arrastar e soltar, e um único canal `com.syvoray.sfm/native` que fala com o pouco código nativo de cada plataforma. Só o arquivo `core_bridge.dart` conhece a forma dos tipos de `sfm_core`; o resto do pacote usa tipos próprios, então uma diferença de forma no P08 se corrige num lugar. Arquivos arrastados, comandos de menu e compartilhamentos chegam ao app pelo único fluxo de entrada do contrato, `incomingShares`. O empacotamento são scripts em `apps/tool/` chamados por alvos `make` e testados com pacotes falsos; os workflows só chamam esses alvos.

**Tech Stack:** Flutter e Dart na versão fixada pelo P08 em `apps/.fvmrc` (conferido contra os templates e o código do `flutter_tools` da tag 3.50.1 / Dart 3.14.0, estável em 2026-11-20; mínimo exigido pelas dependências abaixo: Flutter 3.47.0) · file_selector 1.1.0 (BSD-3-Clause; iOS e desktop) · file_picker 13.4.1 (MIT; o seletor do Android, que copia o arquivo escolhido para o cache com um fluxo; a versão do P08) · video_player_win 3.3.2 (BSD-3-Clause; Media Foundation do sistema; só no projeto `windows`, para a prévia de vídeo do P08) · background_downloader 9.6.6 (BSD-3-Clause; traz connectivity_plus, BSD-3-Clause) · flutter_local_notifications 23.0.3 (BSD-3-Clause; implementações Linux 9.0.0 e Windows 4.0.1, BSD-3-Clause) · open_file 4.0.0 (BSD-3-Clause; open_file_android 1.1.0, BSD-3-Clause) · dbus 0.8.1 (MPL-2.0, usado sem modificação) · path 1.9.1 (BSD-3-Clause) · xml 7.1.0 (MIT; só na biblioteca de testes `package:sfm_platform/testing.dart`) · `flutter_localizations`, `integration_test` e `flutter_test` do SDK e intl 0.20.3 (BSD-3-Clause; a versão do P08) · msix 3.18.0 (MIT, ferramenta de build do Windows) · gem xcodeproj 1.28.1 (MIT, ferramenta) · appimagetool e runtime tipo 2 do AppImage, build `continuous` fixado por SHA-256 (MIT, ferramentas) · programas do sistema chamados como processo separado: `dpkg-deb`, `hdiutil`, `codesign`, `security`, `xcrun notarytool`, `xcrun simctl`, `swiftc`, `cmake`, `adb`, `xvfb-run`, `pwsh`, `python3 -m http.server` (só no teste de fumaça), `ruby` com a biblioteca padrão (YAML e minitest) · GitHub Actions: `actions/checkout@v7`, `actions/setup-java@v6`, `actions/upload-artifact@v7`, `actions/download-artifact@v8`, `subosito/flutter-action@v2`, `reactivecircus/android-emulator-runner@v2`, e o `gh` que já vem nos runners (o mesmo `gh` anexa os pacotes à release que o workflow do P11 cria) · actionlint v1.7.12. Bibliotecas LGPL (GTK 3, GLib, libsecret e o GStreamer 1.0 que o audioplayers do P08 usa no Linux) entram só por ligação dinâmica com as do sistema e não vão dentro do deb nem do AppImage. No Linux, o `record` do P09 grava notas de voz chamando `parecord` e `pactl` (pulseaudio-utils) e `ffmpeg` do sistema como processos separados, sem ligação; o deb os recomenda e nenhum deles vai no pacote.

**Spec:** `docs/superpowers/specs/2026-11-22-sfm-design.md` — este plano implementa a linha P10 do §19: §14.1 (o que é de cada projeto de plataforma), os itens de plataforma do §14.2 (arrastar e soltar, menu e atalhos no desktop, pasta inteira com estrutura e datas, compartilhar para o app no celular, permissão de gravação de nota de voz), §14.4 (distribuição), §15.4 (a parte de apps do CI), §16 (HTTP em rede local com aviso; tokens no armazenamento seguro), §4 (regra de licenças) e §21 itens 6 e 8. Contrato: `docs/superpowers/plans/2026-11-22-sfm-plan-contract.md` §6.

## Global Constraints

Valem todas as do P01 (licença e cabeçalho SPDX, dependências permitidas, inglês em tudo que vai para o repositório, Conventional Commits com `-s`). Mais as deste plano:

- Todo arquivo-fonte novo (Dart, Kotlin, Swift, C, C++, shell, YAML, Ruby, CMake, XML, plist) começa com o cabeçalho SPDX de duas linhas do P01, na sintaxe de comentário do arquivo (em XML e plist, `<!-- SPDX-License-Identifier: Apache-2.0 -->` e `<!-- Copyright 2026 The Syvoray File Master Authors -->` logo depois da declaração `<?xml ...?>`). Arquivos gerados pelo `flutter create` que este plano não edita ficam como vieram; os que ele edita ganham o cabeçalho. Arquivos JSON (ARB) não têm comentário e ficam sem cabeçalho.
- Dependências permitidas: Apache-2.0, MIT, BSD, ISC, Zlib, MPL-2.0. LGPL só por ligação dinâmica com a biblioteca do sistema. Nada GPL ou AGPL ligado ao código; ferramentas GPL (`dpkg-deb`) só como processo separado no build.
- Textos que o usuário lê, em inglês e português do Brasil: no lado Dart, só nos ARB de `sfm_platform` gerados por `flutter gen-l10n` (contrato §6.4); no lado nativo, nos recursos de cada plataforma (`InfoPlist.strings`, `Localizable.strings`).
- Nomes: projetos `sfm_android`, `sfm_ios`, `sfm_macos`, `sfm_windows`, `sfm_linux`; id do app `com.syvoray.sfm` em todas as plataformas; nome exibido `SFM`; executável `sfm` (Linux), `sfm.exe` (Windows), `SFM.app` (macOS); canal nativo `com.syvoray.sfm/native`; App Group do iOS `group.com.syvoray.sfm`; esquema de URL `sfm`.
- Nenhum código de tela num projeto de plataforma nem em `sfm_platform`: nenhum `Widget` e nenhum import de `material_ui`, `flutter/material.dart` ou `flutter/widgets.dart` em código escrito à mão, salvo nos testes de integração. O arquivo gerado pelo `flutter gen-l10n` é a única exceção. O `main.dart` de cada plataforma é só `void main() => runSfm(<Plataforma>PlatformServices());`.
- Nada toca um canal de plataforma no construtor dos serviços: `main.dart` constrói a classe antes de `runSfm` inicializar o binding. Tudo que fala com a plataforma começa no primeiro uso.
- Este plano não altera `sfm_api`, `sfm_core`, `sfm_ui` nem `sfm_app`. O que faltar neles vai para "Pendências de interface".
- Nenhuma credencial no repositório: keystore, certificado, perfil de provisionamento, senha e chave de API entram só como segredo do CI, referenciado pelo nome, e chegam aos scripts como variáveis `SFM_*`. Nenhum script imprime o valor de uma delas. Todo build tem um caminho sem assinatura documentado, que roda quando os segredos faltam.
- HTTP sem TLS é aceito em rede local (spec §16). A configuração nativa só libera o transporte; decidir se um endereço é local e mostrar o aviso é do código compartilhado (P08). O que cada plataforma libera está em "Pendências de interface", para o P08 alinhar a sua regra.
- Todo build de iOS roda com `BYPASS_PERMISSION_IOSADDTOPHOTOLIBRARY=1` e `BYPASS_PERMISSION_IOSCHANGEPHOTOLIBRARY=1` no ambiente: o app nunca grava na fototeca, e sem isso o código de permissão do plugin de transferência obriga a declarar frases de uso da fototeca.
- Scripts de shell rodam no Bash 3.2 do macOS e passam no `shellcheck` sem avisos.
- Versões fixadas: as da seção Tech Stack, resolvidas em 2026-11-22. Só use outra se a fixada não resolver com o Flutter fixado pelo P08, e registre o motivo na mensagem do commit.
- O Flutter não está instalado na máquina em que este plano foi escrito e nenhum comando `flutter` ou `dart` foi executado. O que foi executado está em "Fatos verificados"; todo o resto que importa está em "A verificar no início" e é conferido na Task 1.
- Sem Xcode na máquina de desenvolvimento (spec §21 item 8): iOS e macOS são criados e configurados localmente, os testes de Swift sem Flutter (com o `swiftc` das Command Line Tools) e os de Ruby rodam localmente, mas os builds de iOS e macOS só rodam no CI (runner macOS) até o Xcode ser instalado. Nenhum passo exige a interface gráfica do Xcode.
- Trabalho no branch `p10-apps-platforms`, criado a partir de `main` com o P08 já integrado.

## Review Focus

Falhas que a spec implica e que mais provavelmente mordem quem usa. Cada linha aponta o teste que a prende.

1. **Envio grande com o app suspenso, o token de acesso vencido e a rede caindo no meio.** Esperado: o envio segue só com a URL de upload (sem `Authorization`), e um `PATCH` que falha é retomado do deslocamento que o servidor informa, sem recomeçar do zero nem marcar falha na primeira queda; depois de cinco tentativas seguidas sem avanço, falha com um código claro. Testes: `upload request carries the tus headers and no Authorization`, `a failed PATCH resumes from the offset the server reports`, `gives up after five attempts without progress and reports upload_stalled` e `a failure delivered after a restart resumes from metaData alone` (Task 3).
2. **Compartilhar para o app com ele fechado.** Esperado: os itens chegam uma vez quando o app fica pronto; nada se perde se o lado Dart ainda não está ouvindo, nada chega em dobro. Testes: `shares that arrived before start() are delivered once` e `batches wait for the first listener` (Task 5), `testDrainDeliversEachBatchOnce` do arnês Swift (Task 9), passo `share intent resolves to the app` de `android-share-smoke.sh` (Task 14).
3. **Pasta inteira com atalho em laço, lixo do sistema e entrada ilegível.** Esperado: estrutura e datas preservadas; links simbólicos não são seguidos; `.DS_Store`, `Thumbs.db` e `desktop.ini` ficam de fora; uma entrada ilegível é pulada e contada, não derruba o envio. Testes: `walkFolder keeps structure and modification times`, `walkFolder does not follow symbolic links`, `walkFolder skips junk and counts unreadable entries` (Task 2).
4. **Servidor em HTTP na rede local e o build de release não conecta.** Esperado: cada plataforma abre conexão sem TLS para um endereço local, inclusive pelas pilhas HTTP nativas que o plugin de transferência usa. Testes: `android manifest permits cleartext traffic` (Task 7), `ios Info.plist allows local networking and explains the prompt` (Task 8), `macos entitlements allow outgoing connections in Debug and Release` (Task 10) e o teste de fumaça `launches and reaches a plain-HTTP server`, rodado em modo profile em Android e desktop e em debug no simulador de iOS, que só roda debug (Task 14).
5. **Release sem segredos de assinatura (fork, ou antes de existirem as contas).** Esperado: cada job produz o artefato sem assinatura com o nome previsto, ou diz numa linha por que não há artefato; nunca falha com erro obscuro nem imprime segredo. Testes: `package-dmg.test.sh`, `package-deb.test.sh` e `package-appimage.test.sh` rodando sem variável de assinatura, e `signing-env.test.sh` (Task 13); `attach-release.test.sh`, em que a release ainda não existe e o script espera por ela sem criá-la, como o contrato §5 manda (Task 16); `workflows.test.sh` e `make actionlint` nos workflows (Tasks 15 e 16).

Outras bordas que os testes das tarefas já cobrem: arquivo de zero bytes e upload que o servidor já terminou (Task 3), o mesmo nome compartilhado duas vezes (Task 9), arquivo arrastado que sumiu antes de ser lido (Task 5), a janela do macOS que recebe o arraste pelo runtime do Objective-C e não por uma view sobre o Flutter (Task 10), estado de janela salvo com tamanho absurdo (Tasks 11 e 12), segredo incompleto ou que não é base64 (Task 13).

## Fatos verificados em 2026-11-22

Nenhum comando `flutter` ou `dart` foi executado. O que segue foi de fato conferido nesta máquina (macOS 27, Apple Silicon), num diretório descartável:

**Flutter e templates**

- **Versão estável:** o `releases_linux.json` oficial aponta 3.50.1 (Dart 3.14.0), publicada em 2026-11-20; antes dela vieram 3.50.0 (2026-11-11) e 3.47.9 (Dart 3.13.7).
- **Templates do `flutter create` na tag 3.50.1** (lidos de `packages/flutter_tools/templates/app`):
  - iOS: `AppDelegate.swift` é `class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate`, e os plugins são registrados em `didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge)` com `GeneratedPluginRegistrant.register(with: engineBridge.pluginRegistry)`. Existe `SceneDelegate.swift` (`class SceneDelegate: FlutterSceneDelegate`, vazio) e o `Info.plist` já traz `UIApplicationSceneManifest`. `IPHONEOS_DEPLOYMENT_TARGET = 15.0`; `SWIFT_VERSION = 5.0`. O alvo `Runner` tem as fases, nesta ordem: `Run Script`, `Sources`, `Frameworks`, `Resources`, `Embed Frameworks`, `Thin Binary`. Há três configurações: `Debug`, `Release`, `Profile`. `Flutter/Debug.xcconfig` e `Flutter/Release.xcconfig` só incluem `Generated.xcconfig`. `knownRegions` é `(en, Base)`.
  - macOS: `MainFlutterWindow: NSWindow` cria o `FlutterViewController` em `awakeFromNib` e chama `RegisterGeneratedPlugins(registry:)`. `Release.entitlements` só tem `com.apple.security.app-sandbox`; `DebugProfile.entitlements` tem sandbox, `cs.allow-jit` e `network.server`, e é o que as configurações `Debug` e `Profile` usam. Nenhum dos dois tem `network.client`. Nome e id do pacote ficam em `Runner/Configs/AppInfo.xcconfig` (`PRODUCT_NAME`, `PRODUCT_BUNDLE_IDENTIFIER`, `PRODUCT_COPYRIGHT`). `MACOSX_DEPLOYMENT_TARGET = 12.0`. O `MainMenu.xib` traz os menus do app, Edit, View, Window e Help (sem File). O grupo `Runner` do projeto tem o caminho `Runner`.
  - Android: Gradle em Kotlin DSL, `MainActivity : FlutterActivity()`, `signingConfig = signingConfigs.getByName("debug")` no build de release, Java e Kotlin em 17. O `.gitignore` do template já ignora `key.properties`, `**/*.jks` e `**/*.keystore`.
  - Linux: GTK 3; `linux/CMakeLists.txt` define `BINARY_NAME` e `APPLICATION_ID` e compila o runner com `-Wall -Werror` em C++14; `runner/my_application.cc` cria a janela com `gtk_window_set_default_size(window, 1280, 720)`, título com o nome do projeto, e só a mostra no sinal `first-frame`.
  - Windows: `runner/main.cpp` cria a janela com `Win32Window::Point origin(10, 10)` e `Win32Window::Size size(1280, 720)` e inicializa COM; `FlutterWindow::MessageHandler` repassa a mensagem a `HandleTopLevelWindowProc` e depois trata o resto; `windows/CMakeLists.txt` define `BINARY_NAME`.
  - O `main.dart` e o `pubspec.yaml` do template importam `package:material_ui/material_ui.dart` (dependência `material_ui ^1.1.0`), não mais `flutter/material.dart`.
- **Identificadores gerados** (`create_base.dart` na mesma tag): com `--org com.syvoray --project-name sfm_ios` o id sai `com.syvoray.sfmIos`; com `sfm_macos`, `com.syvoray.sfmMacos`; com `sfm_linux`, `com.syvoray.sfm_linux`; com `sfm_android`, `com.syvoray.sfm_android`; no Windows, um UUID novo a cada criação. Nenhum é `com.syvoray.sfm`: todo projeto precisa do ajuste de id que as tarefas trazem. Flags de `flutter create` usadas: `--platforms`, `--org`, `--project-name`, `--empty`, `--no-pub`.
- **Swift Package Manager** vem ligado por padrão no canal estável da 3.50.1 (`features.dart`: `enable-swift-package-manager`, `stable: enabledByDefault: true`); os templates de iOS e macOS saem com o pacote `FlutterGeneratedPluginSwiftPackage`.
- **Saídas de build** (`build_linux.dart` e `build_windows.dart` da tag): Linux em `build/linux/x64/release/bundle/<binário>`; Windows em `build/windows/x64/runner/Release`.

**Projetos Xcode, Swift e shell, executados**

- **gem xcodeproj 1.28.1** (MIT, exige Ruby ≥ 2.6.0) instalada num diretório descartável com o Ruby 2.6.10 do sistema abre os `project.pbxproj` de iOS e macOS renderizados a partir dos templates da 3.50.1. Os scripts `configure_project.rb` das Tasks 8, 9 e 10, rodados duas vezes seguidas sobre uma cópia, passam nos testes das mesmas tarefas (iOS: 5 testes, 42 asserções; macOS: 2 testes, 14 asserções). `Project#new_target(:app_extension, ...)` cria só `Debug` e `Release`; a configuração `Profile` precisa ser acrescentada à mão. `known_regions` é um atributo que aceita atribuição.
- **Guia oficial de extensões de app** (docs.flutter.dev, iOS app extensions): arrastar a fase "Embed Foundation Extensions" para cima de "Run Script" e manter o mesmo iOS mínimo no `Runner` e na extensão.
- **Swift 6.4.2 das Command Line Tools**, sem Xcode: `Shared/ShareInbox.swift` (só Foundation) com o arnês da Task 9 compila e passa; uma mutação que deixa de marcar o lote como entregue é pega por `testDrainDeliversEachBatchOnce`. `AppMenu.swift`, `DropWindow.swift` e `SystemAccess.swift` com o arnês da Task 10 compilam e passam.
- **`NSWindow` como destino de arraste:** `NSWindow` não declara `NSDraggingDestination` nos cabeçalhos, mas já responde a `draggingEntered:` e `performDragOperation:` pelo runtime. Uma subclasse que declara `NSDraggingDestination` tem os seus métodos chamados quando a chamada passa pelo runtime do Objective-C (como faz o AppKit). Sem declarar o protocolo, os métodos Swift não são vistos e o AppKit usa os do `NSWindow`: o teste da Task 10 chama pelo runtime e falha nessa mutação.
- **`hdiutil`**: `package-dmg.sh` da Task 13 gera `sfm-1.2.3-macos.dmg` a partir de um `SFM.app` falso, sem variável de assinatura; montada só para leitura, a imagem tem `SFM.app` e o atalho `Applications`. `version.sh`, `signing-env.sh` e `check-pub-licenses.sh`, com os testes das Tasks 13 e 1, passam no Bash 3.2.57 do macOS. `base64 --decode` funciona no macOS e devolve 1 para entrada inválida.
- **Mais scripts e testes da Task 13 em diante, no Bash 3.2.57:** `attach-release.test.sh` passa com um `gh` falso (espera, nunca chama `release create`, sobe com `--clobber`); `launch-smoke.test.sh` passa com um `flutter` falso que baixa a URL recebida do `python3 -m http.server` (o Python 3.12 imprime a porta escolhida para a porta 0); o seletor de simulador da Task 14 escolhe o iPhone do runtime iOS mais novo numa lista de exemplo; `workflows.test.sh` (Ruby 2.6.10 do sistema, YAML da biblioteca padrão) passa sobre os workflows das Tasks 15 e 16 e reprova seis mutações deles. O passo do `smoke.sh` da Task 16 passa contra um endpoint tus falso em Python que responde como o plano supõe e falha com `the final PATCH must name the created file in Sfm-File-Id` quando o cabeçalho falta. `bash -n` aceita todos os scripts de empacotamento; `package-deb.sh` e `package-appimage.sh` não rodaram (não há `dpkg-deb` nem Linux aqui). `sign_project.rb` com o seu teste: 2 runs, 11 assertions, sobre o projeto iOS já configurado pela Task 9.
- **Manifesto Android:** o `AndroidManifest.xml` e o `network_security_config.xml` da Task 7 passam no `xmllint` e o `aapt2` 37.0.0 os liga contra o `android.jar` da plataforma 36.1 (no ensaio, `${applicationName}` trocado por `android.app.Application` e um atributo `package` acrescentado, que o Gradle preenche no build real); `foregroundServiceType` resolve para `dataSync`.
- **Plists:** `plutil -lint` aprova o `Info.plist` do iOS (o do template 3.50.1 com os acréscimos da Task 8), `Runner.entitlements`, os `InfoPlist.strings` em `en` e `pt-BR`, o `Info.plist`, as entitlements e os `Localizable.strings` da extensão (Task 9), as duas entitlements e o `Info.plist` do macOS (Task 10) e o `ExportOptions.plist` da Task 13 preenchido com valores de exemplo. `plutil -extract <chave> raw -o - -` lê da entrada padrão.
- **Workflows:** `go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12` aprova os jobs da Task 15 (com um cabeçalho e um job no lugar dos do P08) e o `apps-release.yml` da Task 16.

**Pacotes (API do pub.dev e fonte de cada pacote)**

- Versão mais nova, licença detectada e plataformas: file_selector 1.1.0, BSD-3-Clause, as seis; background_downloader 9.6.6, BSD-3-Clause, Android, iOS, Linux, macOS, Windows, exige Flutter ≥ 3.47.0 e Dart ^3.13.0; flutter_local_notifications 23.0.3, BSD-3-Clause; flutter_local_notifications_linux 9.0.0 e _windows 4.0.1, BSD-3-Clause; open_file 4.0.0 e open_file_android 1.1.0, BSD-3-Clause; dbus 0.8.1, MPL-2.0; xml 7.1.0, MIT; msix 3.18.0, MIT; flutter_secure_storage 11.2.0, BSD-3-Clause; desktop_drop 0.9.2, Apache-2.0; window_manager 0.7.0, MIT, exige Flutter ≥ 3.50.0.
- **background_downloader 9.6.6:** `FileDownloader().enqueue(Task) → Future<bool>`, `cancelTaskWithId(String) → Future<bool>`, `Stream<TaskUpdate> get updates`, `start({doTrackTasks = true, markDownloadedComplete = true, doRescheduleKilledTasks = true, autoCleanDatabase = false})`, `configure({globalConfig, androidConfig, iOSConfig, desktopConfig})`, `configureNotificationForGroup(String group, {TaskNotification? running, complete, error, paused, canceled, bool progressBar = false, bool tapOpensFile = false, String groupNotificationId = ''})`, `TaskNotification(String title, String body)`; `Config.runInForeground` (bool, `Config.always` ou `Config.never`) e `Config.resourceTimeout` (`Duration`). `UploadTask.fromFile({required File file, taskId, required url, headers, httpRequestMethod, post, mimeType, group, updates, retries, priority, metaData, displayName, …})`, que grava `baseDirectory: BaseDirectory.root`, `directory` e `filename` a partir do caminho e sempre `allowPause: false`. `Updates.statusAndProgress`. `TaskStatusUpdate(task, status, [exception, responseBody, responseHeaders, responseStatusCode, mimeType, charSet])` e `TaskProgressUpdate(task, progress, [expectedFileSize = -1, networkSpeed, timeRemaining])`; `TaskHttpException(description, httpResponseCode)`. No envio binário (`post: 'binary'`): um cabeçalho `Range: bytes=N-` envia do byte N ao fim e não é repassado ao servidor (Android `UploadTaskRunner.kt`, iOS `BDPlugin.swift`, desktop `upload_isolate.dart`); o `Content-Type` é sempre o `mimeType` da tarefa; arquivo de zero bytes falha; respostas 200 a 206 contam como sucesso; no desktop o progresso é a fração do arquivo inteiro e `expectedFileSize` é o tamanho do arquivo. No Android: tarefas comuns do WorkManager têm limite de 9 minutos; `priority: 0` com notificação de progresso, Android 14+ e a permissão `RUN_USER_INITIATED_JOBS` usa o serviço de transferência iniciada pelo usuário (UIDT, sem limite; o manifesto do plugin já declara `UIDTJobService`); `Config.runInForeground` exige `FOREGROUND_SERVICE_DATA_SYNC` e o serviço `androidx.work.impl.foreground.SystemForegroundService` com `foregroundServiceType="dataSync"`. No iOS: mínimo 14.0, limite padrão de 4 horas por transferência, e com Swift Package Manager as variáveis de ambiente `BYPASS_PERMISSION_IOSADDTOPHOTOLIBRARY=1` e `BYPASS_PERMISSION_IOSCHANGEPHOTOLIBRARY=1` tiram do build o código de permissão da fototeca.
- **flutter_local_notifications 23.0.3:** `initialize({required InitializationSettings settings, onDidReceiveNotificationResponse, onDidReceiveBackgroundNotificationResponse})`, `show({required int id, String? title, String? body, NotificationDetails? notificationDetails, String? payload})`; `InitializationSettings({android, iOS, macOS, linux, windows, web})`; `AndroidInitializationSettings(String defaultIcon)`; `DarwinInitializationSettings({requestAlertPermission = true, requestSoundPermission = true, requestBadgePermission = true, …})`; `LinuxInitializationSettings({required String defaultActionName, …})`; `WindowsInitializationSettings({required String appName, required String appUserModelId, required String guid, String? iconPath})`; `AndroidNotificationDetails(channelId, channelName, {channelDescription, …})`; Android `requestNotificationsPermission()`. A implementação Linux fala D-Bus pelo pacote `dbus`.
- **file_selector 1.1.0:** `openFile(...) → Future<XFile?>`, `openFiles(...) → Future<List<XFile>>`, `getDirectoryPath(...) → Future<String?>`, `getSaveLocation({suggestedName, …}) → Future<FileSaveLocation?>` com `FileSaveLocation.path`.
- **open_file 4.0.0:** `OpenFile.open(String? filePath, {String? type, …}) → Future<OpenResult>`; `OpenResult({ResultType type = ResultType.done, String message = "done"})`; `ResultType { done, fileNotFound, noAppToOpen, permissionDenied, error }`. O manifesto de open_file_android 1.1.0 só acrescenta um `FileProvider`, sem permissão perigosa.
- **msix 3.18.0:** opções `display_name`, `publisher_display_name`, `identity_name`, `msix_version`, `publisher`, `logo_path`, `capabilities`, `languages`, `toast_activator`, `certificate_path`, `certificate_password`, `sign_msix`, `install_certificate`, `build_windows`, `output_path`, `output_name`, `store`, e as mesmas como argumentos de linha de comando (`--sign-msix`, `--build-windows`, `--certificate-path`, `--certificate-password`, `--publisher`, `--version`, `--output-path`, `--output-name`).
- **flutter_secure_storage 11.2.0** (README): no macOS, o chaveiro com proteção de dados exige `keychain-access-groups`, que exige perfil de provisionamento; `MacOsOptions(usesDataProtectionKeychain: false)` dispensa a permissão. No Android, o backup automático deve ficar desligado (`android:allowBackup="false"`). No Linux, precisa de `libsecret-1-dev` no build e `libsecret-1-0` no uso.
- **Pacotes do P08 e do P09 que pedem algo das plataformas** (conferido na API e nos arquivos do pub.dev e em packages.ubuntu.com, 2026-11-22): `video_player_win` 3.3.2, `license:bsd-3-clause`, `implements: video_player` só para Windows; `html` 0.15.7 (dependência do video_player 2.14.1), `license:unknown`, com o texto da licença MIT no LICENSE; `console` 4.1.0 (dependência do msix 3.18.0), `license:unknown`, com "The MIT License (MIT)" dentro de um bloco de código no LICENSE.md; no grafo dos pacotes fixados nos três planos dos apps (cada dependência transitiva pela versão mais nova), nenhum outro pacote sai sem licença permitida; com o `license-overrides.txt` da Task 1, o `check-pub-licenses.sh` do ensaio passa sobre um lock com `html`, `console` e `record` e recusa os dois primeiros sem ele; `audioplayers_linux` 4.3.0 exige no CMake `gstreamer-1.0`, `gstreamer-app-1.0` e `gstreamer-audio-1.0` por `pkg-config` (no Ubuntu, `libgstreamer1.0-dev` e `libgstreamer-plugins-base1.0-dev`); `record_linux` 2.2.0 captura com `parecord`, codifica com `ffmpeg` ao gravar em arquivo e usa `pactl` para os dispositivos; no Ubuntu 24.04 existem `libgstreamer1.0-0`, `libgstreamer-plugins-base1.0-0`, `gstreamer1.0-plugins-good`, `pulseaudio-utils` e `ffmpeg` com esses nomes (sem o sufixo `t64`). O `FilePicker` do file_picker 13.4.1 tem `static Future<List<PlatformFile>> pickFiles(...)` e `static Future<PlatformFile?> pickFile(...)`, e `PlatformFile.path` é nulo quando o arquivo não está no disco.
- **desktop_drop 0.9.2** só oferece a API de widget (`DropTarget`) e por isso não serve a um projeto de plataforma, que não pode ter widgets. **window_manager 0.7.0** depende de `material_ui` e exige Flutter 3.50; este plano não o usa.

**Plataformas e ferramentas**

- **App Transport Security** (documentação da Apple, `NSAllowsLocalNetworking` e `NSExceptionDomains`): a partir de iOS 17 e macOS 14, o ATS bloqueia conexões a endereços IP por padrão; `NSAllowsLocalNetworking = YES` libera nomes sem ponto, domínios `.local` e endereços IP. Nomes com ponto (por exemplo `nas.lan`) só entram por `NSExceptionDomains`.
- **GitHub Actions**, última versão de cada ação pela API de releases: `actions/checkout` v7.0.1, `actions/setup-java` v6.3.0, `actions/upload-artifact` v7.0.2, `actions/download-artifact` v8.0.2, `subosito/flutter-action` v2.23.0, `reactivecircus/android-emulator-runner` v2.38.0.
- **AppImage:** `AppImage/appimagetool` e `AppImage/type2-runtime` só publicam a release `continuous` (licença MIT); a API dá o SHA-256 de cada arquivo: `appimagetool-x86_64.AppImage` (build de 2026-11-06) `e8c1169c4af66c3184d7ee110713d4be04befe671fa358e2c1591ee840553b03`, `runtime-x86_64` (2026-10-19) `617aa77314d57c8b8e4fae9c3f0b35af7b30d5529cb69e98f64f92510ed98a46`.
- Os valores de teste de `notificationIdFor` (Task 4) foram calculados com FNV-1a de 32 bits em Python: `'upload:abc'` → 2018814934, `'upload:abd'` → 2069147791, `''` → 18652613.
- **Runners hospedados** (README do `actions/runner-images` e listas das imagens, lidos em 2026-11-22): `ubuntu-24.04` (= `ubuntu-latest`), `macos-26` (= `macos-latest`, arm64) e `windows-2025` (= `windows-latest`). A imagem Ubuntu 24.04 traz `xvfb`, `dpkg` 1.22.6, Ninja 1.13.2, `pkg-config` e Python 3.12.3; a macOS 26 arm64 traz Xcode 26.6 como padrão e Ruby 3.4.12.
- **Ações** (arquivo `action.yml` de cada versão, ou README): `subosito/flutter-action` v2.23.0 aceita `flutter-version-file` e lê um `.fvmrc` com `jq`, sem `yq`, em todos os sistemas; `reactivecircus/android-emulator-runner` v2.38.0 tem as entradas `api-level`, `target`, `arch`, `profile`, `emulator-options`, `disable-animations`, `script`, `working-directory`, `force-avd-creation` e `emulator-boot-timeout`, e o README liga o KVM com a regra `udev` usada na Task 15; `actions/upload-artifact` v7.0.2 tem `name`, `path` e `if-no-files-found`; `actions/download-artifact` v8.0.2 tem `pattern`, `merge-multiple` e `path`; `actions/setup-java` v6.3.0 tem `distribution` e `java-version`.
- **msix 3.18.0** (`configuration.dart`): `--sign-msix`, `--install-certificate` e `--build-windows` recebem o valor `false` por extenso; o arquivo sai em `<output-path>/<output-name>.msix`.
- Os SHA-256 do appimagetool e do runtime foram conferidos de novo na API do GitHub na tarde de 2026-11-22: os mesmos.
- **Contrato §5** (lido em 2026-11-22, depois da revisão que tratou de releases): o workflow do P11 cria a release na tag de versão; os workflows dos apps só anexam artefatos a ela.

## A verificar no início

Suposições que não puderam ser executadas, cada uma com o comando que a confirma. A Task 1 roda todos antes de qualquer código e registra o resultado no corpo do commit dela. Se um resultado diferir, a Task 1 diz o que muda.

| # | Suposição | Comando | Esperado | Se diferir |
|---|---|---|---|---|
| 1 | O P08 está integrado e verde | `git switch main && make ci` | código 0 | parar: este plano depende do P08 |
| 2 | Flutter fixado na linha 3.50 | `cat apps/.fvmrc && flutter --version` | `3.50.x`, Dart `3.14.x` | rodar `flutter create --platforms=ios,macos,linux,windows --org com.syvoray --project-name probe --empty /tmp/probe` e comparar `ios/Runner/AppDelegate.swift`, `ios/Runner/SceneDelegate.swift`, `macos/Runner/MainFlutterWindow.swift`, `linux/runner/my_application.cc` e `windows/runner/flutter_window.cpp` com o que as Tasks 8 a 12 esperam; ajustar só os trechos nativos que mudaram |
| 3 | Forma do workspace e dos pubspecs do P08 | `sed -n '/^workspace:/,/^[a-z]/p' apps/pubspec.yaml; sed -n '/^environment:/,/^$/p;/^dev_dependencies:/,/^$/p' apps/shared/sfm_core/pubspec.yaml` | a lista `workspace:` com `shared/sfm_api`, `shared/sfm_core`, `shared/sfm_ui`, `shared/sfm_app` e `android`; `sdk: ^3.14.0`, `flutter: ">=3.50.0"` e `flutter_lints: 6.0.0`, os valores que o P08 fixa (Tasks 1 e 21) e que os pubspecs deste plano usam | os pubspecs novos copiam `environment` e `flutter_lints` do `sfm_core` em vez dos valores escritos aqui |
| 4 | Como um pacote do workspace depende de outro | `grep -n -A1 "sfm_core:" apps/shared/sfm_app/pubspec.yaml` | `sfm_core:` seguido de `path: ../sfm_core` | usar a forma do P08 nos pubspecs deste plano |
| 5 | Forma dos tipos de domínio do `sfm_core` | `grep -rn -E "class (IncomingShare\|PickedFile\|PickedFolder\|PickedFolderEntry\|UploadTask\|DownloadTask\|TransferUpdate\|SfmNotification)\b\|enum TransferState" -A14 apps/shared/sfm_core/lib` | as formas descritas em "Pendências de interface", que são as do contrato §6.2 e as da Task 8 do P08, com `IncomingShare` selada e as formas `IncomingFile(PickedFile)`, `IncomingFolder(PickedFolder)` e `IncomingText(String)` | adaptar só `core_bridge.dart` e o seu teste (Task 1); nenhum outro arquivo de código deste plano usa esses tipos |
| 6 | `PlatformServices`, `BackgroundTransfers`, `SfmPlatform` e `PlatformCapabilities` como no contrato §6.2 | `grep -n "class PlatformCapabilities\|enum SfmPlatform\|interface class PlatformServices\|interface class BackgroundTransfers" -A24 apps/shared/sfm_core/lib/platform.dart` | os membros do contrato, com os mesmos nomes | registrar a diferença em "Pendências de interface" e seguir os nomes do P08 |
| 7 | Projeto Android do P08 | `cat apps/android/lib/android_platform_services.dart; grep -n "applicationId\|namespace" apps/android/android/app/build.gradle.kts; find apps/android/android/app/src/main/kotlin -name MainActivity.kt` | `applicationId = "com.syvoray.sfm"`; `apps/android/android/app/src/main/kotlin/com/syvoray/sfm/MainActivity.kt`, com `package com.syvoray.sfm` (P08, Task 21) | usar o diretório e o pacote que existirem no lugar de `com/syvoray/sfm` e `com.syvoray.sfm` na Task 7; se o `applicationId` for outro, a Task 7 o corrige |
| 8 | O P08 guarda tokens com `flutter_secure_storage` e, no macOS, sem o chaveiro com proteção de dados | `grep -rn "FlutterSecureStorage\|MacOsOptions" apps/shared/sfm_core/lib` | `MacOsOptions(usesDataProtectionKeychain: false)` | manter a pendência aberta; a Task 10 continua sem `keychain-access-groups`, senão o DMG não roda fora da máquina que o assinou |
| 9 | Regra de "endereço local" do P08 | `grep -rn -i "islocal\|localnetwork\|private.*address" apps/shared/sfm_core/lib` | uma função que decide se um endereço é local | comparar com a lista em "Pendências de interface" e registrar a diferença |
| 10 | Alvos `make` e workflow `apps` do P08 | `grep -n "^apps-[a-z-]*:\|^ci:" Makefile; grep -n "runs-on\|flutter-action\|fvmrc\|^  [a-z-]*:$" .github/workflows/apps.yml` | `apps-bootstrap`, `apps-generate`, `apps-analyze`, `apps-test`, `apps-build-android`; os jobs do workflow e o passo que instala o Flutter | a Task 15 usa o mesmo passo de instalação do Flutter nos jobs novos |
| 11 | O P08 ainda não confere licenças dos pacotes Dart | `grep -rn -i "licen" Makefile .github/workflows/apps.yml apps/tool 2>/dev/null` | nada sobre pacotes Dart | se já houver, a Task 1 pula os Steps 7 a 9 e só confere que a verificação existente lê `apps/pubspec.lock` |
| 12 | Flags do `flutter create` | `flutter create --help \| grep -E -- '--(platforms\|org\|project-name\|empty\|pub)'` | as cinco opções | — |
| 13 | Opções do `flutter gen-l10n` | `flutter gen-l10n --help \| grep -E -- '--(arb-dir\|template-arb-file\|output-localization-file\|output-class\|output-dir\|header\|nullable-getter)'` | as sete opções | — |
| 14 | `flutter drive` em modo profile | `flutter drive --help \| grep -E -- '--(profile\|driver\|target)'` | as três opções | — |
| 15 | O `shellcheck` do P01 está no `Makefile` | `grep -n "^shellcheck:" -A2 Makefile` | uma receita que lista os scripts | a Task 16 acrescenta `apps/tool/*.sh apps/tool/tests/*.sh` a ela |
| 16 | Os pacotes que o P08 já fixou têm as versões desta Tech Stack | `grep -n -E "^\s+(file_selector\|file_picker\|background_downloader\|flutter_local_notifications\|open_file\|dbus\|xml\|msix\|path\|intl\|video_player_win):" apps/*/pubspec.yaml apps/shared/*/pubspec.yaml` | só os do P08: `path: 1.9.1` (`sfm_core`, `sfm_app`), `intl: 0.20.3` (`sfm_app`), `file_picker: 13.4.1` e `open_file: 4.0.0` (`android`) | usar a versão do P08 (contrato §6.4) no lugar da desta Tech Stack, e conferir na API do pub.dev que a licença dela é a mesma |
| 17 | Como o `smoke.sh` cria um upload tus (P02) | `grep -n "v1/uploads" -A8 infra/scripts/smoke.sh` | um passo que faz `POST /v1/uploads` com token e `Upload-Metadata`, e lê o `Location` | sem esse passo, montar a criação a partir do formato de `Upload-Metadata` do P02 (`grep -rn "Upload-Metadata" server/internal`) e registrar em "Pendências de interface" |

Só a execução no CI confirma, nas tarefas indicadas: que `FlutterImplicitEngineBridge.pluginRegistry.registrar(forPlugin:)` e o `FlutterSceneDelegate` aceitam o código das Tasks 8 e 9 (`flutter build ios`), que o Kotlin e o Gradle da Task 7 compilam (`flutter build apk`), que o C++ das Tasks 11 e 12 compila com `-Wall -Werror` (Linux) e MSVC (Windows), que `dpkg-deb` e o appimagetool (inclusive as opções `--no-appstream` e `--runtime-file`) aceitam o que a Task 13 monta (job `linux`), que `package-android.sh`, `package-ios.sh`, `package-macos.sh`, `package-windows.sh` e `package-linux.sh` geram os nomes previstos (ensaio num fork, Task 16), que `cmd package query-activities --components` e a linha `SfmShare` do logcat se comportam como `android-share-smoke.sh` espera no emulador API 34, e que os testes de fumaça da Task 14 passam nos runners hospedados. Os caminhos com assinatura (`codesign`, `notarytool`, `security cms`, `flutter build ipa`, `msix:create` com certificado e a chave de upload do Android) só podem ser exercitados com as contas da spec §21 item 6.

## Mapa de arquivos

```
apps/pubspec.yaml                                              Task 1 (Modify: workspace); Tasks 8, 10, 11, 12 (membros novos)
apps/shared/sfm_platform/pubspec.yaml  analysis_options.yaml   Task 1 (o pubspec cresce nas Tasks 2 a 6)
apps/shared/sfm_platform/lib/sfm_platform.dart                 Task 1 (exports; cresce nas Tasks 2 a 6)
apps/shared/sfm_platform/lib/src/models.dart                   Task 1
apps/shared/sfm_platform/lib/src/core_bridge.dart              Task 1
apps/shared/sfm_platform/test/core_bridge_test.dart            Task 1
apps/tool/check-pub-licenses.sh  apps/tool/license-overrides.txt             Task 1
apps/tool/tests/check-pub-licenses.test.sh                     Task 1
apps/shared/sfm_platform/lib/src/folder_walker.dart  file_pickers.dart        Task 2
apps/shared/sfm_platform/test/folder_walker_test.dart  file_pickers_test.dart Task 2
apps/shared/sfm_platform/lib/src/transfers/transfer_engine.dart              Task 3
apps/shared/sfm_platform/lib/src/transfers/plugin_transfer_engine.dart       Task 3
apps/shared/sfm_platform/lib/src/transfers/offset_probe.dart                 Task 3
apps/shared/sfm_platform/lib/src/transfers/resumable_transfers.dart          Task 3
apps/shared/sfm_platform/lib/testing.dart  lib/src/testing/fakes.dart       Task 3 (crescem nas Tasks 4 e 6)
apps/shared/sfm_platform/test/transfers/resumable_transfers_test.dart        Task 3
apps/shared/sfm_platform/test/transfers/offset_probe_test.dart               Task 3
apps/shared/sfm_platform/test/transfers/plugin_transfer_engine_test.dart     Task 3
apps/shared/sfm_platform/l10n.yaml  lib/l10n/platform_en.arb  lib/l10n/platform_pt.arb   Task 4
apps/shared/sfm_platform/lib/src/l10n/                (gerado por flutter gen-l10n)     Task 4
apps/shared/sfm_platform/lib/src/platform_strings.dart  native_channel.dart  local_notifier.dart  file_opener.dart  file_revealer.dart   Task 4
apps/shared/sfm_platform/test/platform_strings_test.dart  native_channel_test.dart  local_notifier_test.dart  file_opener_test.dart  file_revealer_test.dart   Task 4
apps/shared/sfm_platform/lib/src/buffered_broadcast.dart  share_inbox.dart  drop_inbox.dart   Task 5
apps/shared/sfm_platform/test/share_inbox_test.dart  drop_inbox_test.dart     Task 5
apps/shared/sfm_platform/lib/src/core_transfers.dart  mobile_platform_services.dart  desktop_platform_services.dart  desktop_shortcuts.dart   Task 6
apps/shared/sfm_platform/lib/src/smoke.dart  lib/src/testing/native_config.dart                    Task 6
apps/shared/sfm_platform/test/mobile_platform_services_test.dart  desktop_platform_services_test.dart   Task 6
apps/shared/sfm_platform/test/live_construction_test.dart  native_config_test.dart                    Task 6
apps/android/pubspec.yaml  lib/main.dart  lib/android_platform_services.dart  (Modify)          Task 7
apps/android/test/android_platform_services_test.dart  test/native_config_test.dart           Task 7
apps/android/android/app/src/main/AndroidManifest.xml  app/build.gradle.kts  (Modify)          Task 7
apps/android/android/app/src/main/res/xml/network_security_config.xml                         Task 7
apps/android/android/app/src/main/kotlin/com/syvoray/sfm/MainActivity.kt (Modify)  ShareIntake.kt   Task 7
apps/ios/   (flutter create)  pubspec.yaml  analysis_options.yaml  lib/main.dart  lib/ios_platform_services.dart   Task 8
apps/ios/test/ios_platform_services_test.dart  test/native_config_test.dart                    Task 8 (cresce na Task 9)
apps/ios/ios/Runner/Info.plist  AppDelegate.swift  SceneDelegate.swift  (Modify)              Task 8 (cresce na Task 9)
apps/ios/ios/Runner/SfmNativePlugin.swift  Runner.entitlements                                Task 8 (cresce na Task 9)
apps/ios/ios/Runner/en.lproj/InfoPlist.strings  pt-BR.lproj/InfoPlist.strings                 Task 8
apps/ios/ios/tool/configure_project.rb  tool/configure_project_test.rb                        Task 8 (crescem na Task 9)
apps/ios/ios/Shared/ShareInbox.swift  Shared/Tests/main.swift  tool/test-share-inbox.sh       Task 9
apps/ios/ios/ShareExtension/ShareViewController.swift  Info.plist  ShareExtension.entitlements  ShareExtension.xcconfig   Task 9
apps/ios/ios/ShareExtension/en.lproj/Localizable.strings  pt-BR.lproj/Localizable.strings    Task 9
apps/macos/   (flutter create)  pubspec.yaml  analysis_options.yaml  lib/main.dart  lib/macos_platform_services.dart   Task 10
apps/macos/test/macos_platform_services_test.dart  test/native_config_test.dart               Task 10
apps/macos/macos/Runner/Info.plist  DebugProfile.entitlements  Release.entitlements  Configs/AppInfo.xcconfig  MainFlutterWindow.swift  (Modify)   Task 10
apps/macos/macos/Runner/NativeBridge.swift  DropWindow.swift  AppMenu.swift  SystemAccess.swift   Task 10
apps/macos/macos/Runner/en.lproj/{Localizable,InfoPlist}.strings  pt-BR.lproj/{Localizable,InfoPlist}.strings   Task 10
apps/macos/macos/RunnerNativeTests/main.swift  tool/test-native.sh  tool/configure_project.rb  tool/configure_project_test.rb   Task 10
apps/windows/   (flutter create)  pubspec.yaml  analysis_options.yaml  lib/main.dart  lib/windows_platform_services.dart   Task 11
apps/windows/test/windows_platform_services_test.dart  test/native_config_test.dart           Task 11
apps/windows/windows/CMakeLists.txt  runner/CMakeLists.txt  runner/main.cpp  runner/flutter_window.cpp  runner/flutter_window.h  runner/Runner.rc  (Modify)   Task 11
apps/windows/windows/runner/dropped_files.cpp  dropped_files.h  window_placement.cpp  window_placement.h  shell_reveal.cpp  shell_reveal.h   Task 11
apps/windows/windows/test/CMakeLists.txt  test/runner_tests.cpp                                Task 11
apps/linux/   (flutter create)  pubspec.yaml  analysis_options.yaml  lib/main.dart  lib/linux_platform_services.dart   Task 12
apps/linux/test/linux_platform_services_test.dart  test/native_config_test.dart               Task 12
apps/linux/linux/CMakeLists.txt  runner/CMakeLists.txt  runner/my_application.cc  (Modify)     Task 12
apps/linux/linux/runner/dropped_uris.cc  dropped_uris.h  window_state.cc  window_state.h        Task 12
apps/linux/linux/test/CMakeLists.txt  test/native_tests.cc                                     Task 12
apps/linux/linux/packaging/com.syvoray.sfm.desktop  com.syvoray.sfm.metainfo.xml  com.syvoray.sfm.png   Task 12
apps/tool/version.sh  signing-env.sh  package-android.sh  package-ios.sh  package-macos.sh  package-dmg.sh   Task 13
apps/tool/package-windows.sh  package-linux.sh  package-deb.sh  package-appimage.sh                Task 13
apps/tool/tests/version.test.sh  signing-env.test.sh  package-dmg.test.sh  package-deb.test.sh  package-appimage.test.sh   Task 13
apps/ios/ios/ExportOptions.plist.tmpl  apps/ios/ios/tool/sign_project.rb  tool/sign_project_test.rb   Task 13
apps/<plataforma>/integration_test/launch_test.dart  apps/<plataforma>/test_driver/integration_test.dart   (cinco plataformas)   Task 14
apps/tool/launch-smoke.sh  apps/tool/android-share-smoke.sh  apps/tool/tests/launch-smoke.test.sh   Task 14
apps/tool/tests/workflows.test.sh                              Task 15 (cresce na Task 16)
apps/tool/attach-release.sh  apps/tool/tests/attach-release.test.sh                             Task 16
Makefile                                                       Tasks 1, 7, 8, 10, 11, 12, 13, 14, 16 (Modify)
.github/workflows/apps.yml                                     Task 15 (Modify)
.github/workflows/apps-release.yml                             Task 16
docs/apps/distribution.md                                      Task 16
CONTRIBUTING.md  apps/README.md  infra/scripts/smoke.sh       Task 16 (Modify)
```

`com/syvoray/sfm` e `com.syvoray.sfm` são o diretório e o pacote de `MainActivity.kt` que o P08 criou (Task 21 dele; linha 7 de "A verificar no início").

Convenções dos blocos abaixo:

- Nos testes Dart os `import` são omitidos; os testes usam `flutter_test`, `dart:io` e `package:path/path.dart` (como `p`), sem biblioteca de mock. Canais de plataforma são simulados com `TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger`.
- Os testes de cada projeto de plataforma rodam com `flutter test` a partir do diretório do projeto (`apps/<plataforma>`), e é a partir dele que os caminhos dos arquivos nativos são lidos.
- Os testes de Ruby precisam da gem `xcodeproj` 1.28.1: `gem install --user-install --no-document xcodeproj -v 1.28.1`. A `minitest` vem com o Ruby.
- Os modelos de `sfm_platform` (Task 1) são imutáveis e têm `==`, `hashCode` e `toString` sobre todos os campos; datas são comparadas pelo instante (`millisecondsSinceEpoch`), não pelo fuso.

---

### Task 1: Verificações iniciais, pacote `sfm_platform` e ponte com `sfm_core`

**Files:**
- Modify: `apps/pubspec.yaml` (lista `workspace:`), `Makefile`
- Create: `apps/shared/sfm_platform/pubspec.yaml`, `apps/shared/sfm_platform/analysis_options.yaml`, `apps/shared/sfm_platform/lib/sfm_platform.dart`, `apps/shared/sfm_platform/lib/src/models.dart`, `apps/shared/sfm_platform/lib/src/core_bridge.dart`
- Create: `apps/tool/check-pub-licenses.sh`, `apps/tool/license-overrides.txt`
- Test: `apps/shared/sfm_platform/test/core_bridge_test.dart`, `apps/tool/tests/check-pub-licenses.test.sh`

**Interfaces:**
- Consumes: de `package:sfm_core/platform.dart` (P08), os tipos do contrato §6.2 e os tipos de domínio `IncomingShare`, `PickedFile`, `PickedFolder`, `PickedFolderEntry`, `UploadTask`, `DownloadTask`, `TransferUpdate`, `TransferState` e `SfmNotification`, com as formas de "Pendências de interface".
- Produces:
  - `package:sfm_platform/sfm_platform.dart` exportando os modelos abaixo (`lib/src/models.dart`), usados por todas as tarefas seguintes:
    ```dart
    /// A file on the local disk, described for upload.
    class LocalFile {
      const LocalFile({required this.path, required this.name, required this.size, required this.modified, this.mimeType});
      final String path;
      final String name;
      final int size;
      final DateTime modified;
      final String? mimeType;
    }

    /// One entry of a walked folder. [relativePath] uses '/' on every platform.
    class FolderEntry {
      const FolderEntry({required this.relativePath, required this.isDirectory, required this.size, required this.modified});
      final String relativePath;
      final bool isDirectory;
      final int size; // 0 for directories
      final DateTime modified;
    }

    /// A folder walked once. Every directory comes before its contents; [skipped] counts
    /// symbolic links and entries that could not be read.
    class FolderScan {
      const FolderScan({required this.path, required this.name, required this.entries, required this.skipped});
      final String path;
      final String name;
      final List<FolderEntry> entries;
      final int skipped;
    }

    /// Something handed to the app from outside: shared or dropped files and folders, or text.
    sealed class ShareItem {
      const ShareItem();
    }
    final class ShareFile extends ShareItem {
      const ShareFile(this.file);
      final LocalFile file;
    }
    final class ShareFolder extends ShareItem {
      const ShareFolder(this.folder);
      final FolderScan folder;
    }
    final class ShareText extends ShareItem {
      const ShareText(this.text);
      final String text;
    }

    /// An upload whose tus resource already exists: [uploadUrl] is its credential.
    class UploadJob {
      const UploadJob({required this.id, required this.localPath, required this.uploadUrl, required this.size, required this.offset, required this.displayName});
      final String id;
      final String localPath;
      final Uri uploadUrl;
      final int size;
      final int offset; // bytes the server already has
      final String displayName;
    }

    class DownloadJob {
      const DownloadJob({required this.id, required this.url, required this.destinationPath, required this.displayName});
      final String id;
      final Uri url; // signed content URL
      final String destinationPath;
      final String displayName;
    }

    enum TransferPhase { queued, running, completed, failed, canceled }

    class TransferProgress {
      const TransferProgress({required this.id, required this.phase, required this.bytesDone, required this.bytesTotal, this.errorCode, this.fileId});
      final String id;
      final TransferPhase phase;
      final int bytesDone;
      final int bytesTotal; // -1 when unknown
      final String? errorCode; // set when phase is failed
      final String? fileId; // Sfm-File-Id of a completed upload
    }

    class NotificationRequest {
      const NotificationRequest({required this.id, required this.title, required this.body});
      final String id;
      final String title;
      final String body;
    }
    ```
  - `lib/src/core_bridge.dart`, o único arquivo de código deste plano que conhece a forma dos tipos de `sfm_core`:
    ```dart
    PickedFile toPickedFile(LocalFile file);
    PickedFolder toPickedFolder(FolderScan scan);
    IncomingShare toIncomingShare(ShareItem item);
    UploadJob uploadJobFrom(UploadTask task);
    DownloadJob downloadJobFrom(DownloadTask task);
    TransferUpdate toTransferUpdate(TransferProgress progress);
    NotificationRequest notificationFrom(SfmNotification notification);
    DownloadTask toDownloadTask(DownloadJob job); // for the launch smoke helper (Task 6)

    // Inverse mappings, so tests and the smoke helper read the core types as sfm_platform values.
    LocalFile localFileOf(PickedFile file);
    FolderScan folderScanOf(PickedFolder folder);
    ShareItem shareItemOf(IncomingShare share);
    TransferProgress transferProgressOf(TransferUpdate update);
    ```
  - `apps/tool/check-pub-licenses.sh <pubspec.lock> [overrides-file]`: sai com 0 e imprime `licenses ok: <n> hosted packages` quando todo pacote `hosted` do lock tem só licenças da lista permitida (segundo as etiquetas `license:` da API `https://pub.dev/api/packages/<nome>/score`); para cada violação imprime em stderr `not allowed: <nome> <versão>: <licença>` ou `not allowed: <nome> <versão>: no license detected` e sai com 1. `SFM_LICENSE_CACHE=<dir>` troca a rede por arquivos `<nome>.json`.
  - Alvos `make apps-platform-test` (roda `flutter test` em cada projeto da variável `APPS_P10`; as tarefas seguintes acrescentam projetos a ela) e `make apps-license-check`.

- [ ] **Step 1: Branch de trabalho**

```bash
git switch main
git switch -c p10-apps-platforms
```

Expected: `git branch --show-current` imprime `p10-apps-platforms`.

- [ ] **Step 2: Rodar as verificações de "A verificar no início"**

Rode as linhas 1 a 17 da tabela, na ordem. Escreva em `/tmp/p10-checks.txt` (fora do repositório) uma linha por verificação: `<n>: ok` ou `<n>: <o que veio> -> <o que muda>`. Aplique já o que a coluna "Se diferir" mandar para as linhas 3, 4 e 7; as linhas 5 e 6 se resolvem nos Steps 3 a 6 desta tarefa; as demais só mudam tarefas adiante, que citam a linha. Uma linha 1 vermelha interrompe o plano.

- [ ] **Step 3: Write the failing test**

`apps/shared/sfm_platform/test/core_bridge_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  final modified = DateTime.utc(2023, 5, 1, 12);
  final scan = FolderScan(path: '/data/Docs', name: 'Docs', skipped: 2, entries: [
    FolderEntry(relativePath: '2023', isDirectory: true, size: 0, modified: modified),
    FolderEntry(relativePath: '2023/contract.pdf', isDirectory: false, size: 5, modified: modified),
  ]);
  final file = LocalFile(path: '/data/a.pdf', name: 'a.pdf', size: 5, modified: modified, mimeType: 'application/pdf');

  test('a local file round-trips through PickedFile', () {
    expect(localFileOf(toPickedFile(file)), file);
  });

  test('a folder scan round-trips through PickedFolder', () {
    expect(folderScanOf(toPickedFolder(scan)), scan);
  });

  test('every share item kind round-trips through IncomingShare', () {
    for (final item in <ShareItem>[ShareFile(file), ShareFolder(scan), const ShareText('see page 3')]) {
      expect(shareItemOf(toIncomingShare(item)), item);
    }
  });

  test('upload and download tasks keep every field', () {
    final url = Uri.parse('https://sfm.example/v1/uploads/abc');
    expect(
      uploadJobFrom(UploadTask(id: 'u1', localPath: '/data/a.bin', uploadUrl: url, size: 100, offset: 40, displayName: 'a.bin')),
      UploadJob(id: 'u1', localPath: '/data/a.bin', uploadUrl: url, size: 100, offset: 40, displayName: 'a.bin'),
    );
    final content = Uri.parse('https://sfm.example/v1/files/n1/content?t=abc');
    expect(
      downloadJobFrom(DownloadTask(id: 'd1', url: content, destinationPath: '/data/a.bin', displayName: 'a.bin')),
      DownloadJob(id: 'd1', url: content, destinationPath: '/data/a.bin', displayName: 'a.bin'),
    );
    final job = DownloadJob(id: 'd2', url: content, destinationPath: '/data/b.bin', displayName: 'b.bin');
    expect(downloadJobFrom(toDownloadTask(job)), job);
  });

  test('every transfer phase round-trips through TransferUpdate', () {
    for (final phase in TransferPhase.values) {
      final progress = TransferProgress(
        id: 't1',
        phase: phase,
        bytesDone: 40,
        bytesTotal: 100,
        errorCode: phase == TransferPhase.failed ? 'upload_stalled' : null,
        fileId: phase == TransferPhase.completed ? 'node-1' : null,
      );
      expect(transferProgressOf(toTransferUpdate(progress)), progress);
    }
  });

  test('a notification keeps id, title and body', () {
    expect(
      notificationFrom(SfmNotification(id: 'n1', title: 'Upload finished', body: 'a.pdf')),
      const NotificationRequest(id: 'n1', title: 'Upload finished', body: 'a.pdf'),
    );
  });
}
```

- [ ] **Step 4: Run test to verify it fails**

Run: `cd apps/shared/sfm_platform && flutter test test/core_bridge_test.dart`
Expected: FAIL, sem `pubspec.yaml` no diretório (o pacote ainda não existe).

- [ ] **Step 5: Criar o pacote e implementar os modelos e a ponte**

`apps/shared/sfm_platform/pubspec.yaml` (as tarefas seguintes acrescentam dependências; `environment` e `flutter_lints` seguem o `sfm_core`, linha 3 de "A verificar no início"):

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: sfm_platform
description: Platform services shared by the SFM apps. No screens.
publish_to: none
version: 0.1.0
resolution: workspace

environment:
  sdk: ^3.14.0
  flutter: ">=3.50.0"

dependencies:
  flutter:
    sdk: flutter
  sfm_core:
    path: ../sfm_core

dev_dependencies:
  flutter_test:
    sdk: flutter
  flutter_lints: 6.0.0
```

`apps/shared/sfm_platform/analysis_options.yaml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
include: ../../analysis_options.yaml
analyzer:
  exclude:
    - lib/src/l10n/**
```

Acrescente `- shared/sfm_platform` à lista `workspace:` de `apps/pubspec.yaml`. Crie `lib/src/models.dart` como na interface acima (com `==`, `hashCode` e `toString`, conforme as convenções), `lib/src/core_bridge.dart` com as assinaturas da interface, e `lib/sfm_platform.dart` com `export 'src/models.dart';`. Numa `IncomingShare` de pasta, a ponte guarda o `FolderScan` inteiro como `PickedFolder`.

Run: `cd apps && flutter pub get`
Expected: `Got dependencies!` e nenhuma mudança de versão nos pacotes do P08 (`git diff --stat apps/pubspec.lock` só mostra a entrada nova `sfm_platform`).

- [ ] **Step 6: Run test to verify it passes**

Run: `cd apps/shared/sfm_platform && flutter test test/core_bridge_test.dart`
Expected: PASS, 6 testes. Se um tipo do `sfm_core` tiver outra forma (linha 5), ajuste `core_bridge.dart` e os construtores deste teste, nunca os modelos de `sfm_platform`.

- [ ] **Step 7: Write the failing test of the license check**

`apps/tool/tests/check-pub-licenses.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

checker="$(cd "$(dirname "$0")/.." && pwd)/check-pub-licenses.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/cache"

fail() { echo "FAIL: $1" >&2; exit 1; }
score() { printf '{"tags":[%s]}\n' "$2" > "$tmp/cache/$1.json"; }

cat > "$tmp/pubspec.lock" <<'LOCK'
# Generated by pub
packages:
  good_bsd:
    dependency: "direct main"
    description:
      name: good_bsd
      sha256: "0000"
      url: "https://pub.dev"
    source: hosted
    version: "1.2.3"
  dual_ok:
    dependency: transitive
    description:
      name: dual_ok
      sha256: "0000"
      url: "https://pub.dev"
    source: hosted
    version: "9.6.6"
  gpl_one:
    dependency: transitive
    description:
      name: gpl_one
      sha256: "0000"
      url: "https://pub.dev"
    source: hosted
    version: "0.1.0"
  unknown_one:
    dependency: transitive
    description:
      name: unknown_one
      sha256: "0000"
      url: "https://pub.dev"
    source: hosted
    version: "2.0.0"
  flutter:
    dependency: "direct main"
    description: flutter
    source: sdk
    version: "0.0.0"
  sfm_core:
    dependency: "direct main"
    description:
      path: "shared/sfm_core"
      relative: true
    source: path
    version: "0.1.0"
sdks:
  dart: ">=3.13.0 <4.0.0"
LOCK

score good_bsd '"sdk:flutter","license:bsd-3-clause","license:fsf-libre","license:osi-approved"'
score dual_ok '"license:bsd-3-clause","license:mit","license:osi-approved"'
score gpl_one '"license:gpl-3.0","license:fsf-libre","license:osi-approved"'
score unknown_one '"license:unknown"'

set +e
out="$(SFM_LICENSE_CACHE="$tmp/cache" bash "$checker" "$tmp/pubspec.lock" 2>&1)"
code=$?
set -e
[ "$code" -eq 1 ] || fail "expected exit 1 with a GPL and an unknown package, got $code: $out"
grep -qx 'not allowed: gpl_one 0.1.0: gpl-3.0' <<<"$out" || fail "gpl_one not reported: $out"
grep -qx 'not allowed: unknown_one 2.0.0: unknown' <<<"$out" || fail "unknown_one not reported: $out"
for name in good_bsd dual_ok flutter sfm_core; do
  if grep -q "$name" <<<"$out"; then fail "$name must not be reported: $out"; fi
done

# An override classifies the unknown package; removing the GPL one makes the check pass.
printf 'unknown_one MIT\n' > "$tmp/overrides.txt"
score gpl_one '"license:mpl-2.0"'
out="$(SFM_LICENSE_CACHE="$tmp/cache" bash "$checker" "$tmp/pubspec.lock" "$tmp/overrides.txt")" \
  || fail "expected exit 0 once every package is allowed: $out"
[ "$out" = "licenses ok: 4 hosted packages" ] || fail "unexpected output: $out"

# A package with no license tag at all is rejected.
score good_bsd '"sdk:flutter"'
set +e
out="$(SFM_LICENSE_CACHE="$tmp/cache" bash "$checker" "$tmp/pubspec.lock" "$tmp/overrides.txt" 2>&1)"
code=$?
set -e
[ "$code" -eq 1 ] || fail "expected exit 1 for a package without license tags, got $code"
grep -qx 'not allowed: good_bsd 1.2.3: no license detected' <<<"$out" || fail "missing-license message: $out"

# The real overrides file classifies html (video_player's dependency, P08) and console (msix's,
# Task 11), whose MIT licenses pub.dev does not detect.
for pkg in html console; do
  grep -qx "$pkg MIT" "$(dirname "$checker")/license-overrides.txt" || fail "license-overrides.txt must classify $pkg as MIT"
done

echo "PASS"
```

Run: `bash apps/tool/tests/check-pub-licenses.test.sh`
Expected: FAIL com `expected exit 1 with a GPL and an unknown package, got 127` (o verificador ainda não existe).

- [ ] **Step 8: Implement `apps/tool/check-pub-licenses.sh`**

Conforme a interface. O que a interface não fixa: pacotes `hosted` são lidos do lock com este `awk`; as etiquetas `fsf-libre` e `osi-approved` descrevem uma licença em vez de nomeá-la e são ignoradas; a lista permitida em minúsculas é ` apache-2.0 mit bsd-2-clause bsd-3-clause isc zlib mpl-2.0 `; uma linha do arquivo de exceções `<pacote> <spdx>` substitui as etiquetas do registro; sem nenhum pacote `hosted`, sai com 2.

```bash
hosted_packages() { # prints "<name> <version>" for every package whose source is "hosted"
  awk '
    /^  [A-Za-z0-9_]+:$/ { name = $1; sub(":", "", name); source = ""; next }
    /^    source: /      { source = $2 }
    /^    version: /     { version = $2; gsub("\"", "", version); if (source == "hosted") print name, version }
  ' "$lock"
}
```

`apps/tool/license-overrides.txt`, conteúdo exato (o pub.dev marca os dois pacotes `license:unknown`, conferido na API em 2026-11-22: o `html`, que vem do video_player do P08, porque o LICENSE dele não tem o título "MIT License"; o `console`, que vem do msix da Task 11, porque o LICENSE.md dele põe o texto dentro de um bloco de código):

```
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# "<package> <SPDX id>" for hosted packages whose license the registry does not detect; say above each line where the license was read.
# html 0.15.7 (pulled in by video_player): its LICENSE file is the MIT license text under a list of
# authors, without the "MIT License" title (read in https://pub.dev/api/archives/html-0.15.7.tar.gz).
html MIT
# console 4.1.0 (pulled in by msix, a dev dependency of apps/windows): its LICENSE.md is "The MIT License (MIT)"
# inside a Markdown code block (read in https://pub.dev/api/archives/console-4.1.0.tar.gz).
console MIT
```

Run: `bash apps/tool/tests/check-pub-licenses.test.sh`
Expected: `PASS`.

- [ ] **Step 9: Alvos `make` e verificação no workspace real**

No `Makefile` da raiz:

```make
APPS_P10 := shared/sfm_platform

.PHONY: apps-platform-test apps-license-check

apps-platform-test:
	@for d in $(APPS_P10); do echo "== apps/$$d"; (cd apps/$$d && flutter test) || exit 1; done

apps-license-check:
	bash apps/tool/tests/check-pub-licenses.test.sh
	bash apps/tool/check-pub-licenses.sh apps/pubspec.lock apps/tool/license-overrides.txt
```

Run: `make apps-platform-test && make apps-license-check`
Expected: os 6 testes passam; a última linha é `licenses ok: <n> hosted packages` (o `html` passa pela exceção acima, e o `console` passa por ela quando a Task 11 traz o msix; os `record*` do P09 e o `video_player_win` da Task 11 são BSD-3-Clause no pub.dev). Um `not allowed` num pacote do P08 ou do P09 vai para "Pendências de interface" e não é contornado aqui; uma licença não detectada (`unknown` ou `no license detected`) só entra em `license-overrides.txt` depois de ler o arquivo de licença do pacote e citar onde, como a linha do `html`.

- [ ] **Step 10: Commit**

```bash
git add apps/pubspec.yaml apps/pubspec.lock apps/shared/sfm_platform apps/tool Makefile
git commit -s -m "feat(apps): add sfm_platform package, core bridge and pub license check" \
  -m "Start-up checks:" -m "$(cat /tmp/p10-checks.txt)"
```

---

### Task 2: Percurso de pasta e seletores de arquivo

**Files:**
- Modify: `apps/shared/sfm_platform/pubspec.yaml` (dependências `path: 1.9.1` e `file_selector: 1.1.0`), `apps/shared/sfm_platform/lib/sfm_platform.dart`
- Create: `apps/shared/sfm_platform/lib/src/folder_walker.dart`, `apps/shared/sfm_platform/lib/src/file_pickers.dart`
- Test: `apps/shared/sfm_platform/test/folder_walker_test.dart`, `apps/shared/sfm_platform/test/file_pickers_test.dart`

**Interfaces:**
- Consumes: `LocalFile`, `FolderEntry`, `FolderScan` (Task 1).
- Produces:
  ```dart
  /// Names left out of a walk, at any depth: system clutter, never user content.
  const junkNames = {'.DS_Store', '.localized', 'Thumbs.db', 'desktop.ini', '.Spotlight-V100', '.Trashes', '.fseventsd', r'$RECYCLE.BIN', 'System Volume Information'};

  /// Walks [rootPath] without following symbolic links. Junk (junkNames and names starting
  /// with '._') is left out silently; links and entries that cannot be read are left out and
  /// counted in FolderScan.skipped. Entries are sorted by relativePath.
  Future<FolderScan> walkFolder(String rootPath);

  /// Reads name, size and modification time of one file.
  Future<LocalFile> describeFile(String path);

  class FilePickers {
    /// The defaults call file_selector: openFiles(), openFile(), getDirectoryPath() and
    /// getSaveLocation(suggestedName:), keeping only the paths.
    FilePickers({
      Future<List<String>> Function()? openFiles,
      Future<String?> Function()? openFile,
      Future<String?> Function()? directory,
      Future<String?> Function(String suggestedName)? saveLocation,
    });
    Future<List<LocalFile>> pickFiles({required bool allowMultiple});
    /// Null when the user cancelled.
    Future<FolderScan?> pickFolder();
    Future<String?> pickSaveLocation(String suggestedName);
  }
  ```

- [ ] **Step 1: Write the failing tests**

`apps/shared/sfm_platform/test/folder_walker_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

bool _isRoot() => !Platform.isWindows && (Process.runSync('id', ['-u']).stdout as String).trim() == '0';

void main() {
  late Directory root;
  setUp(() => root = Directory.systemTemp.createTempSync('sfm-walk-'));
  tearDown(() => root.deleteSync(recursive: true));

  File write(String relative, String content, DateTime modified) {
    final file = File(p.joinAll([root.path, ...relative.split('/')]))
      ..createSync(recursive: true)
      ..writeAsStringSync(content);
    file.setLastModifiedSync(modified);
    return file;
  }

  test('walkFolder keeps structure and modification times', () async {
    write('Docs/2023/contract.pdf', '12345', DateTime.utc(2023, 5, 1, 12));
    write('Docs/notes.txt', 'hi', DateTime.utc(2024, 1, 2, 3, 4, 5));
    write('top.txt', 'x', DateTime.utc(2020, 7, 8, 9, 10, 11));
    Directory(p.join(root.path, 'Empty')).createSync();

    final scan = await walkFolder(root.path);

    expect(scan.path, root.path);
    expect(scan.name, p.basename(root.path));
    expect(scan.skipped, 0);
    expect(scan.entries.map((e) => (e.relativePath, e.isDirectory)).toList(), [
      ('Docs', true),
      ('Docs/2023', true),
      ('Docs/2023/contract.pdf', false),
      ('Docs/notes.txt', false),
      ('Empty', true),
      ('top.txt', false),
    ]);
    final contract = scan.entries.singleWhere((e) => e.relativePath == 'Docs/2023/contract.pdf');
    expect(contract.size, 5);
    expect(contract.modified.toUtc(), DateTime.utc(2023, 5, 1, 12));
    final top = scan.entries.singleWhere((e) => e.relativePath == 'top.txt');
    expect(top.modified.toUtc(), DateTime.utc(2020, 7, 8, 9, 10, 11));
  });

  test('walkFolder does not follow symbolic links', () async {
    write('a.txt', 'a', DateTime.utc(2022));
    Link(p.join(root.path, 'loop')).createSync(root.path);
    Link(p.join(root.path, 'alias.txt')).createSync(p.join(root.path, 'a.txt'));

    final scan = await walkFolder(root.path).timeout(const Duration(seconds: 10));

    expect(scan.entries.map((e) => e.relativePath), ['a.txt']);
    expect(scan.skipped, 2);
  }, skip: Platform.isWindows ? 'creating links needs developer mode on Windows' : false);

  test('walkFolder skips junk and counts unreadable entries', () async {
    write('keep.txt', 'k', DateTime.utc(2022));
    for (final junk in ['.DS_Store', 'Thumbs.db', 'desktop.ini', '._keep.txt', 'sub/.DS_Store']) {
      write(junk, 'j', DateTime.utc(2022));
    }
    final locked = Directory(p.join(root.path, 'locked'))..createSync();
    File(p.join(locked.path, 'secret.txt')).writeAsStringSync('s');
    Process.runSync('chmod', ['000', locked.path]);
    addTearDown(() => Process.runSync('chmod', ['755', locked.path]));

    final scan = await walkFolder(root.path);

    expect(scan.entries.map((e) => e.relativePath), ['keep.txt', 'sub']);
    expect(scan.skipped, 1);
  }, skip: Platform.isWindows || _isRoot() ? 'needs POSIX permissions and a non-root user' : false);

  test('describeFile reads name, size and modification time', () async {
    final file = write('Relatório final.pdf', '12345', DateTime.utc(2021, 3, 4, 5, 6, 7));
    final described = await describeFile(file.path);
    expect(described.path, file.path);
    expect(described.name, 'Relatório final.pdf');
    expect(described.size, 5);
    expect(described.modified.toUtc(), DateTime.utc(2021, 3, 4, 5, 6, 7));
    expect(described.mimeType, isNull);
  });
}
```

`apps/shared/sfm_platform/test/file_pickers_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  late Directory dir;
  setUp(() => dir = Directory.systemTemp.createTempSync('sfm-pick-'));
  tearDown(() => dir.deleteSync(recursive: true));

  File make(String name, String content) => File(p.join(dir.path, name))..writeAsStringSync(content);

  test('pickFiles describes every chosen file', () async {
    final a = make('a.pdf', '12345');
    final b = make('b.txt', 'hi');
    final pickers = FilePickers(
      openFiles: () async => [a.path, b.path],
      openFile: () async => fail('the single picker must not be used'),
    );
    final files = await pickers.pickFiles(allowMultiple: true);
    expect(files.map((f) => (f.path, f.name, f.size)).toList(), [(a.path, 'a.pdf', 5), (b.path, 'b.txt', 2)]);
  });

  test('pickFiles with allowMultiple false uses the single picker', () async {
    final a = make('a.pdf', '12345');
    final pickers = FilePickers(
      openFiles: () async => fail('the multiple picker must not be used'),
      openFile: () async => a.path,
    );
    expect((await pickers.pickFiles(allowMultiple: false)).single.name, 'a.pdf');
  });

  test('pickFiles returns an empty list when cancelled', () async {
    final pickers = FilePickers(openFile: () async => null);
    expect(await pickers.pickFiles(allowMultiple: false), isEmpty);
  });

  test('pickFolder walks the chosen folder', () async {
    make('inside.txt', 'x');
    final scan = await FilePickers(directory: () async => dir.path).pickFolder();
    expect(scan!.entries.map((e) => e.relativePath), ['inside.txt']);
  });

  test('pickFolder returns null when cancelled', () async {
    expect(await FilePickers(directory: () async => null).pickFolder(), isNull);
  });

  test('pickSaveLocation passes the suggested name and returns the chosen path', () async {
    String? asked;
    final pickers = FilePickers(saveLocation: (name) async {
      asked = name;
      return '/home/ana/Downloads/contract.pdf';
    });
    expect(await pickers.pickSaveLocation('contract.pdf'), '/home/ana/Downloads/contract.pdf');
    expect(asked, 'contract.pdf');
  });
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd apps/shared/sfm_platform && flutter test test/folder_walker_test.dart test/file_pickers_test.dart`
Expected: FAIL de compilação (`walkFolder`, `describeFile` e `FilePickers` não existem).

- [ ] **Step 3: Implement `folder_walker.dart` and `file_pickers.dart`**

Acrescente `path: 1.9.1` e `file_selector: 1.1.0` às dependências e exporte os dois arquivos em `lib/sfm_platform.dart`. Pontos que as assinaturas não fixam:

- `walkFolder` desce com `Directory.list(followLinks: false)`, uma pasta por vez. Um `Link` é contado em `skipped` e não é seguido nem listado. Uma `FileSystemException` ao listar uma pasta ou ao ler o `stat` de uma entrada conta 1 em `skipped` e tira aquela entrada (com o que houver dentro) do resultado. `relativePath` é `p.relative(entry, from: root)` com os separadores trocados por `/`. A lista final é ordenada por `relativePath` com `compareTo` de `String`, o que põe toda pasta antes do seu conteúdo.
- `describeFile` usa `File(path).stat()`: `name` é `p.basename(path)`, `mimeType` fica nulo (o servidor detecta o tipo).
- `FilePickers.pickFolder` passa o caminho escolhido a `walkFolder`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd apps/shared/sfm_platform && flutter test test/folder_walker_test.dart test/file_pickers_test.dart`
Expected: PASS, 10 testes (no Windows, 2 pulados).

- [ ] **Step 5: Commit**

```bash
git add apps/shared/sfm_platform apps/pubspec.lock
git commit -s -m "feat(apps): walk folders safely and wrap the native file pickers"
```

---

### Task 3: Transferências retomáveis sobre o plugin

O envio usa o protocolo tus que o P02 serve: o app (P08) cria o upload com o token de acesso e entrega a URL devolvida, que é a credencial; daqui em diante só ela é usada, então um envio em segundo plano não depende de renovar token. Cada tentativa é um único `PATCH` do deslocamento atual até o fim do arquivo, executado pelo plugin (que sobrevive à suspensão no Android e no iOS). O plugin não pode refazer um `PATCH` sozinho (o servidor responde 409 a um deslocamento velho), então as novas tentativas são deste módulo: perguntar o deslocamento com `HEAD` e mandar o resto. O estado de cada envio viaja no `metaData` da tarefa do plugin, para que uma falha entregue depois de o app ser morto e reaberto ainda possa ser retomada.

**Files:**
- Modify: `apps/shared/sfm_platform/pubspec.yaml` (dependência `background_downloader: 9.6.6`), `apps/shared/sfm_platform/lib/sfm_platform.dart`
- Create: `apps/shared/sfm_platform/lib/src/transfers/transfer_engine.dart`, `plugin_transfer_engine.dart`, `offset_probe.dart`, `resumable_transfers.dart`
- Create: `apps/shared/sfm_platform/lib/testing.dart`, `apps/shared/sfm_platform/lib/src/testing/fakes.dart` (dublês reusados pelos testes dos projetos de plataforma; nada do app os importa)
- Test: `apps/shared/sfm_platform/test/transfers/resumable_transfers_test.dart`, `offset_probe_test.dart`, `plugin_transfer_engine_test.dart`

**Interfaces:**
- Consumes: `UploadJob`, `DownloadJob`, `TransferProgress`, `TransferPhase` (Task 1).
- Produces:
  ```dart
  // transfer_engine.dart: what the plugin is asked to do, free of plugin types.
  class EngineUpload {
    const EngineUpload({required this.taskId, required this.filePath, required this.url, required this.headers, required this.contentType, required this.displayName, required this.metaData});
    final String taskId;
    final String filePath;
    final Uri url;
    final Map<String, String> headers;
    final String contentType;
    final String displayName;
    final String metaData;
  }
  class EngineDownload {
    const EngineDownload({required this.taskId, required this.url, required this.destinationPath, required this.displayName, required this.metaData});
    final String taskId;
    final Uri url;
    final String destinationPath;
    final String displayName;
    final String metaData;
  }
  enum EngineState { enqueued, running, paused, waitingToRetry, complete, failed, notFound, canceled }
  sealed class EngineEvent {
    const EngineEvent(this.taskId, this.metaData);
    final String taskId;
    final String metaData;
  }
  final class EngineProgress extends EngineEvent {
    const EngineProgress(super.taskId, super.metaData, {required this.fraction, required this.expectedBytes});
    final double fraction; // 0..1
    final int expectedBytes; // the size the plugin measures progress against; -1 when unknown
  }
  final class EngineStatus extends EngineEvent {
    const EngineStatus(super.taskId, super.metaData, {required this.state, this.httpStatus, this.headers = const {}});
    final EngineState state;
    final int? httpStatus;
    final Map<String, String> headers; // lower-case names
  }
  abstract interface class TransferEngine {
    /// Configures the engine and replays what happened while the app was not running.
    Future<void> start();
    Future<bool> enqueueUpload(EngineUpload upload);
    Future<bool> enqueueDownload(EngineDownload download);
    Future<bool> cancel(String taskId);
    Stream<EngineEvent> get events;
  }

  // plugin_transfer_engine.dart (background_downloader imported as `bd`)
  const uploadGroup = 'sfm-uploads';
  const downloadGroup = 'sfm-downloads';
  /// Texts of the notifications the plugin shows while it works; each may hold the token {displayName}.
  class TransferTexts {
    const TransferTexts({required this.uploading, required this.downloading, required this.finished, required this.failed});
    final String uploading;
    final String downloading;
    final String finished;
    final String failed;
  }
  class PluginTransferEngine implements TransferEngine {
    PluginTransferEngine({required TransferTexts texts});
  }
  @visibleForTesting bd.UploadTask uploadTaskFor(EngineUpload upload);
  @visibleForTesting bd.DownloadTask downloadTaskFor(EngineDownload download);
  /// Null for the plugin's final progress markers (negative fractions).
  @visibleForTesting EngineEvent? engineEventFor(bd.TaskUpdate update);

  // offset_probe.dart
  sealed class TusOffset { const TusOffset(); }
  final class TusOffsetKnown extends TusOffset { const TusOffsetKnown(this.offset); final int offset; } // == by value
  final class TusUploadGone extends TusOffset { const TusUploadGone(); } // == by type
  class TusProbeException implements Exception { const TusProbeException(this.message); final String message; }
  class OffsetProbe {
    OffsetProbe({HttpClient Function()? client});
    /// HEAD with Tus-Resumable: 1.0.0 and no Authorization. 200 or 204 with Upload-Offset → known;
    /// 404 or 410 → gone; any other answer, or no answer, → TusProbeException.
    Future<TusOffset> offset(Uri uploadUrl);
    /// Empty PATCH at Upload-Offset = size, to collect the result of an upload the server already
    /// finished. 204 → the Sfm-File-Id header (TusProbeException when missing); 404 or 410 → null;
    /// anything else → TusProbeException.
    Future<String?> finish(Uri uploadUrl, int size);
  }

  // resumable_transfers.dart
  Duration defaultBackoff(int stalls); // zero after progress, then 2, 4, 8 and 16 seconds
  class ResumableTransfers {
    ResumableTransfers({required TransferEngine engine, required OffsetProbe probe, Duration Function(int stalls) backoff = defaultBackoff, int maxStalls = 5});
    TransferEngine get engine;
    /// Starts the engine once; enqueue calls it too.
    Future<void> start();
    Future<void> enqueueUpload(UploadJob job);
    Future<void> enqueueDownload(DownloadJob job);
    /// Broadcast.
    Stream<TransferProgress> get updates;
    Future<void> cancel(String id);
  }
  ```
  Códigos de erro em `TransferProgress.errorCode`: `upload_stalled`, `upload_gone`, `download_unauthorized`, `not_found`, `download_failed`.

- [ ] **Step 1: Write the failing tests**

`apps/shared/sfm_platform/lib/src/testing/fakes.dart` (exportado por `lib/testing.dart`, que os testes importam como `package:sfm_platform/testing.dart`):

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

class FakeTransferEngine implements TransferEngine {
  final uploads = <EngineUpload>[];
  final downloads = <EngineDownload>[];
  final cancelled = <String>[];
  var started = 0;
  final _events = StreamController<EngineEvent>.broadcast(sync: true);

  void emit(EngineEvent event) => _events.add(event);

  @override
  Future<void> start() async => started++;
  @override
  Future<bool> enqueueUpload(EngineUpload upload) async => (uploads..add(upload)).isNotEmpty;
  @override
  Future<bool> enqueueDownload(EngineDownload download) async => (downloads..add(download)).isNotEmpty;
  @override
  Future<bool> cancel(String taskId) async => (cancelled..add(taskId)).isNotEmpty;
  @override
  Stream<EngineEvent> get events => _events.stream;
}

/// Answers from queues filled by the test, in order.
class FakeOffsetProbe implements OffsetProbe {
  final offsets = <TusOffset>[];
  final finishes = <String?>[];
  final probed = <Uri>[];
  final finished = <(Uri, int)>[];

  @override
  Future<TusOffset> offset(Uri uploadUrl) async {
    probed.add(uploadUrl);
    return offsets.removeAt(0);
  }

  @override
  Future<String?> finish(Uri uploadUrl, int size) async {
    finished.add((uploadUrl, size));
    return finishes.removeAt(0);
  }
}

/// Lets queued microtasks and zero-length timers run.
Future<void> settle() async {
  for (var i = 0; i < 20; i++) {
    await Future<void>.delayed(Duration.zero);
  }
}
```

`apps/shared/sfm_platform/test/transfers/resumable_transfers_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  late FakeTransferEngine engine;
  late FakeOffsetProbe probe;
  late ResumableTransfers transfers;
  late List<TransferProgress> updates;
  final url = Uri.parse('https://sfm.example/v1/uploads/abc');
  final content = Uri.parse('https://sfm.example/v1/files/n1/content?t=abc');

  UploadJob job({int size = 100, int offset = 0}) =>
      UploadJob(id: 'u1', localPath: '/data/a.bin', uploadUrl: url, size: size, offset: offset, displayName: 'a.bin');

  void failLast({EngineState state = EngineState.failed, int? httpStatus}) {
    final last = engine.uploads.last;
    engine.emit(EngineStatus(last.taskId, last.metaData, state: state, httpStatus: httpStatus));
  }

  setUp(() {
    engine = FakeTransferEngine();
    probe = FakeOffsetProbe();
    transfers = ResumableTransfers(engine: engine, probe: probe, backoff: (_) => Duration.zero);
    updates = [];
    transfers.updates.listen(updates.add);
  });

  test('upload request carries the tus headers and no Authorization', () async {
    await transfers.enqueueUpload(job());
    final upload = engine.uploads.single;
    expect(engine.started, 1);
    expect(upload.url, url);
    expect(upload.filePath, '/data/a.bin');
    expect(upload.displayName, 'a.bin');
    expect(upload.contentType, 'application/offset+octet-stream');
    expect(upload.headers, {'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Range': 'bytes=0-'});
    expect(upload.headers.keys.map((k) => k.toLowerCase()), isNot(contains('authorization')));
    expect(updates.single, const TransferProgress(id: 'u1', phase: TransferPhase.queued, bytesDone: 0, bytesTotal: 100));
  });

  test('a failed PATCH resumes from the offset the server reports', () async {
    await transfers.enqueueUpload(job());
    probe.offsets.add(const TusOffsetKnown(40));
    failLast(httpStatus: 409);
    await settle();
    expect(probe.probed, [url]);
    expect(engine.uploads, hasLength(2));
    expect(engine.uploads.last.headers, {'Tus-Resumable': '1.0.0', 'Upload-Offset': '40', 'Range': 'bytes=40-'});
    expect(engine.uploads.last.taskId, isNot(engine.uploads.first.taskId));
    expect(updates.map((u) => u.phase), isNot(contains(TransferPhase.failed)));
  });

  test('gives up after five attempts without progress and reports upload_stalled', () async {
    await transfers.enqueueUpload(job());
    for (var i = 0; i < 6; i++) {
      probe.offsets.add(const TusOffsetKnown(40));
      failLast();
      await settle();
    }
    // Attempt 1 moves the server from 0 to 40; attempts 2 to 6 never move it.
    expect(engine.uploads, hasLength(6));
    expect(updates.last,
        const TransferProgress(id: 'u1', phase: TransferPhase.failed, bytesDone: 40, bytesTotal: 100, errorCode: 'upload_stalled'));
  });

  test('a server offset equal to the size finishes the upload without another PATCH', () async {
    await transfers.enqueueUpload(job());
    probe.offsets.add(const TusOffsetKnown(100));
    probe.finishes.add('node-1');
    failLast();
    await settle();
    expect(engine.uploads, hasLength(1));
    expect(probe.finished, [(url, 100)]);
    expect(updates.last,
        const TransferProgress(id: 'u1', phase: TransferPhase.completed, bytesDone: 100, bytesTotal: 100, fileId: 'node-1'));
  });

  test('a completed PATCH reports the file id from Sfm-File-Id', () async {
    await transfers.enqueueUpload(job());
    final upload = engine.uploads.single;
    engine.emit(EngineStatus(upload.taskId, upload.metaData,
        state: EngineState.complete, httpStatus: 204, headers: {'sfm-file-id': 'node-9', 'upload-offset': '100'}));
    await settle();
    expect(probe.probed, isEmpty);
    expect(updates.last,
        const TransferProgress(id: 'u1', phase: TransferPhase.completed, bytesDone: 100, bytesTotal: 100, fileId: 'node-9'));
  });

  test('an upload the server no longer knows fails with upload_gone', () async {
    await transfers.enqueueUpload(job());
    probe.offsets.add(const TusUploadGone());
    probe.finishes.add(null);
    failLast(state: EngineState.notFound, httpStatus: 404);
    await settle();
    expect(updates.last.phase, TransferPhase.failed);
    expect(updates.last.errorCode, 'upload_gone');
  });

  test('progress is reported in bytes of the whole file from the resumed offset', () async {
    await transfers.enqueueUpload(job(offset: 40));
    final upload = engine.uploads.single;
    engine.emit(EngineProgress(upload.taskId, upload.metaData, fraction: 0.5, expectedBytes: 100)); // desktop: share of the file
    engine.emit(EngineProgress(upload.taskId, upload.metaData, fraction: 0.5, expectedBytes: 60)); // share of what is sent
    engine.emit(EngineProgress(upload.taskId, upload.metaData, fraction: 0.5, expectedBytes: -1)); // size unknown
    await settle();
    expect(updates.where((u) => u.phase == TransferPhase.running).map((u) => u.bytesDone), [90, 70, 70]);
  });

  test('a failure delivered after a restart resumes from metaData alone', () async {
    final before = FakeTransferEngine();
    await ResumableTransfers(engine: before, probe: FakeOffsetProbe(), backoff: (_) => Duration.zero).enqueueUpload(
        UploadJob(id: 'u7', localPath: '/data/b.bin', uploadUrl: url, size: 50, offset: 10, displayName: 'b.bin'));
    final lost = before.uploads.single; // the app dies here; a new process gets the failure

    probe.offsets.add(const TusOffsetKnown(25));
    engine.emit(EngineStatus(lost.taskId, lost.metaData, state: EngineState.failed));
    await settle();

    expect(engine.uploads.single.filePath, '/data/b.bin');
    expect(engine.uploads.single.headers['Upload-Offset'], '25');
    expect(updates.last.id, 'u7');
  });

  test('cancel stops the job and later failures are ignored', () async {
    await transfers.enqueueUpload(job());
    final upload = engine.uploads.single;
    await transfers.cancel('u1');
    expect(engine.cancelled, [upload.taskId]);
    expect(updates.last.phase, TransferPhase.canceled);
    engine.emit(EngineStatus(upload.taskId, upload.metaData, state: EngineState.failed));
    await settle();
    expect(probe.probed, isEmpty);
  });

  test('a zero-byte upload finishes without a PATCH', () async {
    probe.finishes.add('node-0');
    await transfers.enqueueUpload(job(size: 0));
    await settle();
    expect(engine.uploads, isEmpty);
    expect(updates.last,
        const TransferProgress(id: 'u1', phase: TransferPhase.completed, bytesDone: 0, bytesTotal: 0, fileId: 'node-0'));
  });

  test('a download reports progress and completion in bytes', () async {
    await transfers.enqueueDownload(DownloadJob(id: 'd1', url: content, destinationPath: '/data/a.bin', displayName: 'a.bin'));
    final download = engine.downloads.single;
    expect(download.taskId, 'd1');
    expect(download.url, content);
    engine.emit(EngineProgress('d1', download.metaData, fraction: 0.25, expectedBytes: 400));
    engine.emit(EngineStatus('d1', download.metaData, state: EngineState.complete, httpStatus: 200));
    await settle();
    expect(updates.skip(1).toList(), const [
      TransferProgress(id: 'd1', phase: TransferPhase.running, bytesDone: 100, bytesTotal: 400),
      TransferProgress(id: 'd1', phase: TransferPhase.completed, bytesDone: 400, bytesTotal: 400),
    ]);
  });

  test('an expired content URL reports download_unauthorized', () async {
    await transfers.enqueueDownload(DownloadJob(id: 'd1', url: content, destinationPath: '/data/a.bin', displayName: 'a.bin'));
    engine.emit(EngineStatus('d1', engine.downloads.single.metaData, state: EngineState.failed, httpStatus: 403));
    await settle();
    expect(updates.last.errorCode, 'download_unauthorized');
  });
}
```

`apps/shared/sfm_platform/test/transfers/offset_probe_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  late HttpServer server;
  late List<(String, HttpHeaders)> seen;
  late void Function(HttpResponse) answer;

  setUp(() async {
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    seen = [];
    server.listen((request) async {
      await request.drain<void>();
      seen.add((request.method, request.headers));
      answer(request.response);
      await request.response.close();
    });
  });
  tearDown(() => server.close(force: true));

  Uri upload() => Uri.parse('http://127.0.0.1:${server.port}/v1/uploads/abc');

  test('offset reads Upload-Offset from a HEAD with the tus header and no Authorization', () async {
    answer = (r) => r
      ..statusCode = 200
      ..headers.set('Upload-Offset', '42')
      ..headers.set('Upload-Length', '100');
    expect(await OffsetProbe().offset(upload()), const TusOffsetKnown(42));
    final (method, headers) = seen.single;
    expect(method, 'HEAD');
    expect(headers.value('tus-resumable'), '1.0.0');
    expect(headers.value('authorization'), isNull);
  });

  test('offset reports a gone upload for 404 and 410', () async {
    for (final status in [404, 410]) {
      answer = (r) => r.statusCode = status;
      expect(await OffsetProbe().offset(upload()), const TusUploadGone(), reason: '$status');
    }
  });

  test('offset fails on a server error instead of guessing', () async {
    answer = (r) => r.statusCode = 500;
    await expectLater(OffsetProbe().offset(upload()), throwsA(isA<TusProbeException>()));
  });

  test('offset fails when the server is unreachable', () async {
    final dead = upload();
    await server.close(force: true);
    await expectLater(OffsetProbe().offset(dead), throwsA(isA<TusProbeException>()));
  });

  test('finish sends an empty PATCH at the size and returns Sfm-File-Id', () async {
    answer = (r) => r
      ..statusCode = 204
      ..headers.set('Sfm-File-Id', 'node-1');
    expect(await OffsetProbe().finish(upload(), 100), 'node-1');
    final (method, headers) = seen.single;
    expect(method, 'PATCH');
    expect(headers.value('upload-offset'), '100');
    expect(headers.value('content-length'), '0');
    expect(headers.contentType?.mimeType, 'application/offset+octet-stream');
    expect(headers.value('tus-resumable'), '1.0.0');
  });

  test('finish returns null when the upload is gone', () async {
    answer = (r) => r.statusCode = 404;
    expect(await OffsetProbe().finish(upload(), 100), isNull);
  });
}
```

`apps/shared/sfm_platform/test/transfers/plugin_transfer_engine_test.dart` (com `import 'package:background_downloader/background_downloader.dart' as bd;`):

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  final file = p.join(Directory.systemTemp.path, 'a.bin');
  final upload = EngineUpload(
    taskId: 'u1.1',
    filePath: file,
    url: Uri.parse('https://sfm.example/v1/uploads/abc'),
    headers: const {'Tus-Resumable': '1.0.0', 'Upload-Offset': '40', 'Range': 'bytes=40-'},
    contentType: 'application/offset+octet-stream',
    displayName: 'a.bin',
    metaData: '{"v":1}',
  );

  test('uploads become binary PATCH tasks without plugin retries', () {
    final task = uploadTaskFor(upload);
    expect(task.taskId, 'u1.1');
    expect(task.url, 'https://sfm.example/v1/uploads/abc');
    expect(task.httpRequestMethod, 'PATCH');
    expect(task.post, 'binary');
    expect(task.mimeType, 'application/offset+octet-stream');
    expect(task.headers, {'Tus-Resumable': '1.0.0', 'Upload-Offset': '40', 'Range': 'bytes=40-'});
    expect(task.retries, 0);
    expect(task.priority, 0);
    expect(task.group, uploadGroup);
    expect(task.updates, bd.Updates.statusAndProgress);
    expect(task.baseDirectory, bd.BaseDirectory.root);
    expect(p.join(task.directory, task.filename), file);
    expect(task.displayName, 'a.bin');
    expect(task.metaData, '{"v":1}');
  });

  test('downloads may pause and retry three times', () {
    final task = downloadTaskFor(EngineDownload(
        taskId: 'd1', url: Uri.parse('https://sfm.example/c?t=x'), destinationPath: file, displayName: 'a.bin', metaData: 'm'));
    expect(task.allowPause, isTrue);
    expect(task.retries, 3);
    expect(task.priority, 0);
    expect(task.group, downloadGroup);
    expect(task.baseDirectory, bd.BaseDirectory.root);
    expect(p.join(task.directory, task.filename), file);
  });

  test('status updates keep the HTTP status and lower-case headers', () {
    final task = uploadTaskFor(upload);
    final event = engineEventFor(bd.TaskStatusUpdate(task, bd.TaskStatus.complete, null, '', const {'Sfm-File-Id': 'node-1'}, 204));
    expect(event, isA<EngineStatus>());
    final status = event! as EngineStatus;
    expect((status.taskId, status.metaData, status.state, status.httpStatus), ('u1.1', '{"v":1}', EngineState.complete, 204));
    expect(status.headers, {'sfm-file-id': 'node-1'});
  });

  test('a failure keeps the status code of the HTTP exception', () {
    final event = engineEventFor(bd.TaskStatusUpdate(uploadTaskFor(upload), bd.TaskStatus.failed, bd.TaskHttpException('conflict', 409)));
    expect((event! as EngineStatus).httpStatus, 409);
    expect((event as EngineStatus).state, EngineState.failed);
  });

  test('progress carries the fraction and the size; final markers are dropped', () {
    final task = uploadTaskFor(upload);
    final progress = engineEventFor(bd.TaskProgressUpdate(task, 0.5, 100))! as EngineProgress;
    expect((progress.fraction, progress.expectedBytes), (0.5, 100));
    expect(engineEventFor(bd.TaskProgressUpdate(task, -1.0)), isNull);
  });
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd apps/shared/sfm_platform && flutter test test/transfers/`
Expected: FAIL de compilação (`ResumableTransfers`, `OffsetProbe`, `EngineUpload` e as funções de mapeamento não existem).

- [ ] **Step 3: Implement the four files**

Acrescente `background_downloader: 9.6.6` às dependências e exporte `transfer_engine.dart`, `offset_probe.dart`, `resumable_transfers.dart` e `plugin_transfer_engine.dart` em `lib/sfm_platform.dart` (este último com `show PluginTransferEngine, TransferTexts, uploadGroup, downloadGroup`). `lib/testing.dart` exporta `src/testing/fakes.dart`. O construtor de `PluginTransferEngine` não chama `FileDownloader()`: o singleton do plugin registra canais ao nascer, e isso só pode acontecer depois de `runSfm` inicializar o binding (`start()` e os demais métodos o obtêm). Importe o plugin sempre com o prefixo `bd`, porque ele também tem tipos chamados `UploadTask` e `DownloadTask`.

`OffsetProbe`: `HttpClient` do `dart:io` com `connectionTimeout` de 15 s e 30 s de espera pela resposta; cabeçalhos `Tus-Resumable: 1.0.0` em toda requisição; no `finish`, `Upload-Offset: <size>`, `Content-Type: application/offset+octet-stream` e corpo vazio (`Content-Length: 0`). Qualquer `SocketException`, `HttpException` ou `TimeoutException` vira `TusProbeException`.

`PluginTransferEngine`: `uploadTaskFor` usa `bd.UploadTask.fromFile(file: File(filePath), taskId, url, headers, httpRequestMethod: 'PATCH', post: 'binary', mimeType: contentType, group: uploadGroup, updates: bd.Updates.statusAndProgress, retries: 0, priority: 0, displayName, metaData)`; `downloadTaskFor` usa `bd.DownloadTask(taskId, url, baseDirectory: bd.BaseDirectory.root, directory: p.dirname(...), filename: p.basename(...), group: downloadGroup, updates: bd.Updates.statusAndProgress, retries: 3, allowPause: true, priority: 0, displayName, metaData)`. `engineEventFor` traduz `TaskStatus` para o `EngineState` de mesmo nome, tira `httpStatus` de `responseStatusCode` ou, numa falha, de `TaskHttpException.httpResponseCode`, e põe os nomes dos cabeçalhos em minúsculas. `start()` faz, nesta ordem, uma única vez: `configure(androidConfig: [(bd.Config.runInForeground, true)], iOSConfig: [(bd.Config.resourceTimeout, const Duration(days: 7))])`; `configureNotificationForGroup(uploadGroup, running: TaskNotification(texts.uploading, ''), complete: TaskNotification(texts.finished, ''), error: TaskNotification(texts.failed, ''), progressBar: true)` e o mesmo para `downloadGroup` com `texts.downloading`; assina `FileDownloader().updates` repassando o que `engineEventFor` devolver; e chama `FileDownloader().start(autoCleanDatabase: true)`, que reprograma tarefas mortas e entrega o que aconteceu com o app fechado.

`ResumableTransfers` assina `engine.events` no construtor (é um `Stream` Dart, nenhum canal é tocado) e segue estas regras, que as assinaturas não determinam:

1. O `metaData` de cada tentativa de envio é o JSON `{"v":1,"kind":"upload","id":<job>,"path":<arquivo>,"url":<url>,"size":<n>,"offset":<deslocamento desta tentativa>,"stalls":<n>,"attempt":<n>,"name":<nome>}`; o de um download é `{"v":1,"kind":"download","id":<job>}`. Todo evento é interpretado pelo `metaData`, nunca por estado em memória, salvo a lista de cancelados.
2. Uma tentativa é um `EngineUpload` com `taskId` `<job>.<attempt>`, cabeçalhos exatamente `Tus-Resumable: 1.0.0`, `Upload-Offset: <offset>` e `Range: bytes=<offset>-`, e `contentType` `application/offset+octet-stream`. `enqueueUpload` emite `queued` com `bytesDone = offset` e manda a tentativa 1; se `offset >= size`, vai direto ao passo 6.
3. `EngineProgress`: `bytesDone = offset + fraction × expectedBytes` (ou `fraction × (size − offset)` quando `expectedBytes` é -1), arredondado e limitado a `[offset, size]`; emite `running`.
4. `EngineStatus` `complete` com `sfm-file-id` nos cabeçalhos: emite `completed` com `bytesDone = size` e o `fileId`. Sem esse cabeçalho, segue o passo 5 como se tivesse falhado.
5. `failed` ou `notFound` (e `complete` sem `sfm-file-id`): pergunta `probe.offset(url)`. Deslocamento conhecido `n`: se `n >= size`, passo 6; se `n > offset`, `stalls` volta a 0; senão, `stalls + 1`. Com `stalls >= maxStalls`, emite `failed` com `upload_stalled` e `bytesDone = n`; senão espera `backoff(stalls)` e manda a tentativa seguinte a partir de `n`. `TusUploadGone`: passo 6. `TusProbeException`: conta como tentativa sem avanço e, depois da espera, pergunta de novo.
6. Conclusão: `probe.finish(url, size)`. Um id: emite `completed` com `bytesDone = size`. `null`: emite `failed` com `upload_gone`. `TusProbeException`: conta como tentativa sem avanço, como no passo 5.
7. `canceled` emite `canceled`. `waitingToRetry`, `enqueued`, `paused` e `running` não emitem nada (o estado `running` sai do progresso).
8. Downloads: `taskId` é o id do job; progresso em bytes é `fraction × expectedBytes` (total `-1` se desconhecido); `complete` emite `completed` com `bytesDone = bytesTotal = ` último total conhecido; `failed` com HTTP 401 ou 403 vira `download_unauthorized`, `notFound` vira `not_found`, o resto `download_failed`.
9. `cancel(id)` cancela no engine a tentativa atual do job, guarda o id num conjunto de cancelados (eventos posteriores daquele job são ignorados) e emite `canceled`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd apps/shared/sfm_platform && flutter test test/transfers/`
Expected: PASS, 23 testes.

- [ ] **Step 5: Commit**

```bash
git add apps/shared/sfm_platform apps/pubspec.lock
git commit -s -m "feat(apps): resume tus uploads from the server offset on top of background_downloader"
```

---

### Task 4: Textos, canal nativo, notificações, abrir e revelar arquivo

**Files:**
- Modify: `apps/shared/sfm_platform/pubspec.yaml` (dependências `flutter_localizations` do SDK, `intl: 0.20.3` (a versão do P08), `flutter_local_notifications: 23.0.3`, `open_file: 4.0.0`, `dbus: 0.8.1`; `flutter: generate: true`), `apps/shared/sfm_platform/lib/sfm_platform.dart`, `apps/shared/sfm_platform/lib/src/testing/fakes.dart` (acrescenta `FakeNotificationBackend`)
- Create: `apps/shared/sfm_platform/l10n.yaml`, `lib/l10n/platform_en.arb`, `lib/l10n/platform_pt.arb`, `lib/src/l10n/` (gerado), `lib/src/platform_strings.dart`, `lib/src/native_channel.dart`, `lib/src/local_notifier.dart`, `lib/src/file_opener.dart`, `lib/src/file_revealer.dart`
- Test: `apps/shared/sfm_platform/test/platform_strings_test.dart`, `native_channel_test.dart`, `local_notifier_test.dart`, `file_opener_test.dart`, `file_revealer_test.dart`

**Interfaces:**
- Consumes: `NotificationRequest` (Task 1); `TransferTexts` (Task 3).
- Produces:
  ```dart
  // platform_strings.dart (PlatformLocalizations is generated by flutter gen-l10n)
  /// Portuguese for any 'pt' locale, English otherwise. Defaults to the system locale.
  PlatformLocalizations platformStrings([Locale? locale]);
  /// Notification texts for the transfer plugin; the file name is its token {displayName}.
  TransferTexts transferTexts(PlatformLocalizations strings);

  // native_channel.dart
  const nativeChannelName = 'com.syvoray.sfm/native';
  class SfmNativeChannel {
    SfmNativeChannel({MethodChannel channel = const MethodChannel(nativeChannelName)});
    Future<bool> requestMicrophone();                 // Dart -> native 'requestMicrophone' -> bool
    Future<bool> reveal(String path);                  // Dart -> native 'reveal' {'path'} -> bool
    Future<List<Map<String, Object?>>> drainShares();  // Dart -> native 'drainShares' -> list of batches
    Stream<void> get sharesAvailable;                  // native -> Dart 'sharesAvailable'
    Stream<List<String>> get drops;                    // native -> Dart 'filesDropped' {'paths': [...]}
    Stream<String> get menuCommands;                   // native -> Dart 'menuCommand' {'command': ...}
  }

  // local_notifier.dart
  /// FNV-1a (32 bits) of the UTF-8 bytes, masked to 31 bits: a stable, positive int id.
  int notificationIdFor(String id);
  abstract interface class NotificationBackend {
    Future<void> initialize();
    Future<bool> requestPermission();
    Future<void> show(int id, String title, String body);
  }
  class PluginNotificationBackend implements NotificationBackend {
    PluginNotificationBackend({required PlatformLocalizations strings});
  }
  class LocalNotifier {
    LocalNotifier({required NotificationBackend backend});
    NotificationBackend get backend;
    /// Initializes and asks the user once per process. True when notifications may be shown.
    Future<bool> ensurePermission();
    /// Shows nothing when the user refused.
    Future<void> show(NotificationRequest request);
  }

  // file_opener.dart
  class FileOpenException implements Exception {
    const FileOpenException(this.code); // file_not_found | no_app | permission_denied | open_failed | reveal_failed
    final String code;
  }
  class FileOpener {
    FileOpener({Future<OpenResult> Function(String path)? open}); // default: OpenFile.open
    Future<void> open(String path);
  }

  // file_revealer.dart
  abstract interface class FileRevealer {
    Future<void> reveal(String path);
  }
  /// macOS and Windows: the native side selects the file in Finder or Explorer.
  class ChannelRevealer implements FileRevealer {
    ChannelRevealer(SfmNativeChannel channel);
  }
  /// Linux: org.freedesktop.FileManager1.ShowItems over D-Bus, else xdg-open on the folder.
  class LinuxRevealer implements FileRevealer {
    LinuxRevealer({Future<void> Function(String fileUri)? showItem, Future<ProcessResult> Function(String executable, List<String> arguments)? run});
  }
  ```
  Formato de um lote em `drainShares` (o mesmo no Android e no iOS): `{"id": String, "items": [{"kind": "file", "path": String, "name": String, "mime": String, "size": int, "modified_ms": int} | {"kind": "text", "text": String}]}`.

- [ ] **Step 1: Write the failing tests**

`apps/shared/sfm_platform/test/platform_strings_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  test('Portuguese for any pt locale, English otherwise', () {
    expect(platformStrings(const Locale('pt', 'BR')).notificationOpen, 'Abrir');
    expect(platformStrings(const Locale('pt')).transferUploading('a.pdf'), 'Enviando a.pdf');
    expect(platformStrings(const Locale('de')).notificationOpen, 'Open');
  });

  test('transfer texts carry the plugin token for the file name', () {
    final texts = transferTexts(platformStrings(const Locale('en')));
    expect(texts.uploading, 'Uploading {displayName}');
    expect(texts.downloading, 'Downloading {displayName}');
    expect(texts.finished, '{displayName} finished');
    expect(texts.failed, '{displayName} failed');
  });
}
```

`apps/shared/sfm_platform/test/native_channel_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  const channel = MethodChannel(nativeChannelName);
  late List<MethodCall> calls;

  setUp(() {
    calls = [];
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call);
      return switch (call.method) {
        'requestMicrophone' => true,
        'reveal' => false,
        'drainShares' => [
            {'id': 'b1', 'items': [{'kind': 'text', 'text': 'hello'}]},
          ],
        _ => null,
      };
    });
  });
  tearDown(() => messenger.setMockMethodCallHandler(channel, null));

  Future<void> fromNative(String method, [Object? arguments]) => messenger.handlePlatformMessage(
      nativeChannelName, const StandardMethodCodec().encodeMethodCall(MethodCall(method, arguments)), (_) {});

  test('outgoing calls use the method names of the protocol', () async {
    final native = SfmNativeChannel();
    expect(await native.requestMicrophone(), isTrue);
    expect(await native.reveal('/data/a.pdf'), isFalse);
    expect(await native.drainShares(), [
      {'id': 'b1', 'items': [{'kind': 'text', 'text': 'hello'}]},
    ]);
    expect(calls.map((c) => (c.method, c.arguments)), [
      ('requestMicrophone', null),
      ('reveal', {'path': '/data/a.pdf'}),
      ('drainShares', null),
    ]);
  });

  test('calls from the native side reach the three streams', () async {
    final native = SfmNativeChannel();
    final drops = <List<String>>[];
    final commands = <String>[];
    var available = 0;
    native.drops.listen(drops.add);
    native.menuCommands.listen(commands.add);
    native.sharesAvailable.listen((_) => available++);

    await fromNative('filesDropped', {'paths': ['/data/a.pdf', '/data/Docs']});
    await fromNative('menuCommand', {'command': 'upload_folder'});
    await fromNative('sharesAvailable');

    expect(drops, [['/data/a.pdf', '/data/Docs']]);
    expect(commands, ['upload_folder']);
    expect(available, 1);
  });

  test('constructing the channel wrapper sends nothing', () {
    SfmNativeChannel();
    expect(calls, isEmpty);
  });
}
```

Acrescente a `lib/src/testing/fakes.dart`:

```dart
class FakeNotificationBackend implements NotificationBackend {
  FakeNotificationBackend({this.allowed = true});
  final bool allowed;
  var initialized = 0;
  var asked = 0;
  final shown = <(int, String, String)>[];
  @override
  Future<void> initialize() async => initialized++;
  @override
  Future<bool> requestPermission() async {
    asked++;
    return allowed;
  }
  @override
  Future<void> show(int id, String title, String body) async => shown.add((id, title, body));
}
```

`apps/shared/sfm_platform/test/local_notifier_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  test('notificationIdFor is stable and positive', () {
    expect(notificationIdFor('upload:abc'), 2018814934);
    expect(notificationIdFor('upload:abd'), 2069147791);
    expect(notificationIdFor(''), 18652613);
  });

  test('show initializes once, asks once and uses the stable id', () async {
    final backend = FakeNotificationBackend();
    final notifier = LocalNotifier(backend: backend);
    await notifier.show(const NotificationRequest(id: 'upload:abc', title: 'Upload finished', body: 'a.pdf'));
    await notifier.show(const NotificationRequest(id: 'upload:abd', title: 'Upload failed', body: 'b.pdf'));
    expect(backend.initialized, 1);
    expect(backend.asked, 1);
    expect(backend.shown, [(2018814934, 'Upload finished', 'a.pdf'), (2069147791, 'Upload failed', 'b.pdf')]);
  });

  test('nothing is shown when the user refused', () async {
    final backend = FakeNotificationBackend(allowed: false);
    final notifier = LocalNotifier(backend: backend);
    expect(await notifier.ensurePermission(), isFalse);
    await notifier.show(const NotificationRequest(id: 'x', title: 't', body: 'b'));
    expect(backend.shown, isEmpty);
    expect(backend.asked, 1);
  });
}
```

`apps/shared/sfm_platform/test/file_opener_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  test('a done result opens quietly', () async {
    String? opened;
    await FileOpener(open: (path) async {
      opened = path;
      return OpenResult();
    }).open('/data/a.pdf');
    expect(opened, '/data/a.pdf');
  });

  test('every failure becomes a stable code', () async {
    const codes = {
      ResultType.fileNotFound: 'file_not_found',
      ResultType.noAppToOpen: 'no_app',
      ResultType.permissionDenied: 'permission_denied',
      ResultType.error: 'open_failed',
    };
    for (final MapEntry(key: type, value: code) in codes.entries) {
      final opener = FileOpener(open: (_) async => OpenResult(type: type, message: 'x'));
      await expectLater(opener.open('/data/a.pdf'),
          throwsA(isA<FileOpenException>().having((e) => e.code, 'code', code)), reason: '$type');
    }
  });
}
```

`apps/shared/sfm_platform/test/file_revealer_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late File file;
  setUp(() {
    dir = Directory.systemTemp.createTempSync('sfm-reveal-');
    file = File(p.join(dir.path, 'My Docs', 'a.pdf'))..createSync(recursive: true);
  });
  tearDown(() => dir.deleteSync(recursive: true));

  test('Linux reveal asks the file manager for the file URI', () async {
    final asked = <String>[];
    await LinuxRevealer(showItem: (uri) async => asked.add(uri), run: (_, __) async => fail('no fallback expected'))
        .reveal(file.path);
    expect(asked, [Uri.file(file.path).toString()]);
    expect(asked.single, contains('My%20Docs'));
  });

  test('Linux reveal falls back to xdg-open on the folder', () async {
    final ran = <(String, List<String>)>[];
    await LinuxRevealer(
      showItem: (_) async => throw Exception('no file manager on the bus'),
      run: (exe, args) async {
        ran.add((exe, args));
        return ProcessResult(1, 0, '', '');
      },
    ).reveal(file.path);
    expect(ran, [('xdg-open', [p.dirname(file.path)])]);
  });

  test('a missing file is reported before anything runs', () async {
    final revealer = LinuxRevealer(showItem: (_) async => fail('must not run'), run: (_, __) async => fail('must not run'));
    await expectLater(revealer.reveal(p.join(dir.path, 'gone.pdf')),
        throwsA(isA<FileOpenException>().having((e) => e.code, 'code', 'file_not_found')));
  });

  test('a native refusal to reveal is reported', () async {
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    const channel = MethodChannel(nativeChannelName);
    messenger.setMockMethodCallHandler(channel, (call) async => false);
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    await expectLater(ChannelRevealer(SfmNativeChannel()).reveal(file.path),
        throwsA(isA<FileOpenException>().having((e) => e.code, 'code', 'reveal_failed')));
  });
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd apps/shared/sfm_platform && flutter test test/platform_strings_test.dart test/native_channel_test.dart test/local_notifier_test.dart test/file_opener_test.dart test/file_revealer_test.dart`
Expected: FAIL de compilação (nenhum dos tipos existe).

- [ ] **Step 3: Criar os textos e gerar a classe de traduções**

`apps/shared/sfm_platform/l10n.yaml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
arb-dir: lib/l10n
template-arb-file: platform_en.arb
output-localization-file: platform_localizations.dart
output-class: PlatformLocalizations
output-dir: lib/src/l10n
nullable-getter: false
header: "// Code generated by flutter gen-l10n. DO NOT EDIT."
```

`lib/l10n/platform_en.arb`:

```json
{
  "@@locale": "en",
  "notificationChannelName": "SFM",
  "@notificationChannelName": {"description": "Name of the Android notification channel for SFM messages."},
  "notificationChannelDescription": "Finished and failed transfers and other messages from SFM.",
  "@notificationChannelDescription": {"description": "Description of the Android notification channel."},
  "notificationOpen": "Open",
  "@notificationOpen": {"description": "Default action of a notification on Linux."},
  "transferUploading": "Uploading {name}",
  "@transferUploading": {"description": "Shown while a file is sent; name is the file name.", "placeholders": {"name": {"type": "String"}}},
  "transferDownloading": "Downloading {name}",
  "@transferDownloading": {"description": "Shown while a file is received.", "placeholders": {"name": {"type": "String"}}},
  "transferFinished": "{name} finished",
  "@transferFinished": {"description": "A transfer ended well.", "placeholders": {"name": {"type": "String"}}},
  "transferFailed": "{name} failed",
  "@transferFailed": {"description": "A transfer ended with an error.", "placeholders": {"name": {"type": "String"}}}
}
```

`lib/l10n/platform_pt.arb`:

```json
{
  "@@locale": "pt",
  "notificationChannelName": "SFM",
  "notificationChannelDescription": "Transferências concluídas ou com erro e outros avisos do SFM.",
  "notificationOpen": "Abrir",
  "transferUploading": "Enviando {name}",
  "transferDownloading": "Baixando {name}",
  "transferFinished": "{name} concluído",
  "transferFailed": "{name} falhou"
}
```

Run: `cd apps/shared/sfm_platform && flutter gen-l10n`
Expected: `lib/src/l10n/platform_localizations.dart`, `platform_localizations_en.dart` e `platform_localizations_pt.dart`, cada um começando com `// Code generated by flutter gen-l10n. DO NOT EDIT.` (é o que os isenta do verificador de cabeçalho do P01).

- [ ] **Step 4: Implement the five files**

Acrescente as dependências da lista de arquivos e exporte `platform_strings.dart`, `native_channel.dart`, `local_notifier.dart`, `file_opener.dart` e `file_revealer.dart` em `lib/sfm_platform.dart`. O que as assinaturas não fixam:

- `platformStrings` usa `lookupPlatformLocalizations` (gerado) com `Locale('pt')` quando `languageCode == 'pt'` e `Locale('en')` nos demais casos; o padrão é `PlatformDispatcher.instance.locale` (`dart:ui`). `transferTexts` passa o texto literal `{displayName}` como `name`.
- `SfmNativeChannel` registra o `setMethodCallHandler` na primeira vez que alguém escuta um dos três fluxos ou faz uma chamada, nunca no construtor. Os três fluxos são `broadcast`. Uma chamada do lado nativo que chega antes disso se perde de propósito: o lado Dart sempre drena ao começar (Task 5), então nada depende dela.
- `PluginNotificationBackend.initialize` chama `FlutterLocalNotificationsPlugin().initialize(settings: InitializationSettings(...))` com: Android `AndroidInitializationSettings('@mipmap/ic_launcher')`; iOS e macOS `DarwinInitializationSettings(requestAlertPermission: false, requestSoundPermission: false, requestBadgePermission: false)`; Linux `LinuxInitializationSettings(defaultActionName: strings.notificationOpen)`; Windows `WindowsInitializationSettings(appName: 'SFM', appUserModelId: 'Syvoray.SFM', guid: '378F1DF2-FB40-4F27-8204-87D7EEA9245B')`. `requestPermission`: Android `requestNotificationsPermission()` da implementação Android; iOS e macOS `requestPermissions(alert: true, sound: true)` da implementação de cada um; Linux e Windows `true`. `show` usa `AndroidNotificationDetails('sfm_messages', strings.notificationChannelName, channelDescription: strings.notificationChannelDescription)`. O GUID é o mesmo do `toast_activator` do MSIX (Task 11).
- `LocalNotifier` guarda o `Future` da primeira `ensurePermission` e o devolve nas seguintes.
- `FileOpener` traduz `ResultType` para os códigos do teste.
- `LinuxRevealer`: confere `File(path).existsSync()` antes de tudo; `showItem` padrão abre `DBusClient.session()`, chama `callMethod(destination: 'org.freedesktop.FileManager1', path: DBusObjectPath('/org/freedesktop/FileManager1'), interface: 'org.freedesktop.FileManager1', name: 'ShowItems', values: [DBusArray.string([uri]), const DBusString('')])` e fecha o cliente; qualquer exceção leva ao `xdg-open` na pasta; `xdg-open` com código diferente de 0 vira `FileOpenException('reveal_failed')`. `ChannelRevealer` faz a mesma checagem de existência e transforma `false` do lado nativo em `reveal_failed`.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd apps/shared/sfm_platform && flutter test`
Expected: PASS em todos os testes do pacote (os das Tasks 1 a 4).

- [ ] **Step 6: Commit**

```bash
git add apps/shared/sfm_platform apps/pubspec.lock
git commit -s -m "feat(apps): add native channel, notifications, open and reveal with localized texts"
```

---

### Task 5: Caixas de entrada de compartilhamento e de arrastar e soltar

**Files:**
- Modify: `apps/shared/sfm_platform/lib/sfm_platform.dart`
- Create: `apps/shared/sfm_platform/lib/src/buffered_broadcast.dart`, `lib/src/share_inbox.dart`, `lib/src/drop_inbox.dart`
- Test: `apps/shared/sfm_platform/test/share_inbox_test.dart`, `apps/shared/sfm_platform/test/drop_inbox_test.dart`

**Interfaces:**
- Consumes: `ShareItem`, `ShareFile`, `ShareFolder`, `ShareText`, `LocalFile`, `FolderScan` (Task 1); `walkFolder`, `describeFile` (Task 2); `SfmNativeChannel` e o formato de lote (Task 4).
- Produces:
  ```dart
  /// A broadcast stream that keeps what is added while nobody listens and hands it, in order,
  /// to the first listener.
  class BufferedBroadcast<T> {
    void add(T value);
    Stream<T> get stream;
    Future<void> close();
  }

  /// Shared items from the share sheet (Android intent, iOS extension). Each native batch is
  /// delivered once, even if the native side reports it twice.
  class ShareInbox {
    ShareInbox(SfmNativeChannel channel);
    Stream<List<ShareItem>> get batches;
    /// Drains now and again whenever the native side says shares are available. Idempotent.
    Future<void> start();
  }
  /// Decodes one native batch; items that do not match the protocol are skipped.
  List<ShareItem> shareItemsFromBatch(Map<String, Object?> batch);

  /// Files and folders dropped on the window (desktop). Folders arrive walked.
  class DropInbox {
    DropInbox(SfmNativeChannel channel, {Future<FolderScan> Function(String path) walk = walkFolder, Future<LocalFile> Function(String path) describe = describeFile});
    Stream<List<ShareItem>> get batches;
    /// Starts listening to drops. Idempotent.
    void start();
  }
  ```

- [ ] **Step 1: Write the failing tests**

`apps/shared/sfm_platform/test/share_inbox_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  const channel = MethodChannel(nativeChannelName);
  late List<Object?> answers; // what each drainShares call returns, in order
  late int drains;

  Map<String, Object?> textBatch(String id, String text) => {
        'id': id,
        'items': [
          {'kind': 'text', 'text': text},
        ],
      };

  setUp(() {
    answers = [];
    drains = 0;
    messenger.setMockMethodCallHandler(channel, (call) async {
      if (call.method != 'drainShares') return null;
      drains++;
      return answers.isEmpty ? <Object?>[] : answers.removeAt(0);
    });
  });
  tearDown(() => messenger.setMockMethodCallHandler(channel, null));

  Future<void> nativeSaysAvailable() => messenger.handlePlatformMessage(
      nativeChannelName, const StandardMethodCodec().encodeMethodCall(const MethodCall('sharesAvailable')), (_) {});

  Future<void> settle() async {
    for (var i = 0; i < 20; i++) {
      await Future<void>.delayed(Duration.zero);
    }
  }

  test('shares that arrived before start() are delivered once', () async {
    // The app was opened by a share: the native side already holds batch b1.
    answers.add([textBatch('b1', 'hello')]);
    final inbox = ShareInbox(SfmNativeChannel());
    final received = <List<ShareItem>>[];
    inbox.batches.listen(received.add);

    await inbox.start();
    await settle();
    await nativeSaysAvailable(); // a late nudge for the same batch
    answers.add([textBatch('b1', 'hello')]); // and a native side that repeats it
    await nativeSaysAvailable();
    await settle();

    expect(received, [
      [const ShareText('hello')],
    ]);
    expect(drains, 3);
  });

  test('batches wait for the first listener', () async {
    answers.add([textBatch('b1', 'first'), textBatch('b2', 'second')]);
    final inbox = ShareInbox(SfmNativeChannel());
    await inbox.start();
    await settle();

    final received = <List<ShareItem>>[];
    inbox.batches.listen(received.add);
    await settle();

    expect(received, [
      [const ShareText('first')],
      [const ShareText('second')],
    ]);
  });

  test('file and text items are decoded and malformed ones skipped', () {
    final items = shareItemsFromBatch({
      'id': 'b1',
      'items': [
        {'kind': 'file', 'path': '/c/IMG_0001.JPG', 'name': 'IMG_0001.JPG', 'mime': 'image/jpeg', 'size': 7, 'modified_ms': 1700000000000},
        {'kind': 'file', 'name': 'no-path.txt'},
        {'kind': 'text', 'text': 'see page 3'},
        {'kind': 'video'},
      ],
    });
    expect(items, [
      ShareFile(LocalFile(
        path: '/c/IMG_0001.JPG',
        name: 'IMG_0001.JPG',
        size: 7,
        modified: DateTime.fromMillisecondsSinceEpoch(1700000000000, isUtc: true),
        mimeType: 'image/jpeg',
      )),
      const ShareText('see page 3'),
    ]);
  });

  test('an empty MIME type becomes null', () {
    final items = shareItemsFromBatch({
      'id': 'b1',
      'items': [
        {'kind': 'file', 'path': '/c/a', 'name': 'a', 'mime': '', 'size': 1, 'modified_ms': 0},
      ],
    });
    expect((items.single as ShareFile).file.mimeType, isNull);
  });
}
```

`apps/shared/sfm_platform/test/drop_inbox_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  late Directory dir;
  setUp(() => dir = Directory.systemTemp.createTempSync('sfm-drop-'));
  tearDown(() => dir.deleteSync(recursive: true));

  Future<void> drop(List<String> paths) => messenger.handlePlatformMessage(nativeChannelName,
      const StandardMethodCodec().encodeMethodCall(MethodCall('filesDropped', {'paths': paths})), (_) {});

  Future<List<List<ShareItem>>> collect(DropInbox inbox, Future<void> Function() action) async {
    final received = <List<ShareItem>>[];
    final subscription = inbox.batches.listen(received.add);
    await action();
    for (var i = 0; i < 20; i++) {
      await Future<void>.delayed(Duration.zero);
    }
    await subscription.cancel();
    return received;
  }

  test('a dropped folder arrives walked and a dropped file described', () async {
    final folder = Directory(p.join(dir.path, 'Docs'))..createSync();
    File(p.join(folder.path, 'inside.txt')).writeAsStringSync('x');
    final file = File(p.join(dir.path, 'a.pdf'))..writeAsStringSync('12345');
    final inbox = DropInbox(SfmNativeChannel())..start();

    final received = await collect(inbox, () => drop([folder.path, file.path]));

    expect(received, hasLength(1));
    final items = received.single;
    expect(items, hasLength(2));
    expect((items[0] as ShareFolder).folder.entries.map((e) => e.relativePath), ['inside.txt']);
    final described = (items[1] as ShareFile).file;
    expect((described.name, described.size), ('a.pdf', 5));
  });

  test('paths that no longer exist are ignored', () async {
    final file = File(p.join(dir.path, 'a.pdf'))..writeAsStringSync('1');
    final inbox = DropInbox(SfmNativeChannel())..start();
    final received = await collect(inbox, () => drop([p.join(dir.path, 'gone.pdf'), file.path]));
    expect(received.single.map((i) => (i as ShareFile).file.name), ['a.pdf']);
  });

  test('a drop of missing paths only emits nothing', () async {
    final inbox = DropInbox(SfmNativeChannel())..start();
    expect(await collect(inbox, () => drop([p.join(dir.path, 'gone.pdf')])), isEmpty);
  });
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd apps/shared/sfm_platform && flutter test test/share_inbox_test.dart test/drop_inbox_test.dart`
Expected: FAIL de compilação (`ShareInbox`, `DropInbox` e `shareItemsFromBatch` não existem).

- [ ] **Step 3: Implement `buffered_broadcast.dart`, `share_inbox.dart` and `drop_inbox.dart`**

Exporte os três em `lib/sfm_platform.dart`. O que as assinaturas não fixam:

- `BufferedBroadcast`: um `StreamController.broadcast` cujo `onListen` entrega a fila guardada enquanto `hasListener` era falso.
- `ShareInbox.start` guarda o `Future` da primeira chamada; escuta `channel.sharesAvailable` antes de drenar pela primeira vez, e cada aviso drena de novo. Um lote cujo `id` já foi entregue é descartado (conjunto de ids em memória; o lado nativo marca o lote como entregue ao drenar, então a repetição só acontece numa falha entre os dois lados). Lote sem nenhum item válido não é entregue.
- `shareItemsFromBatch`: `modified_ms` é UTC; `mime` vazio vira `null`; item sem `kind` conhecido, sem `path` ou sem `text` é pulado.
- `DropInbox`: para cada caminho do lote, `FileSystemEntity.typeSync(path, followLinks: false)`: pasta → `ShareFolder(await walk(path))`, arquivo → `ShareFile(await describe(path))`, o resto é ignorado; um lote sem itens não é emitido.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd apps/shared/sfm_platform && flutter test test/share_inbox_test.dart test/drop_inbox_test.dart`
Expected: PASS, 7 testes.

- [ ] **Step 5: Commit**

```bash
git add apps/shared/sfm_platform
git commit -s -m "feat(apps): deliver shared and dropped items once, buffered until the app listens"
```

---

### Task 6: `MobilePlatformServices`, `DesktopPlatformServices`, atalhos e biblioteca de testes

**Files:**
- Modify: `apps/shared/sfm_platform/pubspec.yaml` (dependência `xml: 7.1.0`), `lib/sfm_platform.dart`, `lib/testing.dart`, `lib/src/testing/fakes.dart`
- Create: `apps/shared/sfm_platform/lib/src/core_transfers.dart`, `lib/src/mobile_platform_services.dart`, `lib/src/desktop_platform_services.dart`, `lib/src/desktop_shortcuts.dart`, `lib/src/smoke.dart`, `lib/src/testing/native_config.dart`
- Test: `apps/shared/sfm_platform/test/mobile_platform_services_test.dart`, `desktop_platform_services_test.dart`, `live_construction_test.dart`, `native_config_test.dart`

**Interfaces:**
- Consumes: `PlatformServices`, `BackgroundTransfers`, `PlatformCapabilities`, `SfmPlatform` (contrato §6.2); tudo das Tasks 1 a 5.
- Produces:
  ```dart
  // core_transfers.dart
  /// The contract's BackgroundTransfers over ResumableTransfers. Starts the engine on first use and
  /// asks for notification permission before the first transfer (Android 13+ needs it to show the
  /// plugin's progress notification, without which long uploads are cut after 9 minutes).
  class CoreBackgroundTransfers implements BackgroundTransfers {
    CoreBackgroundTransfers(ResumableTransfers transfers, LocalNotifier notifier);
  }

  // mobile_platform_services.dart
  class MobileComponents {
    const MobileComponents({required this.channel, required this.pickers, required this.transfers, required this.notifier, required this.opener});
    /// The real implementations. Touches no platform channel. pickers defaults to FilePickers() (file_selector);
    /// Android passes its own, over file_picker (Task 7).
    factory MobileComponents.live({FilePickers? pickers});
    final SfmNativeChannel channel;
    final FilePickers pickers;
    final ResumableTransfers transfers;
    final LocalNotifier notifier;
    final FileOpener opener;
  }
  /// Android and iOS: share sheet in, background transfers, no folders, no "save as", no reveal.
  class MobilePlatformServices implements PlatformServices {
    MobilePlatformServices(SfmPlatform platform, MobileComponents components);
  }

  // desktop_shortcuts.dart
  /// Ctrl+O ('upload_files') and Ctrl+Shift+O ('upload_folder') for Windows and Linux: the same
  /// commands the File menu sends on macOS. Handles keys while someone listens.
  class DesktopShortcuts {
    DesktopShortcuts({HardwareKeyboard? keyboard});
    Stream<String> get commands;
  }

  // desktop_platform_services.dart
  class DesktopComponents {
    const DesktopComponents({required this.channel, required this.pickers, required this.transfers, required this.notifier, required this.opener, required this.revealer, required this.drops, this.shortcuts});
    /// macOS and Windows reveal through the native channel, Linux over D-Bus; Windows and Linux
    /// get DesktopShortcuts, macOS uses its native menu. Touches no platform channel.
    factory DesktopComponents.live(SfmPlatform platform);
    final SfmNativeChannel channel;
    final FilePickers pickers;
    final ResumableTransfers transfers;
    final LocalNotifier notifier;
    final FileOpener opener;
    final FileRevealer revealer;
    final DropInbox drops;
    final DesktopShortcuts? shortcuts;
  }
  /// macOS, Windows and Linux. Drops, menu commands and shortcuts arrive through incomingShares.
  class DesktopPlatformServices implements PlatformServices {
    DesktopPlatformServices(SfmPlatform platform, DesktopComponents components);
  }

  // smoke.dart
  /// Downloads [url] through services.backgroundTransfers into [destinationPath] and returns the
  /// final update (completed, failed or canceled). Used by the launch smoke test (Task 14).
  Future<TransferProgress> smokeDownload(PlatformServices services, {required Uri url, required String destinationPath, Duration timeout = const Duration(minutes: 2)});

  // testing/native_config.dart (exported by package:sfm_platform/testing.dart)
  /// XML property list → dict: Map<String, Object?>, array: List<Object?>, string/date/data: String,
  /// integer: int, real: double, true/false: bool.
  Map<String, Object?> readPlist(String path);
  /// A .strings file ("key" = "value"; with /* */ and // comments) → map.
  Map<String, String> readStrings(String path);
  XmlDocument readXml(String path);

  // testing/fakes.dart, in addition to Tasks 3 and 4
  class RecordingRevealer implements FileRevealer { final revealed = <String>[]; }
  MobileComponents fakeMobileComponents({FilePickers? pickers, FileOpener? opener});
  DesktopComponents fakeDesktopComponents(SfmPlatform platform, {FilePickers? pickers, FileOpener? opener, FileRevealer? revealer});
  ```
  Capacidades: Android e iOS `dragAndDrop: false, folderUpload: false, backgroundTransfers: true, shareIntake: true, revealInFileManager: false, saveAs: false`; macOS, Windows e Linux `dragAndDrop: true, folderUpload: true, backgroundTransfers: false, shareIntake: false, revealInFileManager: true, saveAs: true`. No desktop as transferências seguem enquanto o app está aberto (inclusive minimizado) e, se ele for fechado, as que não terminaram são retomadas do deslocamento do servidor na abertura seguinte; por isso `backgroundTransfers` é falso ali.

- [ ] **Step 1: Write the failing tests**

`apps/shared/sfm_platform/test/mobile_platform_services_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  const channel = MethodChannel(nativeChannelName);
  late List<MethodCall> calls;

  setUp(() {
    calls = [];
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call);
      return switch (call.method) {
        'requestMicrophone' => false,
        'drainShares' => [
            {'id': 'b1', 'items': [{'kind': 'text', 'text': 'hello'}]},
          ],
        _ => null,
      };
    });
  });
  tearDown(() => messenger.setMockMethodCallHandler(channel, null));

  test('mobile capabilities', () {
    for (final platform in [SfmPlatform.android, SfmPlatform.ios]) {
      final services = MobilePlatformServices(platform, fakeMobileComponents());
      final c = services.capabilities;
      expect(services.platform, platform);
      expect((c.dragAndDrop, c.folderUpload, c.backgroundTransfers, c.shareIntake, c.revealInFileManager, c.saveAs),
          (false, false, true, true, false, false));
    }
  });

  test('constructing the services sends nothing to the platform', () {
    MobilePlatformServices(SfmPlatform.android, fakeMobileComponents());
    expect(calls, isEmpty);
  });

  test('a share reaches incomingShares as an IncomingShare', () async {
    final services = MobilePlatformServices(SfmPlatform.ios, fakeMobileComponents());
    final batch = await services.incomingShares.first;
    expect(batch.map(shareItemOf).toList(), [const ShareText('hello')]);
  });

  test('folders, save as and reveal are not offered', () async {
    final services = MobilePlatformServices(SfmPlatform.android, fakeMobileComponents());
    expect(await services.pickFolder(), isNull);
    expect(await services.pickSaveLocation('a.pdf'), isNull);
    await expectLater(services.revealInFileManager('/data/a.pdf'), throwsUnsupportedError);
  });

  test('the microphone answer comes from the native side', () async {
    final services = MobilePlatformServices(SfmPlatform.android, fakeMobileComponents());
    expect(await services.ensureMicrophonePermission(), isFalse);
    expect(calls.single.method, 'requestMicrophone');
  });

  test('an upload goes to the engine with the upload URL as its only credential', () async {
    final components = fakeMobileComponents();
    final services = MobilePlatformServices(SfmPlatform.android, components);
    await services.backgroundTransfers.enqueueUpload(UploadTask(
        id: 'u1', localPath: '/data/a.bin', uploadUrl: Uri.parse('https://sfm.example/v1/uploads/abc'), size: 10, offset: 0, displayName: 'a.bin'));
    final engine = components.transfers.engine as FakeTransferEngine;
    expect(engine.uploads.single.url, Uri.parse('https://sfm.example/v1/uploads/abc'));
  });

  test('notify shows the notification with its stable id', () async {
    final components = fakeMobileComponents();
    final services = MobilePlatformServices(SfmPlatform.ios, components);
    await services.notify(SfmNotification(id: 'upload:abc', title: 'Upload finished', body: 'a.pdf'));
    final backend = components.notifier.backend as FakeNotificationBackend;
    expect(backend.shown, [(2018814934, 'Upload finished', 'a.pdf')]);
  });
}
```

`apps/shared/sfm_platform/test/desktop_platform_services_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  const channel = MethodChannel(nativeChannelName);
  late Directory dir;
  late List<MethodCall> calls;

  setUp(() {
    dir = Directory.systemTemp.createTempSync('sfm-desktop-');
    calls = [];
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call);
      return call.method == 'requestMicrophone' ? true : null;
    });
  });
  tearDown(() {
    messenger.setMockMethodCallHandler(channel, null);
    dir.deleteSync(recursive: true);
  });

  Future<void> fromNative(String method, Object? arguments) => messenger.handlePlatformMessage(
      nativeChannelName, const StandardMethodCodec().encodeMethodCall(MethodCall(method, arguments)), (_) {});

  test('desktop capabilities', () {
    for (final platform in [SfmPlatform.macos, SfmPlatform.windows, SfmPlatform.linux]) {
      final c = DesktopPlatformServices(platform, fakeDesktopComponents(platform)).capabilities;
      expect((c.dragAndDrop, c.folderUpload, c.backgroundTransfers, c.shareIntake, c.revealInFileManager, c.saveAs),
          (true, true, false, false, true, true), reason: '$platform');
    }
  });

  test('a dropped folder reaches incomingShares as a PickedFolder', () async {
    final folder = Directory(p.join(dir.path, 'Docs'))..createSync();
    File(p.join(folder.path, 'a.txt')).writeAsStringSync('x');
    final services = DesktopPlatformServices(SfmPlatform.linux, fakeDesktopComponents(SfmPlatform.linux));
    final next = services.incomingShares.first;
    await fromNative('filesDropped', {'paths': [folder.path]});
    final share = shareItemOf((await next).single) as ShareFolder;
    expect(share.folder.name, 'Docs');
    expect(share.folder.entries.map((e) => e.relativePath), ['a.txt']);
  });

  test('the File menu command opens the picker and sends the files', () async {
    final file = File(p.join(dir.path, 'a.pdf'))..writeAsStringSync('12345');
    final pickers = FilePickers(openFiles: () async => [file.path]);
    final services = DesktopPlatformServices(SfmPlatform.macos, fakeDesktopComponents(SfmPlatform.macos, pickers: pickers));
    final next = services.incomingShares.first;
    await fromNative('menuCommand', {'command': 'upload_files'});
    expect((shareItemOf((await next).single) as ShareFile).file.name, 'a.pdf');
  });

  testWidgets('Ctrl+O and Ctrl+Shift+O send the same commands on Windows and Linux', (tester) async {
    final commands = <String>[];
    final subscription = DesktopShortcuts().commands.listen(commands.add);
    await simulateKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await simulateKeyDownEvent(LogicalKeyboardKey.keyO);
    await simulateKeyUpEvent(LogicalKeyboardKey.keyO);
    await simulateKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await simulateKeyDownEvent(LogicalKeyboardKey.keyO);
    await simulateKeyUpEvent(LogicalKeyboardKey.keyO);
    await simulateKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await simulateKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await simulateKeyDownEvent(LogicalKeyboardKey.keyO); // plain O is typing, not a command
    await simulateKeyUpEvent(LogicalKeyboardKey.keyO);
    expect(commands, ['upload_files', 'upload_folder']);
    await subscription.cancel();
  });

  test('save as, reveal and open use their components', () async {
    final revealer = RecordingRevealer();
    final opened = <String>[];
    final services = DesktopPlatformServices(
      SfmPlatform.windows,
      fakeDesktopComponents(
        SfmPlatform.windows,
        pickers: FilePickers(saveLocation: (name) async => 'C:\\Users\\ana\\Downloads\\$name'),
        revealer: revealer,
        opener: FileOpener(open: (path) async {
          opened.add(path);
          return OpenResult();
        }),
      ),
    );
    expect(await services.pickSaveLocation('a.pdf'), 'C:\\Users\\ana\\Downloads\\a.pdf');
    await services.revealInFileManager('C:\\data\\a.pdf');
    await services.openWith('C:\\data\\a.pdf');
    expect(revealer.revealed, ['C:\\data\\a.pdf']);
    expect(opened, ['C:\\data\\a.pdf']);
  });

  test('the microphone is asked natively on macOS only', () async {
    expect(await DesktopPlatformServices(SfmPlatform.windows, fakeDesktopComponents(SfmPlatform.windows)).ensureMicrophonePermission(), isTrue);
    expect(calls, isEmpty);
    expect(await DesktopPlatformServices(SfmPlatform.macos, fakeDesktopComponents(SfmPlatform.macos)).ensureMicrophonePermission(), isTrue);
    expect(calls.single.method, 'requestMicrophone');
  });

  test('notify shows the notification on the desktop too', () async {
    final components = fakeDesktopComponents(SfmPlatform.linux);
    await DesktopPlatformServices(SfmPlatform.linux, components)
        .notify(SfmNotification(id: 'upload:abd', title: 'Upload failed', body: 'b.pdf'));
    final backend = components.notifier.backend as FakeNotificationBackend;
    expect(backend.shown, [(2069147791, 'Upload failed', 'b.pdf')]);
  });
}
```

`apps/shared/sfm_platform/test/live_construction_test.dart` (este arquivo não inicializa o binding de propósito: é assim que `main.dart` constrói os serviços, antes de `runSfm`):

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  test('the live mobile services can be built before the binding exists', () {
    expect(() => MobilePlatformServices(SfmPlatform.android, MobileComponents.live()), returnsNormally);
    expect(() => MobilePlatformServices(SfmPlatform.android, MobileComponents.live(pickers: FilePickers())), returnsNormally);
  });

  test('the live desktop services can be built before the binding exists', () {
    for (final platform in [SfmPlatform.macos, SfmPlatform.windows, SfmPlatform.linux]) {
      expect(() => DesktopPlatformServices(platform, DesktopComponents.live(platform)), returnsNormally, reason: '$platform');
    }
  });
}
```

`apps/shared/sfm_platform/test/native_config_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  late Directory dir;
  setUp(() => dir = Directory.systemTemp.createTempSync('sfm-config-'));
  tearDown(() => dir.deleteSync(recursive: true));

  String write(String name, String content) => (File(p.join(dir.path, name))..writeAsStringSync(content)).path;

  test('readPlist reads nested dictionaries, arrays and scalars', () {
    final path = write('Info.plist', '''
<?xml version="1.0" encoding="UTF-8"?>
<!-- SPDX-License-Identifier: Apache-2.0 -->
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>NSAppTransportSecurity</key>
  <dict>
    <key>NSAllowsLocalNetworking</key>
    <true/>
  </dict>
  <key>Groups</key>
  <array><string>group.com.syvoray.sfm</string></array>
  <key>Count</key>
  <integer>50</integer>
  <key>Off</key>
  <false/>
</dict>
</plist>
''');
    expect(readPlist(path), {
      'NSAppTransportSecurity': {'NSAllowsLocalNetworking': true},
      'Groups': ['group.com.syvoray.sfm'],
      'Count': 50,
      'Off': false,
    });
  });

  test('readStrings reads keys and escaped values and skips comments', () {
    final path = write('InfoPlist.strings', '''
/* SPDX-License-Identifier: Apache-2.0 */
// a line comment
"NSMicrophoneUsageDescription" = "SFM records \\"voice notes\\".";
"menu.file" = "Arquivo";
''');
    expect(readStrings(path), {'NSMicrophoneUsageDescription': 'SFM records "voice notes".', 'menu.file': 'Arquivo'});
  });
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd apps/shared/sfm_platform && flutter test test/mobile_platform_services_test.dart test/desktop_platform_services_test.dart test/live_construction_test.dart test/native_config_test.dart`
Expected: FAIL de compilação (os serviços, os componentes, `DesktopShortcuts`, os leitores e os dublês novos não existem).

- [ ] **Step 3: Implement**

Acrescente `xml: 7.1.0` às dependências; exporte os serviços, os componentes, `CoreBackgroundTransfers`, `DesktopShortcuts` e `smokeDownload` em `lib/sfm_platform.dart`, e `native_config.dart` em `lib/testing.dart`, que também reexporta `XmlDocument` e `XmlElement` (`export 'package:xml/xml.dart' show XmlDocument, XmlElement;`), para os testes dos projetos de plataforma não dependerem de `xml`. Pontos que as assinaturas não fixam:

- Nenhum construtor (`*.live()`, serviços, `PluginTransferEngine`, `PluginNotificationBackend`) chama `FileDownloader()`, `FlutterLocalNotificationsPlugin()`, `setMethodCallHandler` ou `HardwareKeyboard.instance.addHandler`. É o que `live_construction_test.dart` prende.
- `incomingShares`: no celular, o primeiro acesso chama `ShareInbox.start()` e devolve `batches` convertidos com `toIncomingShare`; no desktop, o primeiro acesso chama `drops.start()`, assina `channel.menuCommands` (macOS) ou `shortcuts.commands` (Windows e Linux) e devolve um `BufferedBroadcast` alimentado pelos lotes de `drops` e pelos comandos: `upload_files` chama `pickers.pickFiles(allowMultiple: true)` e emite um `ShareFile` por arquivo (nada se a lista vier vazia); `upload_folder` chama `pickers.pickFolder()` e emite um `ShareFolder` (nada se vier `null`); outro comando é ignorado.
- `backgroundTransfers` devolve sempre a mesma `CoreBackgroundTransfers`; o primeiro acesso a `updates` chama `transfers.start()`.
- `DesktopShortcuts`: o `onListen` do fluxo registra o handler em `HardwareKeyboard`, o `onCancel` o remove. Um `KeyDownEvent` de `LogicalKeyboardKey.keyO` com Control apertado e sem Alt nem Meta emite `upload_folder` se Shift estiver apertado e `upload_files` se não, e devolve `true` (o evento não segue para o app); qualquer outro devolve `false`.
- `ensureMicrophonePermission`: celular e macOS perguntam ao lado nativo; Windows e Linux devolvem `true` (não há pergunta do sistema para apps de desktop fora de sandbox; se a privacidade do Windows bloquear o microfone, o gravador do P09 recebe o erro).
- `notify(notification)` chama `notifier.show(notificationFrom(notification))`; com a permissão negada, nada aparece (Task 4). `LocalNotifier` ganha o getter `backend` (Task 4) para os testes chegarem ao dublê.
- `revealInFileManager` no celular lança `UnsupportedError`; `pickFolder` e `pickSaveLocation` devolvem `null`.
- `smokeDownload` cria um id `smoke-<microssegundos>`, começa a ouvir `updates` (convertidos com `transferProgressOf`) antes de chamar `enqueueDownload(toDownloadTask(...))` e devolve o primeiro update daquele id em fase final, com `timeout`.
- `readPlist` usa `package:xml` e ignora comentários e a declaração `DOCTYPE`; `readStrings` remove comentários `/* */` e `//` fora de aspas e lê pares com `RegExp(r'"((?:[^"\\]|\\.)*)"\s*=\s*"((?:[^"\\]|\\.)*)"\s*;')`, desfazendo `\"`, `\\` e `\n`.
- `fakeMobileComponents` e `fakeDesktopComponents` montam `SfmNativeChannel()`, `ResumableTransfers(engine: FakeTransferEngine(), probe: FakeOffsetProbe(), backoff: (_) => Duration.zero)`, `LocalNotifier(backend: FakeNotificationBackend())`, `FilePickers` sem escolha (listas vazias e `null`) quando nenhum é dado, `FileOpener(open: (_) async => OpenResult())`, `RecordingRevealer()` e `DropInbox(channel)`; o de desktop dá `DesktopShortcuts()` para Windows e Linux.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd apps/shared/sfm_platform && flutter test && flutter analyze`
Expected: PASS em todos os testes do pacote; `flutter analyze` sem achados.

- [ ] **Step 5: Commit**

```bash
git add apps/shared/sfm_platform apps/pubspec.lock
git commit -s -m "feat(apps): implement mobile and desktop platform services in sfm_platform"
```

---

### Task 7: Android completo

**Files:**
- Modify: `apps/android/pubspec.yaml` (dependência `sfm_platform`), `apps/android/lib/main.dart`, `apps/android/lib/android_platform_services.dart`
- Modify: `apps/android/android/app/src/main/AndroidManifest.xml`, `apps/android/android/app/build.gradle.kts`, `apps/android/android/app/src/main/kotlin/com/syvoray/sfm/MainActivity.kt`
- Create: `apps/android/android/app/src/main/kotlin/com/syvoray/sfm/ShareIntake.kt`, `apps/android/android/app/src/main/res/xml/network_security_config.xml`
- Modify: `Makefile` (`APPS_P10 += android`)
- Test: `apps/android/test/android_platform_services_test.dart`, `apps/android/test/native_config_test.dart`

**Interfaces:**
- Consumes: `FilePickers` (Task 2); `MobilePlatformServices`, `MobileComponents`, `fakeMobileComponents`, `readXml` (Task 6); o protocolo do canal (Task 4); `runSfm` e o `file_picker` 13.4.1 do `apps/android/pubspec.yaml` (P08, Task 21).
- Produces:
  ```dart
  class AndroidPlatformServices extends MobilePlatformServices {
    // SfmPlatform.android, components ?? MobileComponents.live(pickers: androidFilePickers())
    AndroidPlatformServices({MobileComponents? components});
  }

  /// The Android picker over file_picker 13.4.1 (the one P08 chose): it copies the chosen document into the app's cache
  /// with a 64 KiB stream and returns a real path, while file_selector_android reads the whole file into memory first.
  /// Picks it could not copy (no path) are dropped. pickMany and pickOne stand in for FilePicker.pickFiles() and
  /// FilePicker.pickFile(), reduced to their paths, in tests.
  FilePickers androidFilePickers({Future<List<String?>> Function()? pickMany, Future<String?> Function()? pickOne});
  ```
  - Lado nativo do canal `com.syvoray.sfm/native` no Android: `requestMicrophone` e `drainShares`; chama `sharesAvailable` quando um compartilhamento chega com o app aberto.
  - Release assinado só quando `SFM_ANDROID_KEYSTORE_PATH`, `SFM_ANDROID_KEYSTORE_PASSWORD`, `SFM_ANDROID_KEY_ALIAS` e `SFM_ANDROID_KEY_PASSWORD` estão no ambiente do Gradle (Task 13 os preenche); sem eles, a chave de debug, como no template.

- [ ] **Step 1: Write the failing tests**

`apps/android/test/android_platform_services_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  test('constructing the live services needs no binding', () {
    expect(AndroidPlatformServices.new, returnsNormally);
  });

  test('Android shares in, transfers in the background and offers no folders', () {
    final services = AndroidPlatformServices(components: fakeMobileComponents());
    final c = services.capabilities;
    expect(services.platform, SfmPlatform.android);
    expect((c.dragAndDrop, c.folderUpload, c.backgroundTransfers, c.shareIntake, c.revealInFileManager, c.saveAs),
        (false, false, true, true, false, false));
  });

  test('Android picks through file_picker and drops what it could not copy', () async {
    final dir = Directory.systemTemp.createTempSync('sfm-android-pick-');
    addTearDown(() => dir.deleteSync(recursive: true));
    final video = File('${dir.path}/video.mp4')..writeAsStringSync('12345');
    final pickers = androidFilePickers(pickMany: () async => [video.path, null], pickOne: () async => video.path);
    expect((await pickers.pickFiles(allowMultiple: true)).map((f) => (f.path, f.name, f.size)).toList(), [(video.path, 'video.mp4', 5)]);
    expect((await pickers.pickFiles(allowMultiple: false)).single.name, 'video.mp4');
  });
}
```

`apps/android/test/native_config_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

const _android = 'http://schemas.android.com/apk/res/android';

void main() {
  final manifest = readXml('android/app/src/main/AndroidManifest.xml').rootElement;
  final application = manifest.getElement('application')!;
  String? attr(XmlElement e, String name) => e.getAttribute(name, namespace: _android);

  test('android manifest permits cleartext traffic', () {
    expect(attr(application, 'networkSecurityConfig'), '@xml/network_security_config');
    final base = readXml('android/app/src/main/res/xml/network_security_config.xml').rootElement.getElement('base-config')!;
    expect(base.getAttribute('cleartextTrafficPermitted'), 'true');
    expect(base.findAllElements('certificates').map((c) => c.getAttribute('src')), ['system']);
  });

  test('android manifest declares the permissions the app uses', () {
    final permissions = manifest.findElements('uses-permission').map((e) => attr(e, 'name')).toSet();
    expect(permissions, containsAll(<String>[
      'android.permission.INTERNET',
      'android.permission.RECORD_AUDIO',
      'android.permission.POST_NOTIFICATIONS',
      'android.permission.RUN_USER_INITIATED_JOBS',
      'android.permission.FOREGROUND_SERVICE',
      'android.permission.FOREGROUND_SERVICE_DATA_SYNC',
    ]));
  });

  test('MainActivity receives files and text shared from other apps', () {
    final activity = application.findElements('activity').singleWhere((a) => attr(a, 'name') == '.MainActivity');
    expect(attr(activity, 'launchMode'), 'singleTop');
    final filters = activity.findElements('intent-filter').map((f) => [
          ...f.findElements('action').map((a) => attr(a, 'name')),
          ...f.findElements('category').map((c) => attr(c, 'name')),
          ...f.findElements('data').map((d) => attr(d, 'mimeType')),
        ].join(' '));
    expect(filters, containsAll([
      'android.intent.action.SEND android.intent.category.DEFAULT */*',
      'android.intent.action.SEND_MULTIPLE android.intent.category.DEFAULT */*',
    ]));
  });

  test('backups are off so tokens never leave the device', () {
    expect(attr(application, 'allowBackup'), 'false');
  });

  test('WorkManager may run long transfers as a data sync foreground service', () {
    final service = application
        .findElements('service')
        .singleWhere((s) => attr(s, 'name') == 'androidx.work.impl.foreground.SystemForegroundService');
    expect(attr(service, 'foregroundServiceType'), 'dataSync');
  });

  test('the app is SFM, with id com.syvoray.sfm, signed for release only from SFM_ANDROID_* variables', () {
    expect(attr(application, 'label'), 'SFM');
    final gradle = File('android/app/build.gradle.kts').readAsStringSync();
    expect(gradle, contains('applicationId = "com.syvoray.sfm"'));
    expect(gradle, contains('System.getenv("SFM_ANDROID_KEYSTORE_PATH")'));
    expect(gradle, isNot(contains(RegExp(r'(store|key)Password\s*=\s*"'))));
  });
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd apps/android && flutter test`
Expected: FAIL de compilação (`AndroidPlatformServices` não aceita `components`; `package:sfm_platform` não é dependência).

- [ ] **Step 3: Serviços e `main.dart`**

Em `apps/android/pubspec.yaml`, acrescente `sfm_platform: {path: ../shared/sfm_platform}` às dependências (na forma da linha 4 de "A verificar no início"), mantenha `file_picker: 13.4.1`, que o P08 pôs ali e que continua sendo o seletor do Android, e retire `open_file: 4.0.0`, que agora só o `FileOpener` do `sfm_platform` usa. `lib/android_platform_services.dart` passa a ter só a classe e `androidFilePickers` da interface: `androidFilePickers` monta `FilePickers(openFiles: ..., openFile: ...)` com `pickMany` (padrão: os `path` de `FilePicker.pickFiles()`) sem os nulos e `pickOne` (padrão: o `path` de `FilePicker.pickFile()`); tamanho e data saem da cópia, pelo `describeFile` do `FilePickers`. `lib/main.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
import 'package:sfm_app/sfm_app.dart';

import 'android_platform_services.dart';

void main() => runSfm(AndroidPlatformServices());
```

- [ ] **Step 4: Manifesto e configuração de rede**

`apps/android/android/app/src/main/AndroidManifest.xml`, conteúdo exato (o `aapt2` 37.0.0 o liga contra o `android.jar` 36.1, ver "Fatos verificados"):

```xml
<?xml version="1.0" encoding="utf-8"?>
<!-- SPDX-License-Identifier: Apache-2.0 -->
<!-- Copyright 2026 The Syvoray File Master Authors -->
<manifest xmlns:android="http://schemas.android.com/apk/res/android"
    xmlns:tools="http://schemas.android.com/tools">

    <uses-permission android:name="android.permission.INTERNET" />
    <uses-permission android:name="android.permission.RECORD_AUDIO" />
    <uses-permission android:name="android.permission.POST_NOTIFICATIONS" />
    <uses-permission android:name="android.permission.RUN_USER_INITIATED_JOBS" />
    <uses-permission android:name="android.permission.FOREGROUND_SERVICE" />
    <uses-permission android:name="android.permission.FOREGROUND_SERVICE_DATA_SYNC" />

    <application
        android:name="${applicationName}"
        android:label="SFM"
        android:icon="@mipmap/ic_launcher"
        android:allowBackup="false"
        android:networkSecurityConfig="@xml/network_security_config">
        <activity
            android:name=".MainActivity"
            android:exported="true"
            android:launchMode="singleTop"
            android:taskAffinity=""
            android:theme="@style/LaunchTheme"
            android:configChanges="orientation|keyboardHidden|keyboard|screenSize|smallestScreenSize|locale|layoutDirection|fontScale|screenLayout|density|uiMode"
            android:hardwareAccelerated="true"
            android:windowSoftInputMode="adjustResize">
            <meta-data
                android:name="io.flutter.embedding.android.NormalTheme"
                android:resource="@style/NormalTheme" />
            <intent-filter>
                <action android:name="android.intent.action.MAIN" />
                <category android:name="android.intent.category.LAUNCHER" />
            </intent-filter>
            <intent-filter>
                <action android:name="android.intent.action.SEND" />
                <category android:name="android.intent.category.DEFAULT" />
                <data android:mimeType="*/*" />
            </intent-filter>
            <intent-filter>
                <action android:name="android.intent.action.SEND_MULTIPLE" />
                <category android:name="android.intent.category.DEFAULT" />
                <data android:mimeType="*/*" />
            </intent-filter>
        </activity>
        <!-- Long uploads run as a WorkManager foreground service before Android 14. -->
        <service
            android:name="androidx.work.impl.foreground.SystemForegroundService"
            android:foregroundServiceType="dataSync"
            tools:node="merge" />
        <meta-data
            android:name="flutterEmbedding"
            android:value="2" />
    </application>
    <queries>
        <intent>
            <action android:name="android.intent.action.PROCESS_TEXT" />
            <data android:mimeType="text/plain" />
        </intent>
        <!-- "Open with" looks for apps that view a file. -->
        <intent>
            <action android:name="android.intent.action.VIEW" />
            <data android:mimeType="*/*" />
        </intent>
    </queries>
</manifest>
```

`apps/android/android/app/src/main/res/xml/network_security_config.xml`:

```xml
<?xml version="1.0" encoding="utf-8"?>
<!-- SPDX-License-Identifier: Apache-2.0 -->
<!-- Copyright 2026 The Syvoray File Master Authors -->
<!-- SFM servers often run on a home network over plain HTTP. The app decides which addresses are
     local and warns before using HTTP; the platform must not block those connections. HTTPS trusts
     only the system's certificate authorities. -->
<network-security-config>
    <base-config cleartextTrafficPermitted="true">
        <trust-anchors>
            <certificates src="system" />
        </trust-anchors>
    </base-config>
</network-security-config>
```

O `UIDTJobService` do plugin de transferência já vem do manifesto dele, mesclado pelo Gradle; a permissão `RUN_USER_INITIATED_JOBS` é o que falta ao app.

- [ ] **Step 5: Lado nativo do canal e entrada de compartilhamentos**

`MainActivity.kt` (substitui o do P08, no mesmo pacote `com.syvoray.sfm`):

```kotlin
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
package com.syvoray.sfm

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Bundle
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

class MainActivity : FlutterActivity() {
    // configureFlutterEngine runs inside super.onCreate, so this cannot be a plain property.
    private val shares by lazy { ShareIntake(applicationContext) }
    private var channel: MethodChannel? = null
    private var pendingMicrophone: MethodChannel.Result? = null

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        channel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, CHANNEL).apply {
            setMethodCallHandler { call, result ->
                when (call.method) {
                    "requestMicrophone" -> requestMicrophone(result)
                    "drainShares" -> result.success(shares.drain())
                    else -> result.notImplemented()
                }
            }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // A recreated activity receives its original intent again; accept it only the first time.
        if (savedInstanceState == null) accept(intent)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        accept(intent)
    }

    private fun accept(intent: Intent?) {
        if (intent == null) return
        shares.accept(intent) { runOnUiThread { channel?.invokeMethod("sharesAvailable", null) } }
    }

    private fun requestMicrophone(result: MethodChannel.Result) {
        if (checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) {
            result.success(true)
            return
        }
        if (pendingMicrophone != null) {
            result.error("busy", "a microphone request is already open", null)
            return
        }
        pendingMicrophone = result
        requestPermissions(arrayOf(Manifest.permission.RECORD_AUDIO), MICROPHONE_REQUEST)
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode != MICROPHONE_REQUEST) return
        pendingMicrophone?.success(grantResults.firstOrNull() == PackageManager.PERMISSION_GRANTED)
        pendingMicrophone = null
    }

    private companion object {
        const val CHANNEL = "com.syvoray.sfm/native"
        const val MICROPHONE_REQUEST = 4711
    }
}
```

`ShareIntake.kt`, no mesmo pacote:

```kotlin
class ShareIntake(private val context: Context) {
    /** Copies the items of an ACTION_SEND or ACTION_SEND_MULTIPLE intent on a background thread,
     *  queues them as one batch and calls [onQueued]. Returns false for any other intent. */
    fun accept(intent: Intent, onQueued: () -> Unit): Boolean
    /** Every queued batch, oldest first, in the channel format; the queue is emptied. */
    @Synchronized fun drain(): List<Map<String, Any>>
}
```

Regras: os URIs vêm de `intent.clipData` e de `EXTRA_STREAM` (`getParcelableExtra(EXTRA_STREAM, Uri::class.java)` e `getParcelableArrayListExtra(EXTRA_STREAM, Uri::class.java)` a partir da API 33; as formas antigas, com `@Suppress("DEPRECATION")`, antes), sem repetir; o texto vem de `EXTRA_TEXT`. Cada lote é um diretório `cacheDir/share-inbox/<UUID>/`, e cada arquivo é copiado com `contentResolver.openInputStream` para `<índice>-<nome>`, onde o nome vem de `OpenableColumns.DISPLAY_NAME` (sem ele, o último segmento do URI; `/` vira `_`; vazio vira `file`). Item: `kind` `file`, `path` do arquivo copiado, `name`, `mime` de `contentResolver.getType(uri)` ou `intent.type` ou `""`, `size` do arquivo copiado, `modified_ms` do momento da cópia (provedores de conteúdo não dão a data original de forma confiável); texto: `kind` `text`. Uma cópia que falha é pulada; lote sem itens não entra na fila. Cada `accept` apaga diretórios de lote com mais de 7 dias. As cópias rodam num `Executors.newSingleThreadExecutor()` (um arquivo grande não trava a interface), e `onQueued` é chamado depois de o lote entrar na fila. Ao enfileirar, `ShareIntake` registra `Log.i("SfmShare", "queued ${items.size} item(s)")`: só a contagem, nada do conteúdo; o teste de fumaça da Task 14 procura essa linha no logcat.

- [ ] **Step 6: Assinatura do release**

Em `apps/android/android/app/build.gradle.kts`, confirme `applicationId = "com.syvoray.sfm"` (linha 7 de "A verificar no início") e troque o bloco `buildTypes` do template por:

```kotlin
    // Release signing comes only from the environment (CI secrets, see apps/tool/signing-env.sh).
    // Without it the release build is signed with the debug key, as in the Flutter template.
    val releaseKeystore = System.getenv("SFM_ANDROID_KEYSTORE_PATH")
    signingConfigs {
        if (releaseKeystore != null) {
            create("release") {
                storeFile = file(releaseKeystore)
                storePassword = System.getenv("SFM_ANDROID_KEYSTORE_PASSWORD")
                keyAlias = System.getenv("SFM_ANDROID_KEY_ALIAS")
                keyPassword = System.getenv("SFM_ANDROID_KEY_PASSWORD")
            }
        }
    }

    buildTypes {
        release {
            signingConfig = signingConfigs.getByName(if (releaseKeystore != null) "release" else "debug")
        }
    }
```

Acrescente `android` a `APPS_P10` no `Makefile` (`APPS_P10 := shared/sfm_platform android`).

- [ ] **Step 7: Run tests to verify they pass, and build**

Run: `cd apps/android && flutter test`
Expected: PASS, 9 testes.

Run: `make apps-build-android`
Expected: o alvo do P08 termina com o APK em `apps/android/build/app/outputs/flutter-apk/` (o Kotlin compila).

- [ ] **Step 8: Commit**

```bash
git add apps/android Makefile apps/pubspec.lock
git commit -s -m "feat(android): share intake, microphone, cleartext on the LAN, background uploads and env-driven signing"
```

---

### Task 8: iOS — projeto, serviços e configuração nativa

**Files:**
- Create (por `flutter create`, depois editados): `apps/ios/pubspec.yaml`, `apps/ios/analysis_options.yaml`, `apps/ios/README.md`, `apps/ios/lib/main.dart`, `apps/ios/ios/` inteiro
- Create: `apps/ios/lib/ios_platform_services.dart`, `apps/ios/ios/Runner/SfmNativePlugin.swift`, `apps/ios/ios/Runner/Runner.entitlements`, `apps/ios/ios/Runner/en.lproj/InfoPlist.strings`, `apps/ios/ios/Runner/pt-BR.lproj/InfoPlist.strings`, `apps/ios/ios/tool/configure_project.rb`, `apps/tool/native-tests.sh`
- Modify: `apps/ios/ios/Runner/Info.plist`, `apps/ios/ios/Runner/AppDelegate.swift`, `apps/ios/ios/Runner.xcodeproj/project.pbxproj` (pelo script), `apps/pubspec.yaml`, `Makefile`
- Test: `apps/ios/test/ios_platform_services_test.dart`, `apps/ios/test/native_config_test.dart`, `apps/ios/ios/tool/configure_project_test.rb`

**Interfaces:**
- Consumes: `MobilePlatformServices`, `MobileComponents`, `fakeMobileComponents`, `readPlist`, `readStrings` (Task 6); o protocolo do canal (Task 4); `runSfm` (P08).
- Produces:
  ```dart
  class IosPlatformServices extends MobilePlatformServices {
    IosPlatformServices({MobileComponents? components}); // SfmPlatform.ios, components ?? MobileComponents.live()
  }
  ```
  ```swift
  /// The iOS side of com.syvoray.sfm/native: requestMicrophone here, drainShares in Task 9.
  final class SfmNativePlugin: NSObject, FlutterPlugin {
    static func register(with registrar: FlutterPluginRegistrar)
    /// Tells Dart that the share extension may have left items (called by SceneDelegate, Task 9).
    static func notifySharesAvailable()
  }
  ```
  - `apps/ios/ios/tool/configure_project.rb [Runner.xcodeproj]`: idempotente; id `com.syvoray.sfm` e `Runner/Runner.entitlements` em todas as configurações do `Runner`, `com.syvoray.sfm.RunnerTests` no alvo de testes, `pt-BR` nas regiões, `SfmNativePlugin.swift` nos fontes e `InfoPlist.strings` (en, pt-BR) nos recursos. A Task 9 o estende.
  - `apps/tool/native-tests.sh`: roda os testes nativos que esta máquina consegue rodar e escreve `SKIP: <suíte> (<o que falta>)` para os outros; última linha `native tests: <n> suite(s) ran`. As Tasks 9 a 12 acrescentam suítes.
  - Alvos `make apps-build-ios` e `make apps-native-test`.

- [ ] **Step 1: Criar o projeto**

```bash
cd apps
flutter create --platforms=ios --org com.syvoray --project-name sfm_ios --empty --no-pub ios
```

Expected: existe `apps/ios/ios/Runner/AppDelegate.swift` com `FlutterImplicitEngineDelegate` (se não, volte à linha 2 de "A verificar no início"). Substitua `apps/ios/pubspec.yaml` por (o `environment` e o `flutter_lints` seguem o `sfm_core`, linha 3):

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: sfm_ios
description: SFM for iPhone and iPad.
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
  sfm_platform:
    path: ../shared/sfm_platform

dev_dependencies:
  flutter_test:
    sdk: flutter
  flutter_lints: 6.0.0

flutter:
  uses-material-design: true
```

`apps/ios/analysis_options.yaml`: cabeçalho SPDX, `include: ../analysis_options.yaml` e `analyzer: exclude: [build/**, ios/**]`. `apps/ios/README.md`: três linhas em inglês dizendo que este é o app de iOS, que todo código de tela está em `apps/shared` e que a distribuição está em `docs/apps/distribution.md`. Acrescente `- ios` à lista `workspace:` de `apps/pubspec.yaml`.

Run: `cd apps && flutter pub get`
Expected: `Got dependencies!`.

- [ ] **Step 2: Write the failing tests**

`apps/ios/test/ios_platform_services_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  test('constructing the live services needs no binding', () {
    expect(IosPlatformServices.new, returnsNormally);
  });

  test('iOS shares in, transfers in the background and offers no folders', () {
    final services = IosPlatformServices(components: fakeMobileComponents());
    final c = services.capabilities;
    expect(services.platform, SfmPlatform.ios);
    expect((c.dragAndDrop, c.folderUpload, c.backgroundTransfers, c.shareIntake, c.revealInFileManager, c.saveAs),
        (false, false, true, true, false, false));
  });
}
```

`apps/ios/test/native_config_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  final info = readPlist('ios/Runner/Info.plist');

  test('ios Info.plist allows local networking and explains the prompt', () {
    final ats = info['NSAppTransportSecurity']! as Map<String, Object?>;
    expect(ats['NSAllowsLocalNetworking'], isTrue);
    expect(ats.containsKey('NSAllowsArbitraryLoads'), isFalse);
    final domains = ats['NSExceptionDomains']! as Map<String, Object?>;
    for (final domain in ['lan', 'home.arpa', 'internal']) {
      expect(domains[domain], {'NSExceptionAllowsInsecureHTTPLoads': true, 'NSIncludesSubdomains': true}, reason: domain);
    }
    expect(info['NSLocalNetworkUsageDescription'], isNotEmpty);
  });

  test('the microphone prompt and the sfm URL scheme are declared', () {
    expect(info['NSMicrophoneUsageDescription'], isNotEmpty);
    final types = info['CFBundleURLTypes']! as List<Object?>;
    expect(types, [
      {'CFBundleURLName': 'com.syvoray.sfm', 'CFBundleURLSchemes': ['sfm']},
    ]);
    // sfm://share only wakes the app; Flutter must not turn it into a route.
    expect(info['FlutterDeepLinkingEnabled'], isFalse);
  });

  test('the app is called SFM and is localized in English and Portuguese', () {
    expect(info['CFBundleDisplayName'], 'SFM');
    expect(info['CFBundleLocalizations'], ['en', 'pt-BR']);
    final en = readStrings('ios/Runner/en.lproj/InfoPlist.strings');
    final pt = readStrings('ios/Runner/pt-BR.lproj/InfoPlist.strings');
    const keys = {'NSMicrophoneUsageDescription', 'NSLocalNetworkUsageDescription'};
    expect(en.keys.toSet(), keys);
    expect(pt.keys.toSet(), keys);
    for (final key in keys) {
      expect(pt[key], isNot(en[key]), reason: '$key must be translated');
    }
  });

  test('the app and its share extension share an app group', () {
    expect(readPlist('ios/Runner/Runner.entitlements'), {
      'com.apple.security.application-groups': ['group.com.syvoray.sfm'],
    });
  });
}
```

`apps/ios/ios/tool/configure_project_test.rb`:

```ruby
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Runs configure_project.rb twice on a copy of Runner.xcodeproj and checks the result.
# Usage: ruby ios/tool/configure_project_test.rb
require 'fileutils'
require 'minitest/autorun'
require 'tmpdir'
require 'xcodeproj'

class ConfigureProjectTest < Minitest::Test
  SCRIPT = File.expand_path('configure_project.rb', __dir__)
  SOURCE = File.expand_path('../Runner.xcodeproj', __dir__)

  def setup
    @dir = Dir.mktmpdir
    @copy = File.join(@dir, 'Runner.xcodeproj')
    FileUtils.cp_r(SOURCE, @copy)
    2.times { assert system('ruby', SCRIPT, @copy, out: File::NULL), 'configure_project.rb failed' }
    @project = Xcodeproj::Project.open(@copy)
  end

  def teardown
    FileUtils.rm_rf(@dir)
  end

  def target(name)
    @project.targets.find { |t| t.name == name } || flunk("no #{name} target")
  end

  def test_runner_uses_the_app_id_and_its_entitlements
    target('Runner').build_configurations.each do |c|
      assert_equal 'com.syvoray.sfm', c.build_settings['PRODUCT_BUNDLE_IDENTIFIER'], c.name
      assert_equal 'Runner/Runner.entitlements', c.build_settings['CODE_SIGN_ENTITLEMENTS'], c.name
    end
  end

  def test_native_plugin_compiles_into_runner_once
    files = target('Runner').source_build_phase.files_references.map(&:path)
    assert_equal 1, files.count('SfmNativePlugin.swift')
  end

  def test_portuguese_is_a_known_region_and_strings_are_localized
    assert_includes @project.root_object.known_regions, 'pt-BR'
    strings = target('Runner').resources_build_phase.files_references.find { |r| r.display_name == 'InfoPlist.strings' }
    refute_nil strings
    assert_equal %w[en pt-BR], strings.files.map(&:name).sort
  end
end
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `cd apps/ios && flutter test`
Expected: FAIL de compilação (`IosPlatformServices` não existe).

Run: `ruby apps/ios/ios/tool/configure_project_test.rb`
Expected: FAIL com `configure_project.rb failed` (o script não existe).

- [ ] **Step 4: Serviços Dart e `main.dart`**

`lib/ios_platform_services.dart` com a classe da interface; `lib/main.dart` é o do Android com `IosPlatformServices` (o arquivo de `flutter create --empty` é substituído inteiro).

- [ ] **Step 5: `Info.plist`, entitlements e textos de permissão**

Em `apps/ios/ios/Runner/Info.plist` (o do template; `plutil -lint` aprovou o resultado): ponha o cabeçalho SPDX em comentários logo depois da declaração XML; `CFBundleDisplayName` e `CFBundleName` passam a `SFM`; e acrescente, antes de `LSRequiresIPhoneOS`:

```xml
	<key>CFBundleLocalizations</key>
	<array>
		<string>en</string>
		<string>pt-BR</string>
	</array>
	<key>CFBundleURLTypes</key>
	<array>
		<dict>
			<key>CFBundleURLName</key>
			<string>com.syvoray.sfm</string>
			<key>CFBundleURLSchemes</key>
			<array>
				<string>sfm</string>
			</array>
		</dict>
	</array>
	<key>FlutterDeepLinkingEnabled</key>
	<false/>
	<key>ITSAppUsesNonExemptEncryption</key>
	<false/>
	<key>NSAppTransportSecurity</key>
	<dict>
		<key>NSAllowsLocalNetworking</key>
		<true/>
		<key>NSExceptionDomains</key>
		<dict>
			<key>home.arpa</key>
			<dict>
				<key>NSExceptionAllowsInsecureHTTPLoads</key>
				<true/>
				<key>NSIncludesSubdomains</key>
				<true/>
			</dict>
			<key>internal</key>
			<dict>
				<key>NSExceptionAllowsInsecureHTTPLoads</key>
				<true/>
				<key>NSIncludesSubdomains</key>
				<true/>
			</dict>
			<key>lan</key>
			<dict>
				<key>NSExceptionAllowsInsecureHTTPLoads</key>
				<true/>
				<key>NSIncludesSubdomains</key>
				<true/>
			</dict>
		</dict>
	</dict>
	<key>NSLocalNetworkUsageDescription</key>
	<string>SFM connects to your SFM server on this network.</string>
	<key>NSMicrophoneUsageDescription</key>
	<string>SFM records voice notes about your files.</string>
```

`NSAllowsLocalNetworking` cobre endereços IP, nomes sem ponto e `.local` (ATS do iOS 17 em diante); `home.arpa`, `internal` e `lan` cobrem os nomes de rede doméstica com ponto. `FlutterDeepLinkingEnabled = false` porque a URL `sfm://share` só acorda o app (Task 9) e não pode virar uma rota do go_router. `ITSAppUsesNonExemptEncryption = false` é verdade aqui: o app só usa a criptografia do sistema (HTTPS).

`apps/ios/ios/Runner/Runner.entitlements`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!-- SPDX-License-Identifier: Apache-2.0 -->
<!-- Copyright 2026 The Syvoray File Master Authors -->
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>com.apple.security.application-groups</key>
	<array>
		<string>group.com.syvoray.sfm</string>
	</array>
</dict>
</plist>
```

`apps/ios/ios/Runner/en.lproj/InfoPlist.strings`:

```
/* SPDX-License-Identifier: Apache-2.0 */
/* Copyright 2026 The Syvoray File Master Authors */
"NSMicrophoneUsageDescription" = "SFM records voice notes about your files.";
"NSLocalNetworkUsageDescription" = "SFM connects to your SFM server on this network.";
```

`apps/ios/ios/Runner/pt-BR.lproj/InfoPlist.strings`:

```
/* SPDX-License-Identifier: Apache-2.0 */
/* Copyright 2026 The Syvoray File Master Authors */
"NSMicrophoneUsageDescription" = "O SFM grava notas de voz sobre os seus arquivos.";
"NSLocalNetworkUsageDescription" = "O SFM se conecta ao seu servidor SFM nesta rede.";
```

- [ ] **Step 6: Lado nativo e configuração do projeto Xcode**

`AppDelegate.swift`: o do template com uma linha a mais em `didInitializeImplicitFlutterEngine`, depois do `GeneratedPluginRegistrant`:

```swift
    SfmNativePlugin.register(with: engineBridge.pluginRegistry.registrar(forPlugin: "SfmNativePlugin")!)
```

`SfmNativePlugin.swift`: cria `FlutterMethodChannel(name: "com.syvoray.sfm/native", binaryMessenger: registrar.messenger())`, registra-se com `addMethodCallDelegate` e guarda a instância num `static var` para `notifySharesAvailable` (que chama `invokeMethod("sharesAvailable", arguments: nil)`). `requestMicrophone`: no iOS 17 ou mais novo, `AVAudioApplication.shared.recordPermission` (`.granted` → `true`, `.denied` → `false`, senão `AVAudioApplication.requestRecordPermission`); antes disso, o mesmo com `AVAudioSession.sharedInstance().recordPermission` e `requestRecordPermission`; a resposta volta na fila principal. Outro método: `FlutterMethodNotImplemented`.

`apps/ios/ios/tool/configure_project.rb` (aprovado pelo teste do Step 2 sobre o projeto renderizado do template 3.50.1, ver "Fatos verificados"):

```ruby
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Configures ios/Runner.xcodeproj for SFM: bundle ids, entitlements, pt-BR and the native
# plugin. Task 9 adds the ShareExtension target. Safe to run any number of times.
# Usage: ruby tool/configure_project.rb [path/to/Runner.xcodeproj]
require 'xcodeproj'

APP_ID = 'com.syvoray.sfm'

project_path = ARGV[0] || File.expand_path('../Runner.xcodeproj', __dir__)
project = Xcodeproj::Project.open(project_path)
runner = project.targets.find { |t| t.name == 'Runner' } || abort('no Runner target')
tests = project.targets.find { |t| t.name == 'RunnerTests' }

def group_at(parent, name)
  parent.children.find { |c| c.display_name == name && c.isa == 'PBXGroup' } ||
    parent.new_group(name, name)
end

def file_in(group, name)
  group.files.find { |f| f.path == name } || group.new_reference(name)
end

def variant_group(project, parent, name, regions)
  variant = parent.children.find { |c| c.isa == 'PBXVariantGroup' && c.name == name } ||
            parent.new_variant_group(name)
  regions.each do |region|
    path = "#{region}.lproj/#{name}"
    next if variant.files.any? { |f| f.path == path }
    ref = variant.new_reference(path)
    ref.name = region
    ref.last_known_file_type = 'text.plist.strings'
  end
  variant
end

def add_once(phase, ref)
  phase.add_file_reference(ref, true)
end

project.root_object.known_regions = (project.root_object.known_regions + ['pt-BR']).uniq

runner.build_configurations.each do |config|
  config.build_settings['PRODUCT_BUNDLE_IDENTIFIER'] = APP_ID
  config.build_settings['CODE_SIGN_ENTITLEMENTS'] = 'Runner/Runner.entitlements'
end
tests&.build_configurations&.each do |config|
  config.build_settings['PRODUCT_BUNDLE_IDENTIFIER'] = "#{APP_ID}.RunnerTests"
end

main = project.main_group
runner_group = main['Runner'] || abort('no Runner group')
add_once(runner.source_build_phase, file_in(runner_group, 'SfmNativePlugin.swift'))
add_once(runner.resources_build_phase, variant_group(project, runner_group, 'InfoPlist.strings', %w[en pt-BR]))

project.save
puts "configured #{project_path}"
```

Run: `gem install --user-install --no-document xcodeproj -v 1.28.1 && ruby apps/ios/ios/tool/configure_project.rb`
Expected: `configured .../apps/ios/ios/Runner.xcodeproj`; rodar de novo não muda o `project.pbxproj` (`git diff --stat` igual).

`apps/tool/native-tests.sh` (executável, cabeçalho SPDX), com esta primeira suíte:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Runs the native tests this machine can run and names the ones it skips.
set -euo pipefail

apps="$(cd "$(dirname "$0")/.." && pwd)"
ran=0
skip() { echo "SKIP: $1"; }

if ruby -e 'require "xcodeproj"' >/dev/null 2>&1; then
  ruby "$apps/ios/ios/tool/configure_project_test.rb"
  ran=$((ran + 1))
else
  skip "iOS project configuration (gem install --user-install --no-document xcodeproj -v 1.28.1)"
fi

echo "native tests: $ran suite(s) ran"
```

No `Makefile`: `APPS_P10 := shared/sfm_platform android ios` e

```make
IOS_BUILD_ENV := BYPASS_PERMISSION_IOSADDTOPHOTOLIBRARY=1 BYPASS_PERMISSION_IOSCHANGEPHOTOLIBRARY=1

.PHONY: apps-build-ios apps-native-test

apps-build-ios:
	cd apps/ios && $(IOS_BUILD_ENV) flutter build ios --release --no-codesign

apps-native-test:
	bash apps/tool/native-tests.sh
```

- [ ] **Step 7: Run tests to verify they pass**

Run: `cd apps/ios && flutter test`
Expected: PASS, 6 testes.

Run: `make apps-native-test`
Expected: `3 runs, 17 assertions, 0 failures` e `native tests: 1 suite(s) ran`.

Run (só num Mac com Xcode; na máquina de desenvolvimento sem Xcode, este passo é o job `ios` da Task 15): `make apps-build-ios`
Expected: `Built build/ios/iphoneos/Runner.app`.

- [ ] **Step 8: Commit**

```bash
git add apps/ios apps/pubspec.yaml apps/pubspec.lock apps/tool/native-tests.sh Makefile
git commit -s -m "feat(ios): create the iOS app with local-network, microphone and URL scheme configuration"
```

---

### Task 9: iOS — extensão de compartilhamento

A extensão não roda Flutter (memória de extensão é curta): ela copia o que foi compartilhado para uma caixa de entrada no contêiner do App Group, tenta abrir o app por `sfm://share` e termina. O app drena a caixa sempre que fica ativo, então nada se perde se a abertura falhar. `ShareInbox.swift` só usa Foundation e compila nos dois alvos e num arnês de linha de comando, que roda no macOS sem Xcode.

**Files:**
- Create: `apps/ios/ios/Shared/ShareInbox.swift`, `apps/ios/ios/Shared/Tests/main.swift`, `apps/ios/ios/tool/test-share-inbox.sh`
- Create: `apps/ios/ios/ShareExtension/ShareViewController.swift`, `ShareExtension/Info.plist`, `ShareExtension/ShareExtension.entitlements`, `ShareExtension/ShareExtension.xcconfig`, `ShareExtension/en.lproj/Localizable.strings`, `ShareExtension/pt-BR.lproj/Localizable.strings`
- Modify: `apps/ios/ios/tool/configure_project.rb`, `apps/ios/ios/Runner/SfmNativePlugin.swift`, `apps/ios/ios/Runner/SceneDelegate.swift`, `apps/tool/native-tests.sh`
- Test: `apps/ios/ios/Shared/Tests/main.swift`, `apps/ios/ios/tool/configure_project_test.rb` (cresce), `apps/ios/test/native_config_test.dart` (cresce)

**Interfaces:**
- Consumes: `SfmNativePlugin` (Task 8); o formato de lote de `drainShares` (Task 4).
- Produces:
  ```swift
  struct ShareBatch: Codable, Equatable {
    struct Item: Codable, Equatable {
      var kind: String   // "file" or "text"
      var file: String?  // name of the staged file inside the batch directory
      var name: String?  // name to show and to upload with
      var mime: String?
      var text: String?
    }
    var id: String
    var createdAt: Date
    var items: [Item]
  }

  final class ShareInbox {
    static let appGroup = "group.com.syvoray.sfm"
    static let retention: TimeInterval // 7 days
    init(root: URL)
    /// <app group container>/ShareInbox; nil when the app group entitlement is missing.
    static func shared() -> ShareInbox?
    func newBatch() throws -> BatchWriter
    /// Committed, undelivered batches, oldest first, in the channel format; marks them delivered.
    func drain() -> [[String: Any]]
    /// Deletes batch directories older than the retention, delivered or not.
    func sweep(now: Date = Date())
    static func sanitize(_ name: String) -> String

    final class BatchWriter {
      let id: String
      let directory: URL
      var isEmpty: Bool { get }
      /// Copies the file now: the provider's temporary file is gone when its completion handler returns.
      func addFile(copying source: URL, name: String?, mime: String?) throws
      func addText(_ text: String) // empty text adds nothing
      /// Writes manifest.json last and atomically; only then can drain() see the batch.
      func commit(now: Date = Date()) throws
    }
  }
  ```
  - `drainShares` no `SfmNativePlugin` e `sharesAvailable` disparado pelo `SceneDelegate` quando a cena fica ativa ou recebe `sfm://share`.

- [ ] **Step 1: Write the failing tests**

`apps/ios/ios/Shared/Tests/main.swift`:

```swift
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
//
// Command-line tests for ShareInbox.swift. Run with ios/tool/test-share-inbox.sh.

import Foundation

var failures = 0

func expect(_ condition: @autoclosure () -> Bool, _ message: String, line: Int = #line) {
  if !condition() {
    failures += 1
    print("FAIL line \(line): \(message)")
  }
}

func temporaryInbox() -> ShareInbox {
  let root = FileManager.default.temporaryDirectory
    .appendingPathComponent("share-inbox-test-\(UUID().uuidString)", isDirectory: true)
  try! FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
  return ShareInbox(root: root)
}

func sourceFile(_ name: String, _ content: String) -> URL {
  let directory = FileManager.default.temporaryDirectory
    .appendingPathComponent("share-source-\(UUID().uuidString)", isDirectory: true)
  try! FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
  let url = directory.appendingPathComponent(name)
  try! content.data(using: .utf8)!.write(to: url)
  return url
}

func items(_ batch: [String: Any]) -> [[String: Any]] { batch["items"] as! [[String: Any]] }

func testCommitThenDrainReturnsFilesAndText() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  try! writer.addFile(copying: sourceFile("report.pdf", "12345"), name: nil, mime: "application/pdf")
  writer.addText("see page 3")
  try! writer.commit()

  let drained = inbox.drain()
  expect(drained.count == 1, "one batch, got \(drained.count)")
  guard let batch = drained.first else { return }
  expect(batch["id"] as? String == writer.id, "batch id")
  let got = items(batch)
  expect(got.count == 2, "two items, got \(got.count)")
  expect(got[0]["kind"] as? String == "file", "first item is the file")
  expect(got[0]["name"] as? String == "report.pdf", "name = \(String(describing: got[0]["name"]))")
  expect(got[0]["mime"] as? String == "application/pdf", "mime")
  expect((got[0]["size"] as? Int64) == 5, "size = \(String(describing: got[0]["size"]))")
  expect((got[0]["modified_ms"] as? Int64 ?? 0) > 0, "modified_ms is set")
  let path = got[0]["path"] as? String ?? ""
  expect(path.hasPrefix(inbox.root.path), "path is inside the inbox: \(path)")
  expect((try? String(contentsOfFile: path, encoding: .utf8)) == "12345", "staged content")
  expect(got[1]["kind"] as? String == "text" && got[1]["text"] as? String == "see page 3", "text item")
}

func testDrainDeliversEachBatchOnce() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  writer.addText("hello")
  try! writer.commit()
  expect(inbox.drain().count == 1, "first drain delivers the batch")
  expect(inbox.drain().isEmpty, "second drain must be empty")
}

func testUncommittedBatchIsInvisible() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  try! writer.addFile(copying: sourceFile("a.txt", "a"), name: nil, mime: nil)
  expect(inbox.drain().isEmpty, "a batch without a manifest must not be delivered")
  try! writer.commit()
  expect(inbox.drain().count == 1, "it is delivered once committed")
}

func testSameNameTwiceKeepsBothFiles() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  try! writer.addFile(copying: sourceFile("IMG_0001.JPG", "first"), name: nil, mime: "image/jpeg")
  try! writer.addFile(copying: sourceFile("IMG_0001.JPG", "second!"), name: nil, mime: "image/jpeg")
  try! writer.commit()
  let got = items(inbox.drain()[0])
  expect(got.count == 2, "both files are kept")
  expect(got[0]["name"] as? String == "IMG_0001.JPG" && got[1]["name"] as? String == "IMG_0001.JPG", "names are preserved")
  expect(got[0]["path"] as? String != got[1]["path"] as? String, "staged paths differ")
  expect((got[1]["size"] as? Int64) == 7, "second file content is its own")
}

func testNameWithSeparatorsIsSanitized() {
  expect(ShareInbox.sanitize("a/b:c.txt") == "a_b_c.txt", "separators become underscores")
  expect(ShareInbox.sanitize("  ") == "file", "blank becomes file")
  expect(ShareInbox.sanitize("..") == "file", "dot-dot becomes file")
}

func testOldestBatchComesFirst() {
  let inbox = temporaryInbox()
  let newer = try! inbox.newBatch()
  newer.addText("newer")
  try! newer.commit(now: Date(timeIntervalSince1970: 2_000))
  let older = try! inbox.newBatch()
  older.addText("older")
  try! older.commit(now: Date(timeIntervalSince1970: 1_000))
  let drained = inbox.drain()
  expect(drained.count == 2, "two batches")
  expect(items(drained[0])[0]["text"] as? String == "older", "oldest first")
}

func testSweepRemovesOnlyExpiredBatches() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  writer.addText("x")
  try! writer.commit()
  _ = inbox.drain()
  inbox.sweep(now: Date().addingTimeInterval(6 * 24 * 3600))
  expect(FileManager.default.fileExists(atPath: writer.directory.path), "kept before 7 days")
  inbox.sweep(now: Date().addingTimeInterval(8 * 24 * 3600))
  expect(!FileManager.default.fileExists(atPath: writer.directory.path), "removed after 7 days")
}

func testEmptyTextIsIgnored() {
  let inbox = temporaryInbox()
  let writer = try! inbox.newBatch()
  writer.addText("")
  expect(writer.isEmpty, "empty text adds no item")
  try! writer.commit()
  expect(inbox.drain().isEmpty, "a batch without items is not delivered")
}

testCommitThenDrainReturnsFilesAndText()
testDrainDeliversEachBatchOnce()
testUncommittedBatchIsInvisible()
testSameNameTwiceKeepsBothFiles()
testNameWithSeparatorsIsSanitized()
testOldestBatchComesFirst()
testSweepRemovesOnlyExpiredBatches()
testEmptyTextIsIgnored()

if failures > 0 {
  print("FAILED: \(failures) expectation(s)")
  exit(1)
}
print("PASS")
```

`apps/ios/ios/tool/test-share-inbox.sh` (executável):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Compiles Shared/ShareInbox.swift with its command-line tests and runs them (macOS, swiftc).
set -euo pipefail

ios="$(cd "$(dirname "$0")/.." && pwd)"
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
swiftc "$ios/Shared/ShareInbox.swift" "$ios/Shared/Tests/main.swift" -o "$out/share-inbox-tests"
"$out/share-inbox-tests"
```

Em `apps/ios/ios/tool/configure_project_test.rb`, acrescente:

```ruby
  def test_share_extension_is_embedded_before_the_run_script_phase
    runner = target('Runner')
    extension = target('ShareExtension')
    assert_equal 'com.apple.product-type.app-extension', extension.product_type
    first = runner.build_phases.first
    assert_equal 'Embed Foundation Extensions', first.display_name
    assert_equal [extension.product_reference], first.files_references
    assert_equal 1, runner.dependencies.count { |d| d.target == extension }
  end

  def test_extension_settings_match_the_app_in_every_configuration
    runner = target('Runner')
    extension = target('ShareExtension')
    assert_equal runner.build_configurations.map(&:name).sort, extension.build_configurations.map(&:name).sort
    extension.build_configurations.each do |c|
      s = c.build_settings
      assert_equal 'com.syvoray.sfm.ShareExtension', s['PRODUCT_BUNDLE_IDENTIFIER'], c.name
      assert_equal '15.0', s['IPHONEOS_DEPLOYMENT_TARGET'], c.name
      assert_equal 'ShareExtension/Info.plist', s['INFOPLIST_FILE'], c.name
      assert_equal 'ShareExtension/ShareExtension.entitlements', s['CODE_SIGN_ENTITLEMENTS'], c.name
      assert_equal 'ShareExtension.xcconfig', c.base_configuration_reference.path, c.name
    end
  end

  def test_share_inbox_compiles_into_both_targets_once
    %w[Runner ShareExtension].each do |name|
      files = target(name).source_build_phase.files_references.map(&:path)
      assert_equal 1, files.count('ShareInbox.swift'), name
    end
  end
```

Em `apps/ios/test/native_config_test.dart`, acrescente dentro de `main`:

```dart
  test('the share extension accepts files, images, movies, text and links', () {
    final extension = readPlist('ios/ShareExtension/Info.plist')['NSExtension']! as Map<String, Object?>;
    expect(extension['NSExtensionPointIdentifier'], 'com.apple.share-services');
    expect(extension['NSExtensionPrincipalClass'], r'$(PRODUCT_MODULE_NAME).ShareViewController');
    expect((extension['NSExtensionAttributes']! as Map<String, Object?>)['NSExtensionActivationRule'], {
      'NSExtensionActivationSupportsFileWithMaxCount': 50,
      'NSExtensionActivationSupportsImageWithMaxCount': 50,
      'NSExtensionActivationSupportsMovieWithMaxCount': 50,
      'NSExtensionActivationSupportsText': true,
      'NSExtensionActivationSupportsWebURLWithMaxCount': 1,
    });
  });

  test('the extension shares the app group and carries the app version', () {
    expect(readPlist('ios/ShareExtension/ShareExtension.entitlements'), {
      'com.apple.security.application-groups': ['group.com.syvoray.sfm'],
    });
    final info = readPlist('ios/ShareExtension/Info.plist');
    expect((info['CFBundleShortVersionString'], info['CFBundleVersion']), (r'$(FLUTTER_BUILD_NAME)', r'$(FLUTTER_BUILD_NUMBER)'));
  });

  test('the extension messages are translated', () {
    final en = readStrings('ios/ShareExtension/en.lproj/Localizable.strings');
    final pt = readStrings('ios/ShareExtension/pt-BR.lproj/Localizable.strings');
    expect(en.keys.toSet(), {'share.saving', 'share.failed'});
    expect(pt.keys.toSet(), en.keys.toSet());
    expect(pt['share.saving'], isNot(en['share.saving']));
  });
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `bash apps/ios/ios/tool/test-share-inbox.sh`
Expected: erro do `swiftc`: `ShareInbox.swift` não existe.

Run: `ruby apps/ios/ios/tool/configure_project_test.rb`
Expected: FAIL nos três testes novos (`no ShareExtension target`).

Run: `cd apps/ios && flutter test test/native_config_test.dart`
Expected: FAIL nos três testes novos (arquivos da extensão não existem).

- [ ] **Step 3: Implement `ShareInbox.swift`**

Conforme a interface (aprovado pelo arnês acima com o `swiftc` 6.4.2, ver "Fatos verificados"). O que a interface não fixa: cada lote é o diretório `<root>/<uuid minúsculo>/`; um arquivo é copiado para `<índice>-<nome saneado>`, onde o índice é a posição do item no lote (dois arquivos com o mesmo nome não colidem); `commit` grava `manifest.json` com `JSONEncoder` (datas em `.millisecondsSince1970`) e `options: .atomic`; `drain` lê só diretórios com `manifest.json`, ordena por `createdAt`, monta cada item no formato do canal (`size` e `modified_ms` como `Int64`, lidos dos atributos do arquivo copiado; `mime` vazio quando ausente), renomeia `manifest.json` para `delivered.json` e omite lotes sem itens; os caminhos devolvidos são montados a partir de `root` (o enumerador resolveria `/var` para `/private/var`); `sweep` apaga diretórios cuja data de criação passou de `retention`; `sanitize` troca `/` e `:` por `_`, apara espaços e devolve `file` para vazio, `.` ou `..`.

Run: `bash apps/ios/ios/tool/test-share-inbox.sh`
Expected: `PASS`.

- [ ] **Step 4: A extensão**

`apps/ios/ios/ShareExtension/Info.plist` (aprovado por `plutil -lint`):

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!-- SPDX-License-Identifier: Apache-2.0 -->
<!-- Copyright 2026 The Syvoray File Master Authors -->
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>$(DEVELOPMENT_LANGUAGE)</string>
	<key>CFBundleDisplayName</key>
	<string>SFM</string>
	<key>CFBundleExecutable</key>
	<string>$(EXECUTABLE_NAME)</string>
	<key>CFBundleIdentifier</key>
	<string>$(PRODUCT_BUNDLE_IDENTIFIER)</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>$(PRODUCT_NAME)</string>
	<key>CFBundlePackageType</key>
	<string>XPC!</string>
	<key>CFBundleShortVersionString</key>
	<string>$(FLUTTER_BUILD_NAME)</string>
	<key>CFBundleVersion</key>
	<string>$(FLUTTER_BUILD_NUMBER)</string>
	<key>NSExtension</key>
	<dict>
		<key>NSExtensionAttributes</key>
		<dict>
			<key>NSExtensionActivationRule</key>
			<dict>
				<key>NSExtensionActivationSupportsFileWithMaxCount</key>
				<integer>50</integer>
				<key>NSExtensionActivationSupportsImageWithMaxCount</key>
				<integer>50</integer>
				<key>NSExtensionActivationSupportsMovieWithMaxCount</key>
				<integer>50</integer>
				<key>NSExtensionActivationSupportsText</key>
				<true/>
				<key>NSExtensionActivationSupportsWebURLWithMaxCount</key>
				<integer>1</integer>
			</dict>
		</dict>
		<key>NSExtensionPointIdentifier</key>
		<string>com.apple.share-services</string>
		<key>NSExtensionPrincipalClass</key>
		<string>$(PRODUCT_MODULE_NAME).ShareViewController</string>
	</dict>
</dict>
</plist>
```

`ShareExtension.entitlements`: igual ao `Runner.entitlements` da Task 8. `ShareExtension.xcconfig`:

```
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
// FLUTTER_BUILD_NAME and FLUTTER_BUILD_NUMBER: the extension must carry the app's version.
#include "../Flutter/Generated.xcconfig"
```

`en.lproj/Localizable.strings`: `"share.saving" = "Saving to SFM…";` e `"share.failed" = "SFM could not keep these items. Open SFM and share them again.";`. `pt-BR.lproj/Localizable.strings`: `"share.saving" = "Salvando no SFM…";` e `"share.failed" = "O SFM não conseguiu guardar estes itens. Abra o SFM e compartilhe de novo.";`. Os dois com o cabeçalho SPDX em `/* */`.

`ShareViewController.swift` (`final class ShareViewController: UIViewController`): mostra um `UILabel` central com `share.saving`; em `viewDidAppear`, numa `Task`: obtém `ShareInbox.shared()` e um `newBatch()` (se falhar, mostra `share.failed` e termina depois de 2 s); percorre os `NSItemProvider` de todos os `NSExtensionItem`, um de cada vez (`withCheckedContinuation`): URL que não é de arquivo (`UTType.url` sem `UTType.fileURL`) vira `addText(url.absoluteString)`; texto (`UTType.plainText`) vira `addText`; qualquer outro (`UTType.item`) vem por `loadFileRepresentation(forTypeIdentifier:)` com o primeiro tipo registrado e é copiado **dentro** do bloco com `addFile(copying:name:mime:)`, com o nome de `suggestedName` (mais a extensão do arquivo temporário quando faltar) e o MIME de `UTType(filenameExtension:)?.preferredMIMEType`; um item que falha é pulado. Depois: `commit()` se o lote não estiver vazio, abre o app e chama `extensionContext?.completeRequest(returningItems: nil)`. Para abrir o app (o `UIApplication.shared` não existe numa extensão), percorra a cadeia de respondedores:

```swift
  private func openApp() {
    let url = URL(string: "sfm://share")!
    var responder: UIResponder? = self
    while let current = responder {
      if let application = current as? UIApplication {
        application.open(url, options: [:], completionHandler: nil)
        return
      }
      responder = current.next
    }
  }
```

- [ ] **Step 5: O app drena a caixa**

Em `SfmNativePlugin.handle`, o caso `"drainShares"`: sem `ShareInbox.shared()` devolve `[]`; senão chama `sweep()` e devolve `drain()`. `SceneDelegate.swift`:

```swift
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
import Flutter
import UIKit

class SceneDelegate: FlutterSceneDelegate {
  override func sceneDidBecomeActive(_ scene: UIScene) {
    super.sceneDidBecomeActive(scene)
    SfmNativePlugin.notifySharesAvailable()
  }

  override func scene(_ scene: UIScene, openURLContexts URLContexts: Set<UIOpenURLContext>) {
    super.scene(scene, openURLContexts: URLContexts)
    SfmNativePlugin.notifySharesAvailable()
  }
}
```

Se o compilador disser que um destes métodos não sobrescreve nada no `FlutterSceneDelegate` da versão fixada, tire `override` e a chamada a `super` só desse método.

- [ ] **Step 6: O alvo da extensão no projeto Xcode**

`apps/ios/ios/tool/configure_project.rb` passa a ser (versão aprovada pelos cinco testes, ver "Fatos verificados"):

```ruby
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Configures ios/Runner.xcodeproj for SFM: bundle ids, entitlements, pt-BR, the native plugin,
# the shared ShareInbox source and the ShareExtension target. Safe to run any number of times.
# Usage: ruby tool/configure_project.rb [path/to/Runner.xcodeproj]
require 'xcodeproj'

APP_ID = 'com.syvoray.sfm'
EXTENSION = 'ShareExtension'
DEPLOYMENT_TARGET = '15.0'

project_path = ARGV[0] || File.expand_path('../Runner.xcodeproj', __dir__)
project = Xcodeproj::Project.open(project_path)
runner = project.targets.find { |t| t.name == 'Runner' } || abort('no Runner target')
tests = project.targets.find { |t| t.name == 'RunnerTests' }

def group_at(parent, name)
  parent.children.find { |c| c.display_name == name && c.isa == 'PBXGroup' } ||
    parent.new_group(name, name)
end

def file_in(group, name)
  group.files.find { |f| f.path == name } || group.new_reference(name)
end

def variant_group(project, parent, name, regions)
  variant = parent.children.find { |c| c.isa == 'PBXVariantGroup' && c.name == name } ||
            parent.new_variant_group(name)
  regions.each do |region|
    path = "#{region}.lproj/#{name}"
    next if variant.files.any? { |f| f.path == path }
    ref = variant.new_reference(path)
    ref.name = region
    ref.last_known_file_type = 'text.plist.strings'
  end
  variant
end

def add_once(phase, ref)
  phase.add_file_reference(ref, true)
end

project.root_object.known_regions = (project.root_object.known_regions + ['pt-BR']).uniq

runner.build_configurations.each do |config|
  config.build_settings['PRODUCT_BUNDLE_IDENTIFIER'] = APP_ID
  config.build_settings['CODE_SIGN_ENTITLEMENTS'] = 'Runner/Runner.entitlements'
end
tests&.build_configurations&.each do |config|
  config.build_settings['PRODUCT_BUNDLE_IDENTIFIER'] = "#{APP_ID}.RunnerTests"
end

main = project.main_group
runner_group = main['Runner'] || abort('no Runner group')
add_once(runner.source_build_phase, file_in(runner_group, 'SfmNativePlugin.swift'))
add_once(runner.resources_build_phase, variant_group(project, runner_group, 'InfoPlist.strings', %w[en pt-BR]))

shared = group_at(main, 'Shared')
inbox = file_in(shared, 'ShareInbox.swift')
add_once(runner.source_build_phase, inbox)

extension = project.targets.find { |t| t.name == EXTENSION } ||
            project.new_target(:app_extension, EXTENSION, :ios, DEPLOYMENT_TARGET)
ext_group = group_at(main, EXTENSION)
add_once(extension.source_build_phase, file_in(ext_group, 'ShareViewController.swift'))
add_once(extension.source_build_phase, inbox)
add_once(extension.resources_build_phase, variant_group(project, ext_group, 'Localizable.strings', %w[en pt-BR]))
xcconfig = file_in(ext_group, 'ShareExtension.xcconfig')

# new_target creates Debug and Release only; Profile must exist too.
project.build_configurations.map(&:name).each do |name|
  config = extension.build_configurations.find { |c| c.name == name } ||
           extension.add_build_configuration(name, name == 'Debug' ? :debug : :release)
  config.base_configuration_reference = xcconfig
  config.build_settings.merge!(
    'PRODUCT_NAME' => '$(TARGET_NAME)',
    'PRODUCT_BUNDLE_IDENTIFIER' => "#{APP_ID}.#{EXTENSION}",
    'INFOPLIST_FILE' => "#{EXTENSION}/Info.plist",
    'GENERATE_INFOPLIST_FILE' => 'NO',
    'CODE_SIGN_ENTITLEMENTS' => "#{EXTENSION}/#{EXTENSION}.entitlements",
    'IPHONEOS_DEPLOYMENT_TARGET' => DEPLOYMENT_TARGET,
    'SWIFT_VERSION' => '5.0',
    'TARGETED_DEVICE_FAMILY' => '1,2',
    'SKIP_INSTALL' => 'YES',
    # The extension opens the app through the responder chain (UIApplication.open), which
    # does not compile under the extension-only API check.
    'APPLICATION_EXTENSION_API_ONLY' => 'NO'
  )
end

runner.add_dependency(extension) unless runner.dependencies.any? { |d| d.target == extension }
embed = runner.copy_files_build_phases.find { |p| p.name == 'Embed Foundation Extensions' } ||
        runner.new_copy_files_build_phase('Embed Foundation Extensions')
embed.symbol_dst_subfolder_spec = :plug_ins
unless embed.files_references.include?(extension.product_reference)
  build_file = embed.add_file_reference(extension.product_reference, true)
  build_file.settings = { 'ATTRIBUTES' => ['RemoveHeadersOnCopy'] }
end
# Flutter's guide: the embed phase must come before the "Run Script" phase, or Xcode reports
# a dependency cycle between Runner and the extension.
runner.build_phases.delete(embed)
runner.build_phases.insert(0, embed)

project.save
puts "configured #{project_path}"
```

Run: `ruby apps/ios/ios/tool/configure_project.rb`
Expected: `configured .../Runner.xcodeproj`.

Em `apps/tool/native-tests.sh`, antes da última linha:

```bash
if [ "$(uname)" = Darwin ] && command -v swiftc >/dev/null; then
  bash "$apps/ios/ios/tool/test-share-inbox.sh"
  ran=$((ran + 1))
else
  skip "iOS share inbox (macOS with swiftc)"
fi
```

- [ ] **Step 7: Run tests to verify they pass**

Run: `make apps-native-test && (cd apps/ios && flutter test)`
Expected: `5 runs, 42 assertions, 0 failures`, `PASS` do arnês, `native tests: 2 suite(s) ran` (no macOS); os 9 testes Dart passam.

Run (Mac com Xcode, ou o job `ios` da Task 15): `make apps-build-ios`
Expected: `Built build/ios/iphoneos/Runner.app`, e `Runner.app/PlugIns/ShareExtension.appex` existe.

- [ ] **Step 8: Commit**

```bash
git add apps/ios apps/tool/native-tests.sh
git commit -s -m "feat(ios): add the share extension and drain its inbox when the app becomes active"
```

---

### Task 10: macOS

A janela é o destino do arraste (nada fica sobre o Flutter, então todo clique chega a ele); o menu File com Cmd+O e Shift+Cmd+O e o tamanho e posição da janela são do AppKit; microfone e "mostrar no Finder" passam pelo canal. Três dos arquivos Swift não importam Flutter e são testados por um arnês de linha de comando com o `swiftc` das Command Line Tools.

**Files:**
- Create (por `flutter create`, depois editados): `apps/macos/pubspec.yaml`, `analysis_options.yaml`, `README.md`, `lib/main.dart`, `apps/macos/macos/` inteiro
- Create: `apps/macos/lib/macos_platform_services.dart`, `apps/macos/macos/Runner/NativeBridge.swift`, `DropWindow.swift`, `AppMenu.swift`, `SystemAccess.swift`, `Runner/en.lproj/Localizable.strings`, `Runner/pt-BR.lproj/Localizable.strings`, `Runner/en.lproj/InfoPlist.strings`, `Runner/pt-BR.lproj/InfoPlist.strings`, `apps/macos/macos/RunnerNativeTests/main.swift`, `apps/macos/macos/tool/test-native.sh`, `apps/macos/macos/tool/configure_project.rb`
- Modify: `apps/macos/macos/Runner/Info.plist`, `DebugProfile.entitlements`, `Release.entitlements`, `Configs/AppInfo.xcconfig`, `MainFlutterWindow.swift`, `Runner.xcodeproj/project.pbxproj` (pelo script), `apps/pubspec.yaml`, `apps/tool/native-tests.sh`, `Makefile`
- Test: `apps/macos/test/macos_platform_services_test.dart`, `apps/macos/test/native_config_test.dart`, `apps/macos/macos/RunnerNativeTests/main.swift`, `apps/macos/macos/tool/configure_project_test.rb`

**Interfaces:**
- Consumes: `DesktopPlatformServices`, `DesktopComponents`, `fakeDesktopComponents`, `readPlist`, `readStrings` (Task 6); o protocolo do canal (Task 4).
- Produces:
  ```dart
  class MacosPlatformServices extends DesktopPlatformServices {
    MacosPlatformServices({DesktopComponents? components}); // SfmPlatform.macos, components ?? DesktopComponents.live(SfmPlatform.macos)
  }
  ```
  ```swift
  class DropWindow: NSWindow, NSDraggingDestination {
    func acceptFileDrops(_ handler: @escaping ([String]) -> Void)
    static func filePaths(on pasteboard: NSPasteboard) -> [String]
  }
  final class AppMenu: NSObject {
    static let uploadFiles = "upload_files"
    static let uploadFolder = "upload_folder"
    static let identifier: NSUserInterfaceItemIdentifier // "com.syvoray.sfm.menu.file"
    var onCommand: ((String) -> Void)?
    /// Inserts the File menu right after the application menu, once.
    func install(into mainMenu: NSMenu)
  }
  enum SystemAccess {
    static func requestMicrophone(_ completion: @escaping (Bool) -> Void)
    /// Selects the file in Finder; false when it does not exist.
    static func reveal(path: String) -> Bool
  }
  final class NativeBridge: NSObject {
    init(messenger: FlutterBinaryMessenger, window: DropWindow)
  }
  ```

- [ ] **Step 1: Criar o projeto**

```bash
cd apps
flutter create --platforms=macos --org com.syvoray --project-name sfm_macos --empty --no-pub macos
```

`pubspec.yaml`, `analysis_options.yaml` (com `macos/**` excluído) e `README.md` como os do iOS (Task 8, Step 1), com `name: sfm_macos` e `description: SFM for macOS.`. Acrescente `- macos` ao `workspace:` e rode `cd apps && flutter pub get`.

- [ ] **Step 2: Write the failing tests**

`apps/macos/test/macos_platform_services_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  test('constructing the live services needs no binding', () {
    expect(MacosPlatformServices.new, returnsNormally);
  });

  test('macOS takes drops and folders and reveals in Finder', () {
    final services = MacosPlatformServices(components: fakeDesktopComponents(SfmPlatform.macos));
    final c = services.capabilities;
    expect(services.platform, SfmPlatform.macos);
    expect((c.dragAndDrop, c.folderUpload, c.backgroundTransfers, c.shareIntake, c.revealInFileManager, c.saveAs),
        (true, true, false, false, true, true));
  });
}
```

`apps/macos/test/native_config_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  test('macos entitlements allow outgoing connections in Debug and Release', () {
    for (final name in ['DebugProfile', 'Release']) {
      final entitlements = readPlist('macos/Runner/$name.entitlements');
      for (final key in [
        'com.apple.security.app-sandbox',
        'com.apple.security.network.client',
        'com.apple.security.device.audio-input',
        'com.apple.security.files.user-selected.read-write',
      ]) {
        expect(entitlements[key], isTrue, reason: '$name: $key');
      }
      // Keychain sharing needs a provisioning profile and would tie the app to one Mac.
      expect(entitlements.containsKey('keychain-access-groups'), isFalse, reason: name);
    }
    final release = readPlist('macos/Runner/Release.entitlements');
    expect(release.containsKey('com.apple.security.cs.allow-jit'), isFalse);
    expect(release.containsKey('com.apple.security.network.server'), isFalse);
  });

  test('macos Info.plist allows local networking and explains the prompts', () {
    final info = readPlist('macos/Runner/Info.plist');
    final ats = info['NSAppTransportSecurity']! as Map<String, Object?>;
    expect(ats['NSAllowsLocalNetworking'], isTrue);
    expect((ats['NSExceptionDomains']! as Map<String, Object?>).keys.toSet(), {'lan', 'home.arpa', 'internal'});
    expect(info['NSLocalNetworkUsageDescription'], isNotEmpty);
    expect(info['NSMicrophoneUsageDescription'], isNotEmpty);
    expect(info['CFBundleLocalizations'], ['en', 'pt-BR']);
  });

  test('the app is SFM.app with id com.syvoray.sfm', () {
    final appInfo = File('macos/Runner/Configs/AppInfo.xcconfig').readAsLinesSync();
    expect(appInfo, containsAll(['PRODUCT_NAME = SFM', 'PRODUCT_BUNDLE_IDENTIFIER = com.syvoray.sfm']));
  });

  test('menu and permission texts are translated', () {
    for (final (file, keys) in [
      ('Localizable.strings', {'menu.file', 'menu.upload_files', 'menu.upload_folder', 'menu.close_window'}),
      ('InfoPlist.strings', {'NSMicrophoneUsageDescription', 'NSLocalNetworkUsageDescription'}),
    ]) {
      final en = readStrings('macos/Runner/en.lproj/$file');
      final pt = readStrings('macos/Runner/pt-BR.lproj/$file');
      expect(en.keys.toSet(), keys, reason: file);
      expect(pt.keys.toSet(), keys, reason: file);
      for (final key in keys) {
        expect(pt[key], isNot(en[key]), reason: '$file: $key');
      }
    }
  });
}
```

`apps/macos/macos/RunnerNativeTests/main.swift`:

```swift
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
//
// Command-line tests for the Flutter-free native files. Run with macos/tool/test-native.sh.

import Cocoa

// NSMenu and NSWindow need the application object.
_ = NSApplication.shared

var failures = 0

func expect(_ condition: @autoclosure () -> Bool, _ message: String, line: Int = #line) {
  if !condition() {
    failures += 1
    print("FAIL line \(line): \(message)")
  }
}

/// The parts of a drag that DropWindow reads; everything else is inert.
final class FakeDrag: NSObject, NSDraggingInfo {
  let draggingPasteboard: NSPasteboard
  init(_ pasteboard: NSPasteboard) { draggingPasteboard = pasteboard }
  var draggingDestinationWindow: NSWindow? { nil }
  var draggingSourceOperationMask: NSDragOperation { .copy }
  var draggingLocation: NSPoint { .zero }
  var draggedImageLocation: NSPoint { .zero }
  var draggedImage: NSImage? { nil }
  var draggingSource: Any? { nil }
  var draggingSequenceNumber: Int { 1 }
  func slideDraggedImage(to screenPoint: NSPoint) {}
  var draggingFormation: NSDraggingFormation = .default
  var animatesToDestination = false
  var numberOfValidItemsForDrop = 0
  func enumerateDraggingItems(
    options enumOpts: NSDraggingItemEnumerationOptions = [], for view: NSView?,
    classes classArray: [AnyClass], searchOptions: [NSPasteboard.ReadingOptionKey: Any] = [:],
    using block: (NSDraggingItem, Int, UnsafeMutablePointer<ObjCBool>) -> Void
  ) {}
  var springLoadingHighlight: NSSpringLoadingHighlight { .none }
  func resetSpringLoading() {}
}

/// Calls the drag methods through the Objective-C runtime, as AppKit does, so the test
/// fails if they are not exposed to it.
func objcDraggingEntered(_ window: NSWindow, _ info: NSDraggingInfo) -> NSDragOperation {
  typealias Entered = @convention(c) (AnyObject, Selector, NSDraggingInfo) -> UInt
  let selector = #selector(NSDraggingDestination.draggingEntered(_:))
  let call = unsafeBitCast(window.method(for: selector), to: Entered.self)
  return NSDragOperation(rawValue: call(window, selector, info))
}

func objcPerformDrag(_ window: NSWindow, _ info: NSDraggingInfo) -> Bool {
  typealias Perform = @convention(c) (AnyObject, Selector, NSDraggingInfo) -> Bool
  let selector = #selector(NSDraggingDestination.performDragOperation(_:))
  let call = unsafeBitCast(window.method(for: selector), to: Perform.self)
  return call(window, selector, info)
}

func pasteboard(_ objects: [NSPasteboardWriting]) -> NSPasteboard {
  let board = NSPasteboard(name: NSPasteboard.Name("sfm-test-\(UUID().uuidString)"))
  board.clearContents()
  _ = board.writeObjects(objects)
  return board
}

func testFileMenuIsInsertedAfterTheApplicationMenu() {
  let main = NSMenu(title: "Main Menu")
  main.addItem(NSMenuItem(title: "SFM", action: nil, keyEquivalent: ""))
  main.addItem(NSMenuItem(title: "Edit", action: nil, keyEquivalent: ""))

  let menu = AppMenu()
  var received: [String] = []
  menu.onCommand = { received.append($0) }
  menu.install(into: main)
  menu.install(into: main)  // a second call must not add a second File menu

  expect(main.numberOfItems == 3, "three top-level menus, got \(main.numberOfItems)")
  guard let file = main.item(at: 1)?.submenu else {
    expect(false, "the File menu must be at index 1")
    return
  }
  expect(file.numberOfItems == 4, "File has 4 entries, got \(file.numberOfItems)")
  let files = file.item(at: 0)!
  expect(files.keyEquivalent == "o" && files.keyEquivalentModifierMask == [.command], "Upload Files is Cmd+O")
  let folder = file.item(at: 1)!
  expect(folder.keyEquivalent == "o" && folder.keyEquivalentModifierMask == [.command, .shift], "Upload Folder is Shift+Cmd+O")
  expect(file.item(at: 2)!.isSeparatorItem, "separator before Close Window")
  expect(file.item(at: 3)!.keyEquivalent == "w", "Close Window is Cmd+W")

  file.performActionForItem(at: 0)
  file.performActionForItem(at: 1)
  expect(received == [AppMenu.uploadFiles, AppMenu.uploadFolder], "commands = \(received)")
}

func testWindowAcceptsFilesAndFolders() {
  let window = DropWindow(
    contentRect: NSRect(x: 0, y: 0, width: 200, height: 200), styleMask: [.titled],
    backing: .buffered, defer: true)
  var dropped: [[String]] = []
  window.acceptFileDrops { dropped.append($0) }

  let board = pasteboard([
    URL(fileURLWithPath: "/tmp/some folder", isDirectory: true) as NSURL,
    URL(fileURLWithPath: "/tmp/a.txt") as NSURL,
    URL(string: "https://example.org/x")! as NSURL,
  ])
  defer { board.releaseGlobally() }
  expect(objcDraggingEntered(window, FakeDrag(board)) == .copy, "a file drag is accepted as a copy")
  expect(objcPerformDrag(window, FakeDrag(board)), "the drop is performed")
  expect(dropped == [["/tmp/some folder", "/tmp/a.txt"]], "dropped = \(dropped)")
}

func testWindowRefusesText() {
  let window = DropWindow(
    contentRect: NSRect(x: 0, y: 0, width: 200, height: 200), styleMask: [.titled],
    backing: .buffered, defer: true)
  var dropped = 0
  window.acceptFileDrops { _ in dropped += 1 }
  let board = NSPasteboard(name: NSPasteboard.Name("sfm-test-\(UUID().uuidString)"))
  defer { board.releaseGlobally() }
  board.clearContents()
  board.setString("just text", forType: .string)
  expect(objcDraggingEntered(window, FakeDrag(board)) == [], "text is not accepted")
  expect(!objcPerformDrag(window, FakeDrag(board)), "text drop is refused")
  expect(dropped == 0, "handler not called")
}

func testRevealRefusesMissingFile() {
  expect(!SystemAccess.reveal(path: "/nonexistent/\(UUID().uuidString)"), "missing file must answer false")
}

testFileMenuIsInsertedAfterTheApplicationMenu()
testWindowAcceptsFilesAndFolders()
testWindowRefusesText()
testRevealRefusesMissingFile()

if failures > 0 {
  print("FAILED: \(failures) expectation(s)")
  exit(1)
}
print("PASS")
```

`apps/macos/macos/tool/test-native.sh` (executável): igual ao `test-share-inbox.sh` da Task 9, compilando `Runner/SystemAccess.swift Runner/DropWindow.swift Runner/AppMenu.swift RunnerNativeTests/main.swift` a partir de `macos/`.

`apps/macos/macos/tool/configure_project_test.rb`: o cabeçalho, `setup`, `teardown` e as constantes do teste da Task 8, sem o método `target`, com `@runner = @project.targets.find { |t| t.name == 'Runner' }` ao fim do `setup`, e estes testes:

```ruby
  def test_native_sources_compile_into_runner_once
    paths = @runner.source_build_phase.files_references.map(&:path)
    %w[NativeBridge.swift DropWindow.swift AppMenu.swift SystemAccess.swift].each do |name|
      assert_equal 1, paths.count(name), name
    end
  end

  def test_strings_are_localized_in_english_and_portuguese
    assert_includes @project.root_object.known_regions, 'pt-BR'
    %w[Localizable.strings InfoPlist.strings].each do |name|
      variant = @runner.resources_build_phase.files_references.find { |r| r.display_name == name }
      refute_nil variant, name
      assert_equal %w[en pt-BR], variant.files.map(&:name).sort, name
    end
  end
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `cd apps/macos && flutter test`
Expected: FAIL de compilação (`MacosPlatformServices` não existe).

Run: `bash apps/macos/macos/tool/test-native.sh`
Expected: erro do `swiftc` (`SystemAccess.swift` não existe).

- [ ] **Step 4: Swift sem Flutter**

`DropWindow.swift` (aprovado pelo arnês, inclusive na chamada pelo runtime):

```swift
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import Cocoa

/// A window that accepts files and folders dragged from Finder. The window itself is the
/// drag destination, so no view is laid over Flutter and every click still reaches it.
class DropWindow: NSWindow, NSDraggingDestination {
  private var onDrop: (([String]) -> Void)?

  /// Starts accepting file drops; `handler` receives absolute paths.
  func acceptFileDrops(_ handler: @escaping ([String]) -> Void) {
    onDrop = handler
    registerForDraggedTypes([.fileURL])
  }

  func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation {
    return DropWindow.filePaths(on: sender.draggingPasteboard).isEmpty ? [] : .copy
  }

  func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
    let paths = DropWindow.filePaths(on: sender.draggingPasteboard)
    guard !paths.isEmpty, let onDrop = onDrop else { return false }
    onDrop(paths)
    return true
  }

  static func filePaths(on pasteboard: NSPasteboard) -> [String] {
    let options: [NSPasteboard.ReadingOptionKey: Any] = [.urlReadingFileURLsOnly: true]
    let urls = pasteboard.readObjects(forClasses: [NSURL.self], options: options) as? [URL] ?? []
    return urls.map { $0.path }
  }
}
```

`AppMenu.swift`: um `NSMenu` com título `NSLocalizedString("menu.file")` e quatro itens: `menu.upload_files` (tecla `o`, `[.command]`), `menu.upload_folder` (tecla `o`, `[.command, .shift]`), separador, `menu.close_window` (`#selector(NSWindow.performClose(_:))`, tecla `w`, sem alvo, para seguir a cadeia de respondedores). Os dois primeiros têm o próprio `AppMenu` como alvo e guardam o comando em `representedObject`; a ação chama `onCommand`. O item que segura o menu leva `identifier = AppMenu.identifier` e entra no índice 1 (`min(1, numberOfItems)`); se o menu principal já tiver um item com esse identificador, `install` não faz nada.

`SystemAccess.swift`: `requestMicrophone` usa `AVCaptureDevice.authorizationStatus(for: .audio)` (`.authorized` → `true`; `.notDetermined` → `requestAccess`, com a resposta na fila principal; o resto → `false`); `reveal` confere `FileManager.default.fileExists` e chama `NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath:)])`.

Run: `bash apps/macos/macos/tool/test-native.sh`
Expected: `PASS`.

- [ ] **Step 5: Swift com Flutter e configuração do pacote**

`MainFlutterWindow.swift` (o do template, agora subclasse de `DropWindow`):

```swift
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
import Cocoa
import FlutterMacOS

class MainFlutterWindow: DropWindow {
  static let frameName = "SfmMainWindow"
  private var bridge: NativeBridge?

  override func awakeFromNib() {
    let flutterViewController = FlutterViewController()
    let windowFrame = self.frame
    self.contentViewController = flutterViewController
    self.setFrame(windowFrame, display: true)
    minSize = NSSize(width: 480, height: 360)
    // Restore the size and position of the previous run, then keep saving them.
    _ = setFrameUsingName(MainFlutterWindow.frameName)
    _ = setFrameAutosaveName(MainFlutterWindow.frameName)

    RegisterGeneratedPlugins(registry: flutterViewController)
    bridge = NativeBridge(messenger: flutterViewController.engine.binaryMessenger, window: self)

    super.awakeFromNib()
  }
}
```

`NativeBridge.swift`: cria `FlutterMethodChannel(name: "com.syvoray.sfm/native", binaryMessenger: messenger)`; trata `requestMicrophone` (`SystemAccess.requestMicrophone`) e `reveal` (`SystemAccess.reveal(path:)` com o argumento `path`), e responde `FlutterMethodNotImplemented` ao resto; liga `window.acceptFileDrops` a `invokeMethod("filesDropped", arguments: ["paths": paths])` e `AppMenu.onCommand` a `invokeMethod("menuCommand", arguments: ["command": command])`; instala o menu em `NSApp.mainMenu` já, se ele existir, e de novo quando chegar `NSApplication.didFinishLaunchingNotification` (`install` é idempotente).

`Configs/AppInfo.xcconfig`, as três linhas de valor:

```
PRODUCT_NAME = SFM
PRODUCT_BUNDLE_IDENTIFIER = com.syvoray.sfm
PRODUCT_COPYRIGHT = Copyright © 2026 The Syvoray File Master Authors. Licensed under the Apache License 2.0.
```

`Release.entitlements` (aprovado por `plutil -lint`):

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!-- SPDX-License-Identifier: Apache-2.0 -->
<!-- Copyright 2026 The Syvoray File Master Authors -->
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>com.apple.security.app-sandbox</key>
	<true/>
	<key>com.apple.security.device.audio-input</key>
	<true/>
	<key>com.apple.security.files.user-selected.read-write</key>
	<true/>
	<key>com.apple.security.network.client</key>
	<true/>
</dict>
</plist>
```

`DebugProfile.entitlements`: as mesmas quatro chaves mais as duas do template (`com.apple.security.cs.allow-jit` e `com.apple.security.network.server`), em ordem alfabética.

`Info.plist`: cabeçalho SPDX, `CFBundleLocalizations` (`en`, `pt-BR`) antes de `CFBundleName`, e o mesmo bloco `NSAppTransportSecurity`, `NSLocalNetworkUsageDescription` e `NSMicrophoneUsageDescription` do iOS (Task 8, Step 5) antes de `NSHumanReadableCopyright`. Os `InfoPlist.strings` são os do iOS. `Localizable.strings`, em inglês: `"menu.file" = "File";`, `"menu.upload_files" = "Upload Files…";`, `"menu.upload_folder" = "Upload Folder…";`, `"menu.close_window" = "Close Window";`; em português: `"Arquivo"`, `"Enviar arquivos…"`, `"Enviar pasta…"`, `"Fechar janela"`.

`apps/macos/macos/tool/configure_project.rb` (aprovado pelo teste do Step 2 sobre o projeto renderizado do template):

```ruby
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Configures macos/Runner.xcodeproj for SFM: native sources, localized strings and pt-BR.
# The bundle id and product name live in Runner/Configs/AppInfo.xcconfig.
# Safe to run any number of times. Usage: ruby tool/configure_project.rb [path/to/Runner.xcodeproj]
require 'xcodeproj'

SOURCES = %w[NativeBridge.swift DropWindow.swift AppMenu.swift SystemAccess.swift].freeze
STRINGS = %w[Localizable.strings InfoPlist.strings].freeze

project_path = ARGV[0] || File.expand_path('../Runner.xcodeproj', __dir__)
project = Xcodeproj::Project.open(project_path)
runner = project.targets.find { |t| t.name == 'Runner' } || abort('no Runner target')
tests = project.targets.find { |t| t.name == 'RunnerTests' }
group = project.main_group['Runner'] || abort('no Runner group')

project.root_object.known_regions = (project.root_object.known_regions + ['pt-BR']).uniq

SOURCES.each do |name|
  ref = group.files.find { |f| f.path == name } || group.new_reference(name)
  runner.source_build_phase.add_file_reference(ref, true)
end

STRINGS.each do |name|
  variant = group.children.find { |c| c.isa == 'PBXVariantGroup' && c.name == name } ||
            group.new_variant_group(name)
  %w[en pt-BR].each do |region|
    path = "#{region}.lproj/#{name}"
    next if variant.files.any? { |f| f.path == path }
    ref = variant.new_reference(path)
    ref.name = region
    ref.last_known_file_type = 'text.plist.strings'
  end
  runner.resources_build_phase.add_file_reference(variant, true)
end

tests&.build_configurations&.each do |config|
  config.build_settings['PRODUCT_BUNDLE_IDENTIFIER'] = 'com.syvoray.sfm.RunnerTests'
end

project.save
puts "configured #{project_path}"
```

Run: `ruby apps/macos/macos/tool/configure_project.rb`
Expected: `configured .../apps/macos/macos/Runner.xcodeproj`.

`lib/macos_platform_services.dart` com a classe da interface e `lib/main.dart` com `runSfm(MacosPlatformServices())`.

Em `apps/tool/native-tests.sh`, antes da última linha, duas suítes: `ruby "$apps/macos/macos/tool/configure_project_test.rb"` sob a mesma condição da suíte de iOS da Task 8, e `bash "$apps/macos/macos/tool/test-native.sh"` sob a condição da Task 9 (`SKIP: macOS native code (macOS with swiftc)`). No `Makefile`: `macos` em `APPS_P10` e

```make
.PHONY: apps-build-macos

apps-build-macos:
	cd apps/macos && flutter build macos --release
```

- [ ] **Step 6: Run tests to verify they pass**

Run: `make apps-native-test && (cd apps/macos && flutter test)`
Expected: no macOS, os dois `PASS` dos arnêses Swift, `2 runs, 14 assertions, 0 failures`, `native tests: 4 suite(s) ran`; os 6 testes Dart passam.

Run (Mac com Xcode, ou o job `macos` da Task 15): `make apps-build-macos`
Expected: `Built build/macos/Build/Products/Release/SFM.app`.

- [ ] **Step 7: Commit**

```bash
git add apps/macos apps/pubspec.yaml apps/pubspec.lock apps/tool/native-tests.sh Makefile
git commit -s -m "feat(macos): create the macOS app with window drops, File menu, sandbox network and microphone"
```

---

### Task 11: Windows

**Files:**
- Create (por `flutter create`, depois editados): `apps/windows/pubspec.yaml`, `analysis_options.yaml`, `README.md`, `lib/main.dart`, `apps/windows/windows/` inteiro
- Create: `apps/windows/lib/windows_platform_services.dart`, `apps/windows/windows/runner/dropped_files.cpp`, `dropped_files.h`, `window_placement.cpp`, `window_placement.h`, `shell_reveal.cpp`, `shell_reveal.h`, `apps/windows/windows/test/CMakeLists.txt`, `apps/windows/windows/test/runner_tests.cpp`
- Modify: `apps/windows/windows/CMakeLists.txt`, `runner/CMakeLists.txt`, `runner/main.cpp`, `runner/flutter_window.h`, `runner/flutter_window.cpp`, `runner/Runner.rc`, `apps/shared/sfm_platform/lib/src/local_notifier.dart` (constante exportada), `apps/pubspec.yaml`, `apps/tool/native-tests.sh`, `Makefile`
- Test: `apps/windows/test/windows_platform_services_test.dart`, `apps/windows/test/native_config_test.dart`, `apps/windows/windows/test/runner_tests.cpp`

**Interfaces:**
- Consumes: `DesktopPlatformServices`, `DesktopComponents`, `fakeDesktopComponents` (Task 6); o protocolo do canal (Task 4); `Utf8FromUtf16` do `runner/utils.h` do template.
- Produces:
  ```dart
  class WindowsPlatformServices extends DesktopPlatformServices {
    WindowsPlatformServices({DesktopComponents? components}); // SfmPlatform.windows, components ?? DesktopComponents.live(SfmPlatform.windows)
  }
  // local_notifier.dart: the GUID PluginNotificationBackend passes to WindowsInitializationSettings.
  const windowsToastActivatorClsid = '378F1DF2-FB40-4F27-8204-87D7EEA9245B';
  ```
  ```cpp
  // dropped_files.h
  /// The UTF-8 paths carried by a WM_DROPFILES message; releases |drop|.
  std::vector<std::string> DroppedFilePaths(HDROP drop);
  // window_placement.h
  constexpr wchar_t kWindowPlacementKey[] = L"Software\\Syvoray\\SFM";
  void SaveWindowPlacement(HWND window, const wchar_t* key = kWindowPlacementKey);
  /// Moves and sizes the still hidden |window|; true when it must be shown maximized.
  bool RestoreWindowPlacement(HWND window, const wchar_t* key = kWindowPlacementKey);
  // shell_reveal.h
  std::wstring Utf16FromUtf8(const std::string& utf8);
  /// Opens Explorer with the file selected; false when the path does not exist.
  bool RevealInExplorer(const std::wstring& path);
  ```
  - Lado nativo do canal: `reveal` (Dart → nativo) e `filesDropped` (nativo → Dart).

- [ ] **Step 1: Criar o projeto**

```bash
cd apps
flutter create --platforms=windows --org com.syvoray --project-name sfm_windows --empty --no-pub windows
```

`pubspec.yaml`, `analysis_options.yaml` (com `windows/**` excluído) e `README.md` como os do iOS, com `name: sfm_windows`, `description: SFM for Windows.`, `video_player_win: 3.3.2` em `dependencies` (o video_player do P08 não tem implementação para Windows; esta, BSD-3-Clause sobre o Media Foundation do sistema, registra-se sozinha por ser dependência direta do app, e a prévia de vídeo do P08 passa a tocar), `msix: 3.18.0` em `dev_dependencies`, e:

```yaml
msix_config:
  display_name: SFM
  publisher_display_name: Syvoray File Master Authors
  identity_name: com.syvoray.sfm
  logo_path: windows/runner/resources/app_icon.ico
  capabilities: internetClient,privateNetworkClientServer,microphone
  languages: en-us,pt-br
  toast_activator:
    clsid: 378F1DF2-FB40-4F27-8204-87D7EEA9245B
    arguments: "-ToastActivated"
    display_name: SFM
  build_windows: false
  sign_msix: false
  install_certificate: false
```

`privateNetworkClientServer` é o que deixa o app empacotado falar com um servidor da rede local. Acrescente `- windows` ao `workspace:`, rode `cd apps && flutter pub get`, e exporte `windowsToastActivatorClsid` de `local_notifier.dart` (o `PluginNotificationBackend` passa a usar a constante).

- [ ] **Step 2: Write the failing tests**

`apps/windows/test/windows_platform_services_test.dart`: o de macOS (Task 10) com `WindowsPlatformServices`, `SfmPlatform.windows` e o nome `Windows takes drops and folders and reveals in Explorer`.

`apps/windows/test/native_config_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

void main() {
  test('the executable is sfm.exe and the product SFM', () {
    expect(File('windows/CMakeLists.txt').readAsStringSync(), contains('set(BINARY_NAME "sfm")'));
    final rc = File('windows/runner/Runner.rc').readAsStringSync();
    expect(rc, contains('VALUE "ProductName", "SFM"'));
    expect(rc, contains('VALUE "OriginalFilename", "sfm.exe"'));
  });

  test('the runner accepts dropped files and remembers its placement', () {
    final runner = File('windows/runner/CMakeLists.txt').readAsStringSync();
    for (final source in ['dropped_files.cpp', 'window_placement.cpp', 'shell_reveal.cpp']) {
      expect(runner, contains('"$source"'));
    }
    final window = File('windows/runner/flutter_window.cpp').readAsStringSync();
    expect(window, contains('DragAcceptFiles(GetHandle(), TRUE)'));
    expect(window, contains('case WM_DROPFILES:'));
    expect(window, contains('SaveWindowPlacement('));
    expect(File('windows/runner/main.cpp').readAsStringSync(), contains('RestoreWindowPlacement('));
  });

  test('the MSIX may reach the local network and the microphone and owns the toast activator', () {
    final pubspec = File('pubspec.yaml').readAsStringSync();
    expect(pubspec, contains('identity_name: com.syvoray.sfm'));
    expect(pubspec, contains('capabilities: internetClient,privateNetworkClientServer,microphone'));
    expect(pubspec, contains('clsid: $windowsToastActivatorClsid'));
  });

  test('videos play inside the app through video_player_win', () {
    expect(File('pubspec.yaml').readAsStringSync(), contains('video_player_win: 3.3.2'));
  });
}
```

`apps/windows/windows/test/runner_tests.cpp` (compilado por `windows/test/CMakeLists.txt`, que monta o executável `runner_tests` com este arquivo e `../runner/dropped_files.cpp`, `../runner/utils.cpp`, `../runner/window_placement.cpp` e `../runner/shell_reveal.cpp`, define `NOMINMAX` e `UNICODE`, liga `shell32`, `ole32` e `advapi32`, e registra o teste com `enable_testing()` e `add_test(NAME runner_tests COMMAND runner_tests)`):

```cpp
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
//
// Tests for the runner helpers. Built and run by apps/tool/native-tests.sh on Windows.

#include <windows.h>

#include <shlobj.h>

#include <cstdio>
#include <string>
#include <vector>

#include "../runner/dropped_files.h"
#include "../runner/shell_reveal.h"
#include "../runner/window_placement.h"

static int failures = 0;
#define EXPECT(cond)                                                    \
  do {                                                                  \
    if (!(cond)) {                                                      \
      std::printf("FAIL line %d: %s\n", __LINE__, #cond);               \
      ++failures;                                                       \
    }                                                                   \
  } while (0)

// A WM_DROPFILES payload as Explorer builds it: DROPFILES, then wide paths, then an empty one.
static HDROP MakeDrop(const std::vector<std::wstring>& paths) {
  size_t chars = 1;
  for (const auto& path : paths) chars += path.size() + 1;
  HGLOBAL memory = ::GlobalAlloc(GHND, sizeof(DROPFILES) + chars * sizeof(wchar_t));
  auto* drop = static_cast<DROPFILES*>(::GlobalLock(memory));
  drop->pFiles = sizeof(DROPFILES);
  drop->fWide = TRUE;
  auto* cursor = reinterpret_cast<wchar_t*>(reinterpret_cast<BYTE*>(drop) + sizeof(DROPFILES));
  for (const auto& path : paths) {
    for (wchar_t c : path) *cursor++ = c;
    *cursor++ = L'\0';
  }
  *cursor = L'\0';
  ::GlobalUnlock(memory);
  return static_cast<HDROP>(memory);
}

static HWND HiddenWindow() {
  return ::CreateWindowExW(0, L"STATIC", L"sfm-test", WS_OVERLAPPEDWINDOW, 100, 100, 800, 600,
                           nullptr, nullptr, ::GetModuleHandleW(nullptr), nullptr);
}

static void TestDroppedPathsAreUtf8() {
  auto paths = DroppedFilePaths(MakeDrop({L"C:\\Docs\\Relat\u00f3rio final.pdf", L"C:\\Docs\\Fotos"}));
  EXPECT(paths.size() == 2);
  EXPECT(paths[0] == "C:\\Docs\\Relat\xc3\xb3rio final.pdf");
  EXPECT(paths[1] == "C:\\Docs\\Fotos");
}

static void TestPlacementRoundTrip() {
  const std::wstring key = L"Software\\Syvoray\\SFM-test-" + std::to_wstring(::GetCurrentProcessId());
  HWND first = HiddenWindow();
  ::SetWindowPos(first, nullptr, 120, 140, 1024, 700, SWP_NOZORDER | SWP_NOACTIVATE);
  SaveWindowPlacement(first, key.c_str());
  HWND second = HiddenWindow();
  EXPECT(!RestoreWindowPlacement(second, key.c_str()));  // not maximized
  RECT rect;
  ::GetWindowRect(second, &rect);
  EXPECT(rect.right - rect.left == 1024 && rect.bottom - rect.top == 700);
  EXPECT(!::IsWindowVisible(second));  // stays hidden until Flutter's first frame
  ::DestroyWindow(first);
  ::DestroyWindow(second);
  ::RegDeleteTreeW(HKEY_CURRENT_USER, key.c_str());
}

static void TestTinyOrMissingPlacementIsIgnored() {
  const std::wstring key = L"Software\\Syvoray\\SFM-test-tiny-" + std::to_wstring(::GetCurrentProcessId());
  HWND window = HiddenWindow();
  EXPECT(!RestoreWindowPlacement(window, key.c_str()));  // nothing stored
  ::SetWindowPos(window, nullptr, 0, 0, 100, 80, SWP_NOZORDER | SWP_NOACTIVATE);
  SaveWindowPlacement(window, key.c_str());
  ::SetWindowPos(window, nullptr, 0, 0, 900, 600, SWP_NOZORDER | SWP_NOACTIVATE);
  RestoreWindowPlacement(window, key.c_str());
  RECT rect;
  ::GetWindowRect(window, &rect);
  EXPECT(rect.right - rect.left == 900);  // a 100x80 placement is refused
  ::DestroyWindow(window);
  ::RegDeleteTreeW(HKEY_CURRENT_USER, key.c_str());
}

static void TestRevealRefusesMissingFile() {
  EXPECT(!RevealInExplorer(L"C:\\nonexistent-sfm\\x.pdf"));
  EXPECT(Utf16FromUtf8("Relat\xc3\xb3rio") == L"Relat\u00f3rio");
}

int main() {
  ::CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
  TestDroppedPathsAreUtf8();
  TestPlacementRoundTrip();
  TestTinyOrMissingPlacementIsIgnored();
  TestRevealRefusesMissingFile();
  ::CoUninitialize();
  if (failures > 0) {
    std::printf("FAILED: %d expectation(s)\n", failures);
    return 1;
  }
  std::printf("PASS\n");
  return 0;
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `cd apps/windows && flutter test`
Expected: FAIL de compilação (`WindowsPlatformServices` e `windowsToastActivatorClsid` não existem).

- [ ] **Step 4: Implement the runner pieces**

- `windows/CMakeLists.txt`: `set(BINARY_NAME "sfm")`.
- `runner/Runner.rc`: `CompanyName` `Syvoray File Master Authors`, `FileDescription` `SFM`, `InternalName` `sfm`, `LegalCopyright` `Copyright (C) 2026 The Syvoray File Master Authors. Apache-2.0.`, `OriginalFilename` `sfm.exe`, `ProductName` `SFM`.
- `runner/CMakeLists.txt`: os três `.cpp` novos na lista de `add_executable`.
- `dropped_files.cpp`: `DragQueryFileW(drop, 0xFFFFFFFF, nullptr, 0)` dá o total; para cada índice, o tamanho, depois o texto, convertido com `Utf8FromUtf16`; caminho vazio é pulado; `DragFinish(drop)` no fim.
- `window_placement.cpp`: `SaveWindowPlacement` grava a `WINDOWPLACEMENT` inteira como `REG_BINARY` no valor `WindowPlacement` da chave; `RestoreWindowPlacement` lê com `RegGetValueW(..., RRF_RT_REG_BINARY, ...)`, recusa tamanho de dados diferente de `sizeof(WINDOWPLACEMENT)`, `length` diferente e área normal menor que 480 × 360, aplica com `showCmd = SW_HIDE` e `flags = 0` (o Windows traz para dentro da tela uma posição que caiu fora de todos os monitores) e devolve se o `showCmd` guardado era `SW_SHOWMAXIMIZED`.
- `shell_reveal.cpp`: `Utf16FromUtf8` com `MultiByteToWideChar(CP_UTF8, ...)`; `RevealInExplorer` com `ILCreateFromPathW` (nulo → `false`), `SHOpenFolderAndSelectItems(pidl, 0, nullptr, 0)` e `ILFree`.
- `flutter_window.h/.cpp`: membros `std::unique_ptr<flutter::MethodChannel<flutter::EncodableValue>> channel_` e `bool show_maximized_ = false`, com `void SetShowMaximized(bool value)`. Em `OnCreate`, depois de `RegisterPlugins`: cria o canal `com.syvoray.sfm/native` com `flutter::StandardMethodCodec::GetInstance()`; o handler responde `reveal` com `RevealInExplorer(Utf16FromUtf8(path))` e `NotImplemented` ao resto; chama `DragAcceptFiles(GetHandle(), TRUE)`; e o callback do primeiro quadro passa a chamar `::ShowWindow(GetHandle(), show_maximized_ ? SW_SHOWMAXIMIZED : SW_SHOWNORMAL)`. Em `MessageHandler`, depois de `HandleTopLevelWindowProc`: `case WM_DROPFILES:` converte com `DroppedFilePaths` e, se houver caminhos, chama `channel_->InvokeMethod("filesDropped", std::make_unique<flutter::EncodableValue>(flutter::EncodableMap{{flutter::EncodableValue("paths"), flutter::EncodableValue(lista)}}))` e devolve 0; `case WM_CLOSE:` chama `SaveWindowPlacement(hwnd)` e segue para o tratamento padrão.
- `runner/main.cpp`: título `L"SFM"`; logo depois de `window.Create(...)`, `window.SetShowMaximized(RestoreWindowPlacement(window.GetHandle()));`.
- `lib/windows_platform_services.dart` e `lib/main.dart` como nas outras plataformas.

Em `apps/tool/native-tests.sh`, antes da última linha:

```bash
case "$(uname -s)" in
  MINGW* | MSYS*)
    if command -v cmake >/dev/null; then
      build="$(mktemp -d)"
      cmake -S "$apps/windows/windows/test" -B "$build" >/dev/null
      cmake --build "$build" --config Release >/dev/null
      ctest --test-dir "$build" -C Release --output-on-failure
      ran=$((ran + 1))
    else
      skip "Windows runner helpers (cmake)"
    fi
    ;;
  *) skip "Windows runner helpers (Windows only)" ;;
esac
```

No `Makefile`: `windows` em `APPS_P10` e o alvo `apps-build-windows` (`cd apps/windows && flutter build windows --release`).

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd apps/windows && flutter test`
Expected: PASS, 6 testes.

Run (Windows com Visual Studio 2022 e CMake, ou o job `windows` da Task 15): `make apps-native-test && make apps-build-windows`
Expected: `PASS` de `runner_tests` no `ctest`; `build/windows/x64/runner/Release/sfm.exe` existe.

- [ ] **Step 6: Commit**

```bash
git add apps/windows apps/shared/sfm_platform apps/pubspec.yaml apps/pubspec.lock apps/tool/native-tests.sh Makefile
git commit -s -m "feat(windows): create the Windows app with file drops, Explorer reveal, saved window placement and video playback"
```

---

### Task 12: Linux

**Files:**
- Create (por `flutter create`, depois editados): `apps/linux/pubspec.yaml`, `analysis_options.yaml`, `README.md`, `lib/main.dart`, `apps/linux/linux/` inteiro
- Create: `apps/linux/lib/linux_platform_services.dart`, `apps/linux/linux/runner/dropped_uris.cc`, `dropped_uris.h`, `window_state.cc`, `window_state.h`, `apps/linux/linux/test/CMakeLists.txt`, `apps/linux/linux/test/native_tests.cc`, `apps/linux/linux/packaging/com.syvoray.sfm.desktop`, `com.syvoray.sfm.metainfo.xml`, `com.syvoray.sfm.png`
- Modify: `apps/linux/linux/CMakeLists.txt`, `runner/CMakeLists.txt`, `runner/my_application.cc`, `apps/pubspec.yaml`, `apps/tool/native-tests.sh`, `Makefile`
- Test: `apps/linux/test/linux_platform_services_test.dart`, `apps/linux/test/native_config_test.dart`, `apps/linux/linux/test/native_tests.cc`

**Interfaces:**
- Consumes: `DesktopPlatformServices`, `DesktopComponents`, `fakeDesktopComponents` (Task 6); o protocolo do canal (Task 4).
- Produces:
  ```dart
  class LinuxPlatformServices extends DesktopPlatformServices {
    LinuxPlatformServices({DesktopComponents? components}); // SfmPlatform.linux, components ?? DesktopComponents.live(SfmPlatform.linux)
  }
  ```
  ```cpp
  // dropped_uris.h
  typedef void (*SfmDropCallback)(gchar** paths, gpointer user_data);  // NULL-terminated, owned by the caller
  /// Local paths of the file:// URIs (a host other than empty or localhost is dropped); free with g_strfreev.
  gchar** sfm_paths_from_uris(gchar** uris);
  void sfm_accept_file_drops(GtkWidget* widget, SfmDropCallback callback, gpointer user_data);
  // window_state.h
  typedef struct { gint width; gint height; gint x; gint y; gboolean has_position; gboolean maximized; } SfmWindowState;
  gchar* sfm_window_state_path(void);  // <user config dir>/com.syvoray.sfm/window.ini
  /// FALSE, leaving |state| untouched, when the file is missing, unreadable or holds a size outside 480x360 .. 16384x16384.
  gboolean sfm_window_state_load(const gchar* path, SfmWindowState* state);
  gboolean sfm_window_state_save(const gchar* path, const SfmWindowState* state);
  /// Applies the saved state before the window is shown and saves it again on delete-event.
  void sfm_window_state_attach(GtkWindow* window);
  ```
  - Arquivos de empacotamento lidos pela Task 13: `com.syvoray.sfm.desktop`, `com.syvoray.sfm.metainfo.xml` e o ícone `com.syvoray.sfm.png` (512 × 512).

- [ ] **Step 1: Criar o projeto**

```bash
cd apps
flutter create --platforms=linux --org com.syvoray --project-name sfm_linux --empty --no-pub linux
```

`pubspec.yaml`, `analysis_options.yaml` (com `linux/**` excluído) e `README.md` como os do iOS, com `name: sfm_linux` e `description: SFM for Linux.`. Acrescente `- linux` ao `workspace:` e rode `cd apps && flutter pub get`.

- [ ] **Step 2: Write the failing tests**

`apps/linux/test/linux_platform_services_test.dart`: o de macOS (Task 10) com `LinuxPlatformServices`, `SfmPlatform.linux` e o nome `Linux takes drops and folders and reveals in the file manager`.

`apps/linux/test/native_config_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

Map<String, String> _desktopEntry(String path) => {
      for (final line in File(path).readAsLinesSync())
        if (line.contains('=') && !line.startsWith('#')) line.substring(0, line.indexOf('=')): line.substring(line.indexOf('=') + 1),
    };

void main() {
  test('the binary is sfm and the application id com.syvoray.sfm', () {
    final cmake = File('linux/CMakeLists.txt').readAsStringSync();
    expect(cmake, contains('set(BINARY_NAME "sfm")'));
    expect(cmake, contains('set(APPLICATION_ID "com.syvoray.sfm")'));
  });

  test('the runner accepts dropped files and remembers the window', () {
    final runner = File('linux/runner/CMakeLists.txt').readAsStringSync();
    expect(runner, contains('"dropped_uris.cc"'));
    expect(runner, contains('"window_state.cc"'));
    final app = File('linux/runner/my_application.cc').readAsStringSync();
    expect(app, contains('sfm_window_state_attach(window)'));
    expect(app, contains('sfm_accept_file_drops('));
    expect(app, contains('"com.syvoray.sfm/native"'));
  });

  test('the desktop entry launches sfm with the matching icon and window class', () {
    final entry = _desktopEntry('linux/packaging/com.syvoray.sfm.desktop');
    expect(entry['Name'], 'SFM');
    expect(entry['Exec'], 'sfm');
    expect(entry['Icon'], 'com.syvoray.sfm');
    expect(entry['StartupWMClass'], 'com.syvoray.sfm');
    expect(entry['Comment[pt_BR]'], isNotEmpty);
  });

  test('the AppStream metadata names the same application', () {
    final component = readXml('linux/packaging/com.syvoray.sfm.metainfo.xml').rootElement;
    expect(component.getElement('id')!.innerText, 'com.syvoray.sfm');
    expect(component.getElement('project_license')!.innerText, 'Apache-2.0');
    expect(component.getElement('launchable')!.innerText, 'com.syvoray.sfm.desktop');
  });
}
```

`apps/linux/linux/test/native_tests.cc` (compilado por `linux/test/CMakeLists.txt`: `cmake_minimum_required(VERSION 3.13)`, `project(sfm_native_tests LANGUAGES CXX)`, `pkg_check_modules(GTK REQUIRED IMPORTED_TARGET gtk+-3.0)`, executável `native_tests` com este arquivo, `../runner/dropped_uris.cc` e `../runner/window_state.cc`, `-Wall -Werror` e C++14 como o runner, ligado a `PkgConfig::GTK`, e `add_test(NAME native_tests COMMAND native_tests)`; nenhum teste abre janela, então não precisa de display):

```cpp
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
//
// Tests for the runner helpers that need no display. Run by apps/tool/native-tests.sh on Linux.

#include <glib/gstdio.h>

#include "../runner/dropped_uris.h"
#include "../runner/window_state.h"

static void test_paths_from_uris_keeps_local_files_only() {
  const gchar* uris[] = {"file:///home/ana/My%20Docs/a.pdf",
                         "https://example.org/x",
                         "file://localhost/tmp/b.txt",
                         "file://otherhost/tmp/c.txt",
                         "file:///tmp/pasta/",
                         nullptr};
  g_auto(GStrv) paths = sfm_paths_from_uris(const_cast<gchar**>(uris));
  g_assert_cmpuint(g_strv_length(paths), ==, 3);
  g_assert_cmpstr(paths[0], ==, "/home/ana/My Docs/a.pdf");
  g_assert_cmpstr(paths[1], ==, "/tmp/b.txt");
  g_assert_cmpstr(paths[2], ==, "/tmp/pasta/");
}

static void test_paths_from_uris_accepts_null() {
  g_auto(GStrv) paths = sfm_paths_from_uris(nullptr);
  g_assert_nonnull(paths);
  g_assert_cmpuint(g_strv_length(paths), ==, 0);
}

static void test_window_state_round_trip() {
  g_autofree gchar* dir = g_dir_make_tmp("sfm-window-XXXXXX", nullptr);
  g_autofree gchar* path = g_build_filename(dir, "nested", "window.ini", nullptr);
  SfmWindowState saved = {1024, 700, 40, 60, TRUE, TRUE};
  g_assert_true(sfm_window_state_save(path, &saved));
  SfmWindowState loaded = {};
  g_assert_true(sfm_window_state_load(path, &loaded));
  g_assert_cmpint(loaded.width, ==, 1024);
  g_assert_cmpint(loaded.height, ==, 700);
  g_assert_cmpint(loaded.x, ==, 40);
  g_assert_cmpint(loaded.y, ==, 60);
  g_assert_true(loaded.has_position);
  g_assert_true(loaded.maximized);
}

static void test_window_state_without_position() {
  g_autofree gchar* dir = g_dir_make_tmp("sfm-window-XXXXXX", nullptr);
  g_autofree gchar* path = g_build_filename(dir, "window.ini", nullptr);
  SfmWindowState saved = {900, 600, 0, 0, FALSE, FALSE};
  g_assert_true(sfm_window_state_save(path, &saved));
  SfmWindowState loaded = {};
  g_assert_true(sfm_window_state_load(path, &loaded));
  g_assert_false(loaded.has_position);
  g_assert_false(loaded.maximized);
}

static void test_window_state_rejects_missing_and_absurd() {
  g_autofree gchar* dir = g_dir_make_tmp("sfm-window-XXXXXX", nullptr);
  g_autofree gchar* path = g_build_filename(dir, "window.ini", nullptr);
  SfmWindowState state = {1, 2, 3, 4, TRUE, TRUE};
  g_assert_false(sfm_window_state_load(path, &state));
  g_assert_cmpint(state.width, ==, 1);  // untouched
  SfmWindowState tiny = {10, 10, 0, 0, FALSE, FALSE};
  g_assert_true(sfm_window_state_save(path, &tiny));
  g_assert_false(sfm_window_state_load(path, &state));
  SfmWindowState huge = {40000, 800, 0, 0, FALSE, FALSE};
  g_assert_true(sfm_window_state_save(path, &huge));
  g_assert_false(sfm_window_state_load(path, &state));
  g_assert_true(g_file_set_contents(path, "not an ini file", -1, nullptr));
  g_assert_false(sfm_window_state_load(path, &state));
}

static void test_window_state_path_is_under_the_app_id() {
  g_autofree gchar* path = sfm_window_state_path();
  g_assert_true(g_str_has_suffix(path, "/com.syvoray.sfm/window.ini"));
}

int main(int argc, char** argv) {
  g_test_init(&argc, &argv, nullptr);
  g_test_add_func("/drop/local-files-only", test_paths_from_uris_keeps_local_files_only);
  g_test_add_func("/drop/null", test_paths_from_uris_accepts_null);
  g_test_add_func("/window/round-trip", test_window_state_round_trip);
  g_test_add_func("/window/without-position", test_window_state_without_position);
  g_test_add_func("/window/rejects", test_window_state_rejects_missing_and_absurd);
  g_test_add_func("/window/path", test_window_state_path_is_under_the_app_id);
  return g_test_run();
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `cd apps/linux && flutter test`
Expected: FAIL de compilação (`LinuxPlatformServices` não existe).

- [ ] **Step 4: Implement the runner pieces and the packaging files**

- `linux/CMakeLists.txt`: `set(BINARY_NAME "sfm")` e `set(APPLICATION_ID "com.syvoray.sfm")`; `runner/CMakeLists.txt`: `"dropped_uris.cc"` e `"window_state.cc"` em `add_executable`.
- `dropped_uris.cc`: `sfm_paths_from_uris` usa `g_filename_from_uri` com o `hostname` de saída (só vazio ou `localhost`) e monta um `GPtrArray` terminado em `NULL`; `sfm_accept_file_drops` chama `gtk_drag_dest_set(widget, GTK_DEST_DEFAULT_ALL, nullptr, 0, GDK_ACTION_COPY)` e `gtk_drag_dest_add_uri_targets(widget)` e conecta `drag-data-received` (com `g_signal_connect_data` e um `GDestroyNotify` que libera o par callback e `user_data`) a uma função que lê `gtk_selection_data_get_uris`, chama o callback quando houver caminhos e termina com `gtk_drag_finish`.
- `window_state.cc`: `GKeyFile` no grupo `window` com `width`, `height`, `maximized` e, só se `has_position`, `x` e `y`; o diretório é criado com modo `0700`. A posição só é lida e aplicada numa sessão X11 (`G_OBJECT_TYPE_NAME(gdk_display_get_default())` igual a `GdkX11Display`): o Wayland não deixa o cliente escolher onde a janela fica. Em `delete-event` grava o estado; se a janela estiver maximizada, grava o tamanho anterior (o do arquivo, ou 1280 × 720) com `maximized` verdadeiro; devolve `FALSE` para a janela fechar.
- `my_application.cc`: título `SFM`; depois de `gtk_window_set_default_size`, `sfm_window_state_attach(window)`; depois de `fl_register_plugins`, o canal: `fl_plugin_registry_get_registrar_for_plugin(FL_PLUGIN_REGISTRY(view), "SfmNativePlugin")`, `fl_method_channel_new(fl_plugin_registrar_get_messenger(registrar), "com.syvoray.sfm/native", FL_METHOD_CODEC(codec))` com `fl_standard_method_codec_new()`, guardado num campo `FlMethodChannel* channel` de `_MyApplication` (liberado em `dispose` com `g_clear_object`); e `sfm_accept_file_drops(GTK_WIDGET(window), on_files_dropped, self)`, onde `on_files_dropped` monta `fl_value_new_map()` com a chave `paths` e uma lista de `fl_value_new_string` e chama `fl_method_channel_invoke_method(self->channel, "filesDropped", args, nullptr, nullptr, nullptr)`. O canal não trata chamadas vindas do Dart: no Linux, revelar é D-Bus pelo próprio Dart (Task 4).
- `packaging/com.syvoray.sfm.desktop`:

```
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
[Desktop Entry]
Type=Application
Name=SFM
GenericName=File manager
GenericName[pt_BR]=Gerenciador de arquivos
Comment=Self-hosted file manager that understands your files
Comment[pt_BR]=Gerenciador de arquivos auto-hospedado que entende seus arquivos
Exec=sfm
Icon=com.syvoray.sfm
Terminal=false
Categories=Utility;FileTools;
StartupWMClass=com.syvoray.sfm
```

- `packaging/com.syvoray.sfm.metainfo.xml`: declaração XML, cabeçalho SPDX em comentário, `<component type="desktop-application">` com `id` `com.syvoray.sfm`, `metadata_license` `CC0-1.0`, `project_license` `Apache-2.0`, `name` `SFM`, `summary` em inglês e em `xml:lang="pt-BR"` (os textos do `Comment` acima), uma `description` de um parágrafo em inglês, `launchable type="desktop-id"` `com.syvoray.sfm.desktop`, `url type="homepage"` `https://github.com/syvoray/sfm` (provisório, spec §21 item 7) e `content_rating type="oars-1.1"`.
- `packaging/com.syvoray.sfm.png`: cópia de `apps/macos/macos/Runner/Assets.xcassets/AppIcon.appiconset/app_icon_512.png` (ícone do template, até a identidade visual do P08 existir).
- `lib/linux_platform_services.dart` e `lib/main.dart` como nas outras plataformas.

Em `apps/tool/native-tests.sh`, antes da última linha: em `Linux`, com `cmake` e `pkg-config --exists gtk+-3.0`, `cmake -S "$apps/linux/linux/test" -B "$build"`, `cmake --build "$build"` e `ctest --test-dir "$build" --output-on-failure`; senão `SKIP: Linux runner helpers (cmake and libgtk-3-dev)`. No `Makefile`: `linux` em `APPS_P10` e `apps-build-linux` (`cd apps/linux && flutter build linux --release`).

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd apps/linux && flutter test`
Expected: PASS, 6 testes.

Run (Linux com `libgtk-3-dev`, `cmake`, `ninja-build`, `clang`, `libsecret-1-dev` e, para o audioplayers do P08, `libgstreamer1.0-dev` e `libgstreamer-plugins-base1.0-dev`, ou o job `linux` da Task 15): `make apps-native-test && make apps-build-linux && desktop-file-validate apps/linux/linux/packaging/com.syvoray.sfm.desktop && appstreamcli validate --no-net apps/linux/linux/packaging/com.syvoray.sfm.metainfo.xml`
Expected: `ctest` com `100% tests passed`; `build/linux/x64/release/bundle/sfm` existe; os dois validadores sem erro.

- [ ] **Step 6: Commit**

```bash
git add apps/linux apps/pubspec.yaml apps/pubspec.lock apps/tool/native-tests.sh Makefile
git commit -s -m "feat(linux): create the Linux app with file drops, saved window state and desktop metadata"
```

---

### Task 13: Versão, segredos de assinatura e empacotamento

Cada plataforma tem um único ponto de entrada, `apps/tool/package-<plataforma>.sh <versão> <pasta>`, que os workflows chamam (Tasks 15 e 16). A assinatura liga sozinha quando os segredos da plataforma existem; sem eles, o script gera o pacote sem assinatura, ou diz numa linha por que não há pacote.

| Plataforma | Com os segredos | Sem os segredos | O que exige conta de desenvolvedor |
|---|---|---|---|
| Android | `sfm-<v>-android.aab` e `.apk` assinados com a chave de upload | os mesmos arquivos, assinados com a chave de debug; a APK instala, a AAB não é aceita pelo Google Play | publicar no Google Play (conta Google Play Console) |
| iOS | `sfm-<v>-ios.ipa` para o App Store Connect (TestFlight e App Store) | nenhum pacote: o app é compilado sem assinatura e o script diz por quê | qualquer instalação em aparelho (Apple Developer Program) |
| macOS | `sfm-<v>-macos.dmg` assinado com Developer ID e, com a chave do notarizador, notarizado | o DMG com a assinatura ad hoc do build; o macOS pede ao usuário que libere o app nos Ajustes | Developer ID e notarização (Apple Developer Program) |
| Windows | `sfm-<v>-windows-x64.zip` e `sfm-<v>-windows-x64.msix` assinado | só o zip, que roda sem instalar; o script diz que não há MSIX | um certificado de assinatura de código confiável |
| Linux | `sfm_<v>_amd64.deb` e `sfm-<v>-x86_64.AppImage` | os mesmos; nenhum dos dois é assinado aqui | nenhuma |

Quem baixa confere os pacotes pelo `SHA256SUMS-apps.txt` que a Task 16 anexa à release.

**Files:**
- Create: `apps/tool/version.sh`, `apps/tool/signing-env.sh`, `apps/tool/package-android.sh`, `apps/tool/package-ios.sh`, `apps/tool/package-macos.sh`, `apps/tool/package-dmg.sh`, `apps/tool/package-windows.sh`, `apps/tool/package-linux.sh`, `apps/tool/package-deb.sh`, `apps/tool/package-appimage.sh`
- Create: `apps/ios/ios/ExportOptions.plist.tmpl`, `apps/ios/ios/tool/sign_project.rb`
- Modify: `apps/tool/native-tests.sh`, `Makefile`
- Test: `apps/tool/tests/version.test.sh`, `apps/tool/tests/signing-env.test.sh`, `apps/tool/tests/package-dmg.test.sh`, `apps/tool/tests/package-deb.test.sh`, `apps/tool/tests/package-appimage.test.sh`, `apps/ios/ios/tool/sign_project_test.rb`

**Interfaces:**
- Consumes: os projetos das Tasks 7 a 12; `configure_project.rb` do iOS (Tasks 8 e 9); os arquivos de `apps/linux/linux/packaging/` (Task 12); a leitura de `SFM_ANDROID_*` pelo Gradle (Task 7).
- Produces:
  - `version.sh <versão>` (aceita `1.2.3`, `v1.2.3`, `1.2.3-rc.1`): quatro linhas `name=<x.y.z>`, `code=<major×1000000 + minor×1000 + patch>`, `deb=<x.y.z ou x.y.z~pré>`, `msix=<x.y.z.0>`; sai com 2 e uma mensagem em stderr para outra forma ou para partes fora de 0..2000, 0..999, 0..999.
  - `signing-env.sh <android|ios|macos|windows>`: imprime linhas `export ...` para `eval`. `export SFM_SIGNED=0` (código 0) quando o segredo base64 que liga a assinatura está vazio; `export SFM_SIGNED=1` e os caminhos dos arquivos decodificados (modo 600, numa pasta 700 em `$RUNNER_TEMP/sfm-signing`) quando o segredo e todos os seus acompanhantes estão lá; código 2 e o nome da variável que falta, ou que não é base64. Nunca imprime um valor.
  - Segredos, por nome (o que cada um contém está em `docs/apps/distribution.md`, Task 16): Android `SFM_ANDROID_KEYSTORE_BASE64`, `SFM_ANDROID_KEYSTORE_PASSWORD`, `SFM_ANDROID_KEY_ALIAS`, `SFM_ANDROID_KEY_PASSWORD`; iOS `SFM_IOS_CERTIFICATE_P12_BASE64`, `SFM_IOS_CERTIFICATE_PASSWORD`, `SFM_IOS_PROFILE_BASE64`, `SFM_IOS_SHARE_PROFILE_BASE64`, `SFM_APPLE_TEAM_ID`; macOS `SFM_MACOS_CERTIFICATE_P12_BASE64`, `SFM_MACOS_CERTIFICATE_PASSWORD`, `SFM_MACOS_SIGN_IDENTITY` e, para notarizar, `SFM_APPLE_NOTARY_KEY_BASE64`, `SFM_APPLE_NOTARY_KEY_ID`, `SFM_APPLE_NOTARY_ISSUER_ID`; Windows `SFM_WINDOWS_CERTIFICATE_PFX_BASE64`, `SFM_WINDOWS_CERTIFICATE_PASSWORD`, `SFM_WINDOWS_PUBLISHER`.
  - `package-<android|ios|macos|windows|linux>.sh <versão> <pasta>`: os arquivos da tabela acima, com `<v>` igual à versão recebida (os workflows passam a tag sem o `v`).
  - `package-dmg.sh <SFM.app> <versão> <pasta>`, `package-deb.sh <bundle> <versão> <pasta>`, `package-appimage.sh <bundle> <versão> <pasta>`: imprimem o caminho do pacote criado.
  - `apps/ios/ios/tool/sign_project.rb <team id> <perfil do app> <perfil da extensão> [Runner.xcodeproj]`: assinatura manual de distribuição só na configuração `Release` do `Runner` e da `ShareExtension`.
  - Alvo `make apps-tool-test`: roda todo `apps/tool/tests/*.test.sh`.

- [ ] **Step 1: Write the failing tests**

`apps/tool/tests/version.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

script="$(cd "$(dirname "$0")/.." && pwd)/version.sh"
fail() { echo "FAIL: $1" >&2; exit 1; }

out="$(bash "$script" v1.2.3)"
[ "$out" = "$(printf 'name=1.2.3\ncode=1002003\ndeb=1.2.3\nmsix=1.2.3.0')" ] || fail "v1.2.3: $out"

out="$(bash "$script" 0.10.0-rc.1)"
[ "$out" = "$(printf 'name=0.10.0\ncode=10000\ndeb=0.10.0~rc.1\nmsix=0.10.0.0')" ] || fail "0.10.0-rc.1: $out"

for bad in 1.2 v1.2.3.4 abc 1.1000.0; do
  set +e
  err="$(bash "$script" "$bad" 2>&1 >/dev/null)"
  code=$?
  set -e
  [ "$code" -eq 2 ] || fail "$bad: expected exit 2, got $code"
  [ -n "$err" ] || fail "$bad: expected a message on stderr"
done
echo "PASS"
```

`apps/tool/tests/signing-env.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

script="$(cd "$(dirname "$0")/.." && pwd)/signing-env.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }
# Run with a clean environment so secrets of the calling shell never leak into the test.
run() { env -i PATH="$PATH" SFM_SIGNING_DIR="$tmp/keys" "$@" bash "$script" android; }

# Absent secrets: unsigned build, exit 0, one line saying why.
out="$(run 2>"$tmp/err")"
[ "$out" = "export SFM_SIGNED=0" ] || fail "absent: stdout = $out"
grep -q 'SFM_ANDROID_KEYSTORE_BASE64 not set' "$tmp/err" || fail "absent: stderr = $(cat "$tmp/err")"

# Complete secrets: the keystore is written with mode 600 and nothing secret is printed.
blob="$(printf 'not-a-real-keystore' | base64)"
out="$(run SFM_ANDROID_KEYSTORE_BASE64="$blob" SFM_ANDROID_KEYSTORE_PASSWORD=pw-store-123 \
  SFM_ANDROID_KEY_ALIAS=upload SFM_ANDROID_KEY_PASSWORD=pw-key-456 2>"$tmp/err")"
eval "$out"
[ "${SFM_SIGNED:-}" = 1 ] || fail "complete: SFM_SIGNED = ${SFM_SIGNED:-}"
[ "$(cat "$SFM_ANDROID_KEYSTORE_PATH")" = 'not-a-real-keystore' ] || fail "keystore content"
perm="$(ls -l "$SFM_ANDROID_KEYSTORE_PATH" | cut -c1-10)"
[ "$perm" = "-rw-------" ] || fail "keystore mode is $perm"
for secret in "$blob" pw-store-123 pw-key-456 not-a-real-keystore; do
  if grep -qF -- "$secret" "$tmp/err" || grep -qF -- "$secret" <<<"$out"; then fail "output leaks $secret"; fi
done

# Incomplete secrets: exit 2 naming the missing variable.
set +e
run SFM_ANDROID_KEYSTORE_BASE64="$blob" SFM_ANDROID_KEYSTORE_PASSWORD=x SFM_ANDROID_KEY_PASSWORD=y >/dev/null 2>"$tmp/err"
code=$?
set -e
[ "$code" -eq 2 ] || fail "incomplete: exit $code"
grep -qx 'signing: SFM_ANDROID_KEY_ALIAS is required when SFM_ANDROID_KEYSTORE_BASE64 is set' "$tmp/err" \
  || fail "incomplete: stderr = $(cat "$tmp/err")"

# Garbage instead of base64: exit 2.
set +e
run SFM_ANDROID_KEYSTORE_BASE64='%%%' SFM_ANDROID_KEYSTORE_PASSWORD=x SFM_ANDROID_KEY_ALIAS=a \
  SFM_ANDROID_KEY_PASSWORD=y >/dev/null 2>"$tmp/err"
code=$?
set -e
[ "$code" -eq 2 ] || fail "garbage: exit $code"
grep -q 'SFM_ANDROID_KEYSTORE_BASE64 is not valid base64' "$tmp/err" || fail "garbage: stderr = $(cat "$tmp/err")"

echo "PASS"
```

`apps/tool/tests/package-dmg.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

if ! command -v hdiutil >/dev/null; then echo "SKIP: hdiutil not available (macOS only)"; exit 0; fi
script="$(cd "$(dirname "$0")/.." && pwd)/package-dmg.sh"
tmp="$(mktemp -d)"
mnt="$tmp/mnt"
cleanup() { hdiutil detach -quiet "$mnt" >/dev/null 2>&1 || true; rm -rf "$tmp"; }
trap cleanup EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

app="$tmp/build/SFM.app"
mkdir -p "$app/Contents/MacOS"
printf '#!/bin/sh\necho sfm\n' >"$app/Contents/MacOS/SFM"
chmod +x "$app/Contents/MacOS/SFM"
printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict><key>CFBundleExecutable</key><string>SFM</string></dict></plist>\n' >"$app/Contents/Info.plist"

out="$(env -u SFM_SIGNED bash "$script" "$app" 1.2.3 "$tmp/dist" 2>"$tmp/err")" || fail "exit $?: $(cat "$tmp/err")"
[ "$out" = "$tmp/dist/sfm-1.2.3-macos.dmg" ] || fail "printed $out"
[ -f "$out" ] || fail "no dmg"
grep -q 'not signed with Developer ID' "$tmp/err" || fail "missing unsigned notice: $(cat "$tmp/err")"

mkdir -p "$mnt"
hdiutil attach -quiet -nobrowse -readonly -mountpoint "$mnt" "$out"
[ -x "$mnt/SFM.app/Contents/MacOS/SFM" ] || fail "SFM.app missing from the image"
[ "$(readlink "$mnt/Applications")" = /Applications ] || fail "Applications link missing"
echo "PASS"
```

`apps/tool/tests/package-deb.test.sh` (`dpkg-deb` só existe em Debian e Ubuntu; no Mac ele se declara pulado):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

if ! command -v dpkg-deb >/dev/null; then echo "SKIP: dpkg-deb not available (Debian or Ubuntu only)"; exit 0; fi
script="$(cd "$(dirname "$0")/.." && pwd)/package-deb.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

bundle="$tmp/bundle"
mkdir -p "$bundle/lib" "$bundle/data/flutter_assets"
printf '#!/bin/sh\necho sfm\n' >"$bundle/sfm"
chmod +x "$bundle/sfm"
printf 'stub' >"$bundle/lib/libapp.so"
printf '{}' >"$bundle/data/flutter_assets/AssetManifest.json"

out="$(bash "$script" "$bundle" v1.2.3-rc.1 "$tmp/dist")" || fail "exit $?"
[ "$out" = "$tmp/dist/sfm_1.2.3~rc.1_amd64.deb" ] || fail "printed $out"
[ "$(dpkg-deb --field "$out" Package)" = sfm ] || fail "Package field"
[ "$(dpkg-deb --field "$out" Version)" = '1.2.3~rc.1' ] || fail "Version field"
[ "$(dpkg-deb --field "$out" Architecture)" = amd64 ] || fail "Architecture field"
dpkg-deb --field "$out" Depends | grep -qF 'libgtk-3-0t64 | libgtk-3-0' || fail "Depends field"
# audioplayers (P08) links GStreamer; record (P09) runs parecord, pactl and ffmpeg for voice notes.
dpkg-deb --field "$out" Depends | grep -qF 'libgstreamer-plugins-base1.0-0' || fail "Depends must name GStreamer"
[ "$(dpkg-deb --field "$out" Recommends)" = 'gstreamer1.0-plugins-good, pulseaudio-utils, ffmpeg' ] || fail "Recommends field"

contents="$(dpkg-deb --contents "$out")"
for path in ./usr/lib/sfm/sfm ./usr/lib/sfm/lib/libapp.so ./usr/lib/sfm/data/flutter_assets/AssetManifest.json \
  ./usr/share/applications/com.syvoray.sfm.desktop ./usr/share/icons/hicolor/512x512/apps/com.syvoray.sfm.png \
  ./usr/share/metainfo/com.syvoray.sfm.metainfo.xml ./usr/share/doc/sfm/copyright; do
  grep -q " $path\$" <<<"$contents" || fail "missing $path"
done
grep -q ' ./usr/bin/sfm -> ../lib/sfm/sfm$' <<<"$contents" || fail "usr/bin/sfm must link to ../lib/sfm/sfm"
grep -q '^-rwxr-xr-x root/root .* ./usr/lib/sfm/sfm$' <<<"$contents" || fail "sfm must be executable and owned by root"
if grep -v ' root/root ' <<<"$contents" | grep -q .; then fail "every entry must be owned by root"; fi
echo "PASS"
```

`apps/tool/tests/package-appimage.test.sh` (só em Linux x86_64; baixa as duas ferramentas na primeira vez):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

if [ "$(uname -s)-$(uname -m)" != Linux-x86_64 ]; then echo "SKIP: AppImage packaging runs on Linux x86_64 only"; exit 0; fi
script="$(cd "$(dirname "$0")/.." && pwd)/package-appimage.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

bundle="$tmp/bundle"
mkdir -p "$bundle/lib"
printf '#!/bin/sh\necho "sfm $*"\n' >"$bundle/sfm"
chmod +x "$bundle/sfm"
printf 'stub' >"$bundle/lib/libapp.so"

out="$(bash "$script" "$bundle" 1.2.3 "$tmp/dist")" || fail "exit $?"
[ "$out" = "$tmp/dist/sfm-1.2.3-x86_64.AppImage" ] || fail "printed $out"
[ -x "$out" ] || fail "the AppImage must be executable"

(cd "$tmp" && "$out" --appimage-extract >/dev/null)
root="$tmp/squashfs-root"
for path in AppRun com.syvoray.sfm.desktop com.syvoray.sfm.png usr/lib/sfm/sfm usr/lib/sfm/lib/libapp.so \
  usr/share/metainfo/com.syvoray.sfm.metainfo.xml; do
  [ -e "$root/$path" ] || fail "missing $path"
done
[ "$("$root/AppRun" --version)" = "sfm --version" ] || fail "AppRun must start usr/lib/sfm/sfm with the arguments"

# A tampered cached tool is refused instead of used.
cache="${SFM_TOOL_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/sfm-tools}"
cp "$cache/runtime-x86_64" "$tmp/runtime.bak"
printf 'x' >>"$cache/runtime-x86_64"
set +e
err="$(bash "$script" "$bundle" 1.2.3 "$tmp/dist2" 2>&1 >/dev/null)"
code=$?
set -e
cp "$tmp/runtime.bak" "$cache/runtime-x86_64"
[ "$code" -eq 2 ] || fail "a tampered runtime must stop the build, got exit $code"
grep -q 'runtime-x86_64 changed upstream' <<<"$err" || fail "message: $err"
echo "PASS"
```

`apps/ios/ios/tool/sign_project_test.rb`:

```ruby
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Usage: ruby ios/tool/sign_project_test.rb
require 'fileutils'
require 'minitest/autorun'
require 'tmpdir'
require 'xcodeproj'

class SignProjectTest < Minitest::Test
  CONFIGURE = File.expand_path('configure_project.rb', __dir__)
  SCRIPT = File.expand_path('sign_project.rb', __dir__)
  SOURCE = File.expand_path('../Runner.xcodeproj', __dir__)

  def test_release_of_both_targets_gets_manual_distribution_signing
    Dir.mktmpdir do |dir|
      copy = File.join(dir, 'Runner.xcodeproj')
      FileUtils.cp_r(SOURCE, copy)
      assert system('ruby', CONFIGURE, copy, out: File::NULL)
      assert system('ruby', SCRIPT, 'ABCDE12345', 'SFM App Store', 'SFM Share App Store', copy, out: File::NULL)
      project = Xcodeproj::Project.open(copy)
      { 'Runner' => 'SFM App Store', 'ShareExtension' => 'SFM Share App Store' }.each do |name, profile|
        target = project.targets.find { |t| t.name == name }
        release = target.build_configurations.find { |c| c.name == 'Release' }.build_settings
        assert_equal 'Manual', release['CODE_SIGN_STYLE'], name
        assert_equal 'ABCDE12345', release['DEVELOPMENT_TEAM'], name
        assert_equal profile, release['PROVISIONING_PROFILE_SPECIFIER'], name
        debug = target.build_configurations.find { |c| c.name == 'Debug' }.build_settings
        assert_nil debug['PROVISIONING_PROFILE_SPECIFIER'], "#{name} Debug stays unsigned"
      end
    end
  end

  def test_missing_arguments_abort
    refute system('ruby', SCRIPT, 'ABCDE12345', out: File::NULL, err: File::NULL)
  end
end
```

No `Makefile`:

```make
.PHONY: apps-tool-test

apps-tool-test:
	@for t in apps/tool/tests/*.test.sh; do echo "== $$t"; bash "$$t" || exit 1; done
```

Em `apps/tool/native-tests.sh`, na condição da suíte de iOS da Task 8, acrescente `ruby "$apps/ios/ios/tool/sign_project_test.rb"` e conte a suíte.

- [ ] **Step 2: Run tests to verify they fail**

Run: `make apps-tool-test`
Expected: no macOS, `check-pub-licenses` passa, `package-appimage` e `package-deb` se declaram pulados (`SKIP:`) e `package-dmg` falha com `FAIL: exit 127: bash: .../apps/tool/package-dmg.sh: No such file or directory`.

Run: `ruby apps/ios/ios/tool/sign_project_test.rb`
Expected: FAIL em `test_release_of_both_targets_gets_manual_distribution_signing` (`sign_project.rb` não existe); o teste de argumentos faltando passa mesmo assim, porque o `ruby` também sai com erro sem o script.

- [ ] **Step 3: Implement the version and signing helpers**

`apps/tool/version.sh` (aprovado pelo teste no Bash 3.2 do macOS):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Turns a release version (1.2.3, v1.2.3 or v1.2.3-rc.1) into the numbers each package needs.
# Usage: version.sh <version>
# Prints four lines: name=<x.y.z> code=<n> deb=<debian version> msix=<x.y.z.0>
# code is major*1000000 + minor*1000 + patch (Android versionCode, Apple build number).
set -euo pipefail

raw="${1:?usage: version.sh <version>}"
v="${raw#v}"
core="${v%%-*}"
pre=""
if [ "$core" != "$v" ]; then pre="${v#*-}"; fi

if ! [[ "$core" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
  echo "not a version: $raw" >&2
  exit 2
fi
major="${BASH_REMATCH[1]}"
minor="${BASH_REMATCH[2]}"
patch="${BASH_REMATCH[3]}"
if [ "$major" -gt 2000 ] || [ "$minor" -gt 999 ] || [ "$patch" -gt 999 ]; then
  echo "version out of range: $raw" >&2
  exit 2
fi

echo "name=$core"
echo "code=$((major * 1000000 + minor * 1000 + patch))"
if [ -n "$pre" ]; then echo "deb=$core~$pre"; else echo "deb=$core"; fi
echo "msix=$core.0"
```

`apps/tool/signing-env.sh` (aprovado pelo teste; nenhuma saída contém um valor):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Turns the signing secrets of one platform into files and prints the shell lines that
# point the packaging scripts at them. Values never reach stdout or stderr.
# Usage: eval "$(bash apps/tool/signing-env.sh <android|ios|macos|windows>)"
# Prints "export SFM_SIGNED=1" and the file paths when the platform's secrets are set,
# "export SFM_SIGNED=0" when they are absent, and exits 2 when they are incomplete.
set -euo pipefail

platform="${1:?usage: signing-env.sh <android|ios|macos|windows>}"
dir="${SFM_SIGNING_DIR:-${RUNNER_TEMP:-${TMPDIR:-/tmp}}/sfm-signing}"

# What each platform needs: the base64 secret that switches signing on, the companion
# variables, and the files to write as "<variable>:<file name>:<exported path variable>".
case "$platform" in
  android)
    trigger=SFM_ANDROID_KEYSTORE_BASE64
    required="SFM_ANDROID_KEYSTORE_PASSWORD SFM_ANDROID_KEY_ALIAS SFM_ANDROID_KEY_PASSWORD"
    files="SFM_ANDROID_KEYSTORE_BASE64:upload.jks:SFM_ANDROID_KEYSTORE_PATH"
    ;;
  ios)
    trigger=SFM_IOS_CERTIFICATE_P12_BASE64
    required="SFM_IOS_CERTIFICATE_PASSWORD SFM_IOS_PROFILE_BASE64 SFM_IOS_SHARE_PROFILE_BASE64 SFM_APPLE_TEAM_ID"
    files="SFM_IOS_CERTIFICATE_P12_BASE64:ios.p12:SFM_IOS_CERTIFICATE_PATH SFM_IOS_PROFILE_BASE64:app.mobileprovision:SFM_IOS_PROFILE_PATH SFM_IOS_SHARE_PROFILE_BASE64:share.mobileprovision:SFM_IOS_SHARE_PROFILE_PATH"
    ;;
  macos)
    trigger=SFM_MACOS_CERTIFICATE_P12_BASE64
    required="SFM_MACOS_CERTIFICATE_PASSWORD SFM_MACOS_SIGN_IDENTITY"
    files="SFM_MACOS_CERTIFICATE_P12_BASE64:developer-id.p12:SFM_MACOS_CERTIFICATE_PATH"
    ;;
  windows)
    trigger=SFM_WINDOWS_CERTIFICATE_PFX_BASE64
    required="SFM_WINDOWS_CERTIFICATE_PASSWORD SFM_WINDOWS_PUBLISHER"
    files="SFM_WINDOWS_CERTIFICATE_PFX_BASE64:windows.pfx:SFM_WINDOWS_CERTIFICATE_PATH"
    ;;
  *)
    echo "signing: unknown platform $platform" >&2
    exit 2
    ;;
esac

value_of() { eval "printf '%s' \"\${$1:-}\""; }

if [ -z "$(value_of "$trigger")" ]; then
  echo "signing: $trigger not set; building $platform without a release signature" >&2
  echo "export SFM_SIGNED=0"
  exit 0
fi
for name in $required; do
  if [ -z "$(value_of "$name")" ]; then
    echo "signing: $name is required when $trigger is set" >&2
    exit 2
  fi
done

mkdir -p "$dir"
chmod 700 "$dir"
for spec in $files; do
  name="${spec%%:*}"
  rest="${spec#*:}"
  file="$dir/${rest%%:*}"
  export_name="${rest#*:}"
  if ! value_of "$name" | base64 --decode >"$file" 2>/dev/null; then
    rm -f "$file"
    echo "signing: $name is not valid base64" >&2
    exit 2
  fi
  chmod 600 "$file"
  echo "export $export_name='$file'"
done

# macOS notarization is optional on top of the Developer ID signature.
if [ "$platform" = macos ] && [ -n "${SFM_APPLE_NOTARY_KEY_BASE64:-}" ]; then
  for name in SFM_APPLE_NOTARY_KEY_ID SFM_APPLE_NOTARY_ISSUER_ID; do
    if [ -z "$(value_of "$name")" ]; then
      echo "signing: $name is required when SFM_APPLE_NOTARY_KEY_BASE64 is set" >&2
      exit 2
    fi
  done
  if ! printf '%s' "$SFM_APPLE_NOTARY_KEY_BASE64" | base64 --decode >"$dir/notary.p8" 2>/dev/null; then
    rm -f "$dir/notary.p8"
    echo "signing: SFM_APPLE_NOTARY_KEY_BASE64 is not valid base64" >&2
    exit 2
  fi
  chmod 600 "$dir/notary.p8"
  echo "export SFM_APPLE_NOTARY_KEY_PATH='$dir/notary.p8'"
fi

echo "signing: $platform release signature enabled" >&2
echo "export SFM_SIGNED=1"
```

- [ ] **Step 4: Implement the packagers**

`apps/tool/package-dmg.sh` (aprovado pelo teste com o `hdiutil` do macOS, sem assinatura):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Packs SFM.app into sfm-<version>-macos.dmg. Signs with Developer ID and notarizes only
# when the signing environment (signing-env.sh macos) says so; otherwise the app keeps the
# ad-hoc signature from the build. Usage: package-dmg.sh <SFM.app> <version> <out-dir>
set -euo pipefail

app="${1:?usage: package-dmg.sh <SFM.app> <version> <out-dir>}"
version="${2:?usage: package-dmg.sh <SFM.app> <version> <out-dir>}"
out="${3:?usage: package-dmg.sh <SFM.app> <version> <out-dir>}"
entitlements="${SFM_MACOS_ENTITLEMENTS:-$(cd "$(dirname "$0")/.." && pwd)/macos/macos/Runner/Release.entitlements}"

[ -d "$app" ] || { echo "package-dmg: no such app: $app" >&2; exit 2; }
mkdir -p "$out"
stage="$(mktemp -d)"
keychain=""
cleanup() {
  rm -rf "$stage"
  if [ -n "$keychain" ]; then security delete-keychain "$keychain" >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT

name="$(basename "$app")"
cp -R "$app" "$stage/$name"
ln -s /Applications "$stage/Applications"

if [ "${SFM_SIGNED:-0}" = 1 ]; then
  keychain="$stage/../sfm-signing-$$.keychain-db"
  security create-keychain -p "" "$keychain"
  security set-keychain-settings "$keychain"
  security unlock-keychain -p "" "$keychain"
  security import "$SFM_MACOS_CERTIFICATE_PATH" -k "$keychain" -P "$SFM_MACOS_CERTIFICATE_PASSWORD" -T /usr/bin/codesign
  security set-key-partition-list -S apple-tool:,apple: -s -k "" "$keychain" >/dev/null
  # The existing keychains are split into words on purpose: each is one argument.
  # shellcheck disable=SC2046
  security list-keychains -d user -s "$keychain" $(security list-keychains -d user | tr -d '"')
  # Nested code first, the app last; --deep is not used for signing.
  find "$stage/$name/Contents/Frameworks" -depth \( -name '*.framework' -o -name '*.dylib' \) -print0 2>/dev/null |
    while IFS= read -r -d '' nested; do
      codesign --force --timestamp --options runtime --sign "$SFM_MACOS_SIGN_IDENTITY" "$nested"
    done
  codesign --force --timestamp --options runtime --entitlements "$entitlements" \
    --sign "$SFM_MACOS_SIGN_IDENTITY" "$stage/$name"
else
  echo "package-dmg: not signed with Developer ID (SFM_SIGNED is not 1); macOS will ask the user to allow the app" >&2
fi

dmg="$out/sfm-$version-macos.dmg"
hdiutil create -quiet -volname "SFM $version" -srcfolder "$stage" -ov -format UDZO "$dmg"

if [ "${SFM_SIGNED:-0}" = 1 ]; then
  codesign --force --timestamp --sign "$SFM_MACOS_SIGN_IDENTITY" "$dmg"
  if [ -n "${SFM_APPLE_NOTARY_KEY_PATH:-}" ]; then
    xcrun notarytool submit "$dmg" --key "$SFM_APPLE_NOTARY_KEY_PATH" \
      --key-id "$SFM_APPLE_NOTARY_KEY_ID" --issuer "$SFM_APPLE_NOTARY_ISSUER_ID" --wait
    xcrun stapler staple "$dmg"
  else
    echo "package-dmg: signed but not notarized (SFM_APPLE_NOTARY_KEY_BASE64 not set)" >&2
  fi
fi
echo "$dmg"
```

`apps/tool/package-deb.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Packs the Linux bundle into sfm_<deb version>_amd64.deb. Debian packages are not signed here;
# the release lists the SHA-256 of every file. Usage: package-deb.sh <bundle-dir> <version> <out-dir>
set -euo pipefail

usage="usage: package-deb.sh <bundle-dir> <version> <out-dir>"
bundle="${1:?$usage}"
version="${2:?$usage}"
out="${3:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
packaging="${SFM_LINUX_PACKAGING:-$tool/../linux/linux/packaging}"
# Provisional until the project has a contact address (spec §21 item 7).
maintainer="${SFM_DEB_MAINTAINER:-The Syvoray File Master Authors <sfm@invalid>}"

[ -x "$bundle/sfm" ] || { echo "package-deb: no sfm executable in $bundle" >&2; exit 2; }
command -v dpkg-deb >/dev/null || { echo "package-deb: dpkg-deb not found (Debian or Ubuntu only)" >&2; exit 2; }
deb_version="$(bash "$tool/version.sh" "$version" | sed -n 's/^deb=//p')"

root="$(mktemp -d)"
trap 'rm -rf "$root"' EXIT
mkdir -p "$root/DEBIAN" "$root/usr/lib/sfm" "$root/usr/bin" "$root/usr/share/applications" \
  "$root/usr/share/icons/hicolor/512x512/apps" "$root/usr/share/metainfo" "$root/usr/share/doc/sfm"
cp -R "$bundle/." "$root/usr/lib/sfm/"
ln -s ../lib/sfm/sfm "$root/usr/bin/sfm"
cp "$packaging/com.syvoray.sfm.desktop" "$root/usr/share/applications/"
cp "$packaging/com.syvoray.sfm.png" "$root/usr/share/icons/hicolor/512x512/apps/"
cp "$packaging/com.syvoray.sfm.metainfo.xml" "$root/usr/share/metainfo/"
cat >"$root/usr/share/doc/sfm/copyright" <<'EOF'
Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/
Upstream-Name: SFM

Files: *
Copyright: 2026 The Syvoray File Master Authors
License: Apache-2.0
 On Debian systems the full text is in /usr/share/common-licenses/Apache-2.0.
EOF
cat >"$root/DEBIAN/control" <<EOF
Package: sfm
Version: $deb_version
Architecture: amd64
Maintainer: $maintainer
Installed-Size: $(du -sk "$root/usr" | cut -f1)
Depends: libgtk-3-0t64 | libgtk-3-0, libsecret-1-0, libgstreamer1.0-0, libgstreamer-plugins-base1.0-0, xdg-utils
Recommends: gstreamer1.0-plugins-good, pulseaudio-utils, ffmpeg
Section: utils
Priority: optional
Homepage: https://github.com/syvoray/sfm
Description: Self-hosted file manager that understands your files
 Desktop app for an SFM server: browse, send and receive files and folders.
 Audio previews play through GStreamer; voice notes record with parecord and
 pactl (pulseaudio-utils) and ffmpeg.
EOF
chmod -R u=rwX,go=rX "$root"

mkdir -p "$out"
deb="$out/sfm_${deb_version}_amd64.deb"
dpkg-deb --root-owner-group --build "$root" "$deb" >/dev/null
echo "$deb"
```

`apps/tool/package-appimage.sh` (os dois SHA-256 são os de "Fatos verificados"; o upstream só publica builds `continuous`, e a troca de um deles faz o build parar com a mensagem que diz o que fazer):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Packs the Linux bundle into sfm-<version>-x86_64.AppImage with appimagetool and the type 2
# runtime, both pinned by SHA-256. AppImages are not signed here; the release lists the SHA-256
# of every file. Usage: package-appimage.sh <bundle-dir> <version> <out-dir>
set -euo pipefail

usage="usage: package-appimage.sh <bundle-dir> <version> <out-dir>"
bundle="${1:?$usage}"
version="${2:?$usage}"
out="${3:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
packaging="${SFM_LINUX_PACKAGING:-$tool/../linux/linux/packaging}"
cache="${SFM_TOOL_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/sfm-tools}"

# Upstream publishes only rolling "continuous" builds. When one is replaced the check below
# fails: review the new build, then update the digest here.
APPIMAGETOOL_URL=https://github.com/AppImage/appimagetool/releases/download/continuous/appimagetool-x86_64.AppImage
APPIMAGETOOL_SHA256=e8c1169c4af66c3184d7ee110713d4be04befe671fa358e2c1591ee840553b03
RUNTIME_URL=https://github.com/AppImage/type2-runtime/releases/download/continuous/runtime-x86_64
RUNTIME_SHA256=617aa77314d57c8b8e4fae9c3f0b35af7b30d5529cb69e98f64f92510ed98a46

[ -x "$bundle/sfm" ] || { echo "package-appimage: no sfm executable in $bundle" >&2; exit 2; }
[ "$(uname -s)-$(uname -m)" = Linux-x86_64 ] || { echo "package-appimage: runs on Linux x86_64 only" >&2; exit 2; }

# fetch <url> <sha256> <name>: downloads once into the cache and checks the digest every time.
fetch() {
  local file="$cache/$3"
  mkdir -p "$cache"
  if [ ! -f "$file" ]; then
    curl -fsSL --retry 3 -o "$file.part" "$1"
    mv "$file.part" "$file"
  fi
  if [ "$(sha256sum "$file" | cut -d' ' -f1)" != "$2" ]; then
    rm -f "$file"
    echo "package-appimage: $3 changed upstream ($1); review the new build and update its SHA-256 in apps/tool/package-appimage.sh" >&2
    exit 2
  fi
  chmod +x "$file"
}
fetch "$APPIMAGETOOL_URL" "$APPIMAGETOOL_SHA256" appimagetool-x86_64.AppImage
fetch "$RUNTIME_URL" "$RUNTIME_SHA256" runtime-x86_64

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
appdir="$work/SFM.AppDir"
mkdir -p "$appdir/usr/lib/sfm" "$appdir/usr/share/applications" "$appdir/usr/share/metainfo" \
  "$appdir/usr/share/icons/hicolor/512x512/apps"
cp -R "$bundle/." "$appdir/usr/lib/sfm/"
cp "$packaging/com.syvoray.sfm.desktop" "$appdir/"
cp "$packaging/com.syvoray.sfm.desktop" "$appdir/usr/share/applications/"
cp "$packaging/com.syvoray.sfm.png" "$appdir/"
cp "$packaging/com.syvoray.sfm.png" "$appdir/usr/share/icons/hicolor/512x512/apps/"
cp "$packaging/com.syvoray.sfm.metainfo.xml" "$appdir/usr/share/metainfo/"
ln -s com.syvoray.sfm.png "$appdir/.DirIcon"
cat >"$appdir/AppRun" <<'EOF'
#!/bin/sh
here="$(dirname "$(readlink -f "$0")")"
exec "$here/usr/lib/sfm/sfm" "$@"
EOF
chmod +x "$appdir/AppRun"

mkdir -p "$out"
image="$out/sfm-$version-x86_64.AppImage"
# The metadata is validated in its own step (Task 12); APPIMAGE_EXTRACT_AND_RUN avoids FUSE.
ARCH=x86_64 APPIMAGE_EXTRACT_AND_RUN=1 "$cache/appimagetool-x86_64.AppImage" --no-appstream \
  --runtime-file "$cache/runtime-x86_64" "$appdir" "$image" >"$work/appimagetool.log" 2>&1 \
  || { cat "$work/appimagetool.log" >&2; exit 1; }
echo "$image"
```

`apps/tool/package-android.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Builds sfm-<version>-android.aab and sfm-<version>-android.apk. Signs with the upload key when
# signing-env.sh finds it; otherwise Gradle signs with the debug key, which Google Play refuses.
# Usage: package-android.sh <version> <out-dir>
set -euo pipefail

usage="usage: package-android.sh <version> <out-dir>"
version="${1:?$usage}"
out="${2:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
fields="$(bash "$tool/version.sh" "$version")"
field() { sed -n "s/^$1=//p" <<<"$fields"; }
eval "$(bash "$tool/signing-env.sh" android)"
mkdir -p "$out"
out="$(cd "$out" && pwd)"

cd "$tool/../android"
flutter build appbundle --release --build-name="$(field name)" --build-number="$(field code)"
flutter build apk --release --build-name="$(field name)" --build-number="$(field code)"
cp build/app/outputs/bundle/release/app-release.aab "$out/sfm-$version-android.aab"
cp build/app/outputs/flutter-apk/app-release.apk "$out/sfm-$version-android.apk"
if [ "$SFM_SIGNED" != 1 ]; then
  echo "package-android: signed with the debug key; Google Play does not accept this AAB" >&2
fi
```

`apps/tool/package-macos.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Builds SFM.app and packs it with package-dmg.sh. Usage: package-macos.sh <version> <out-dir>
set -euo pipefail

usage="usage: package-macos.sh <version> <out-dir>"
version="${1:?$usage}"
out="${2:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
fields="$(bash "$tool/version.sh" "$version")"
field() { sed -n "s/^$1=//p" <<<"$fields"; }
eval "$(bash "$tool/signing-env.sh" macos)"

(cd "$tool/../macos" && flutter build macos --release --build-name="$(field name)" --build-number="$(field code)")
bash "$tool/package-dmg.sh" "$tool/../macos/build/macos/Build/Products/Release/SFM.app" "$version" "$out"
```

`apps/tool/package-linux.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Builds the Linux bundle and packs it as a deb and an AppImage. Usage: package-linux.sh <version> <out-dir>
set -euo pipefail

usage="usage: package-linux.sh <version> <out-dir>"
version="${1:?$usage}"
out="${2:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
fields="$(bash "$tool/version.sh" "$version")"
field() { sed -n "s/^$1=//p" <<<"$fields"; }

(cd "$tool/../linux" && flutter build linux --release --build-name="$(field name)" --build-number="$(field code)")
bundle="$tool/../linux/build/linux/x64/release/bundle"
bash "$tool/package-deb.sh" "$bundle" "$version" "$out"
bash "$tool/package-appimage.sh" "$bundle" "$version" "$out"
```

`apps/tool/package-windows.sh` (roda no Git Bash do runner Windows; `pwsh` e `cygpath` vêm com ele):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Builds sfm-<version>-windows-x64.zip, which runs without installing, and, with a code signing
# certificate, sfm-<version>-windows-x64.msix. Windows installs only signed MSIX packages.
# Runs in Git Bash on Windows. Usage: package-windows.sh <version> <out-dir>
set -euo pipefail

usage="usage: package-windows.sh <version> <out-dir>"
version="${1:?$usage}"
out="${2:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
fields="$(bash "$tool/version.sh" "$version")"
field() { sed -n "s/^$1=//p" <<<"$fields"; }
eval "$(bash "$tool/signing-env.sh" windows)"
mkdir -p "$out"
out="$(cd "$out" && pwd)"

cd "$tool/../windows"
flutter build windows --release --build-name="$(field name)" --build-number="$(field code)"
zip="$out/sfm-$version-windows-x64.zip"
rm -f "$zip"
pwsh -NoProfile -Command "Compress-Archive -Path '$(cygpath -w "$PWD/build/windows/x64/runner/Release")\\*' -DestinationPath '$(cygpath -w "$zip")'"
if [ "$SFM_SIGNED" = 1 ]; then
  dart run msix:create --build-windows false --version "$(field msix)" \
    --certificate-path "$(cygpath -w "$SFM_WINDOWS_CERTIFICATE_PATH")" \
    --certificate-password "$SFM_WINDOWS_CERTIFICATE_PASSWORD" --publisher "$SFM_WINDOWS_PUBLISHER" \
    --sign-msix true --install-certificate false \
    --output-path "$(cygpath -w "$out")" --output-name "sfm-$version-windows-x64"
else
  echo "package-windows: no MSIX without SFM_WINDOWS_CERTIFICATE_PFX_BASE64; Windows installs only signed MSIX packages (the zip runs without installing)" >&2
fi
```

`apps/tool/package-ios.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Builds sfm-<version>-ios.ipa for App Store Connect (TestFlight and the App Store). iOS installs
# only apps signed by an Apple Developer Program team: without the signing secrets this script
# only proves that the app compiles and says why there is no IPA.
# Usage: package-ios.sh <version> <out-dir>
set -euo pipefail

usage="usage: package-ios.sh <version> <out-dir>"
version="${1:?$usage}"
out="${2:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
ios="$(cd "$tool/../ios" && pwd)"
fields="$(bash "$tool/version.sh" "$version")"
field() { sed -n "s/^$1=//p" <<<"$fields"; }
eval "$(bash "$tool/signing-env.sh" ios)"
# The app never writes to the photo library; this keeps the plugin's photo permission code out.
export BYPASS_PERMISSION_IOSADDTOPHOTOLIBRARY=1 BYPASS_PERMISSION_IOSCHANGEPHOTOLIBRARY=1
cd "$ios"

if [ "$SFM_SIGNED" != 1 ]; then
  flutter build ios --release --no-codesign --build-name="$(field name)" --build-number="$(field code)"
  echo "package-ios: no IPA without SFM_IOS_CERTIFICATE_P12_BASE64; iOS installs only apps signed by an Apple Developer Program team" >&2
  exit 0
fi

mkdir -p "$out"
out="$(cd "$out" && pwd)"
stage="$(mktemp -d)"
keychain="$stage/sfm-signing.keychain-db"
cleanup() {
  security delete-keychain "$keychain" >/dev/null 2>&1 || true
  git -C "$ios" checkout -- ios/Runner.xcodeproj/project.pbxproj >/dev/null 2>&1 || true
  rm -rf "$stage"
}
trap cleanup EXIT

security create-keychain -p "" "$keychain"
security set-keychain-settings "$keychain"
security unlock-keychain -p "" "$keychain"
security import "$SFM_IOS_CERTIFICATE_PATH" -k "$keychain" -P "$SFM_IOS_CERTIFICATE_PASSWORD" -T /usr/bin/codesign
security set-key-partition-list -S apple-tool:,apple: -s -k "" "$keychain" >/dev/null
# The existing keychains are split into words on purpose: each is one argument.
# shellcheck disable=SC2046
security list-keychains -d user -s "$keychain" $(security list-keychains -d user | tr -d '"')

profiles="$HOME/Library/MobileDevice/Provisioning Profiles"
mkdir -p "$profiles"
# install_profile <file>: installs a provisioning profile and prints its name.
install_profile() {
  local plist="$stage/profile.plist" name
  security cms -D -i "$1" >"$plist"
  name="$(plutil -extract Name raw -o - "$plist")"
  case "$name" in
    *[!A-Za-z0-9\ ._-]*) echo "package-ios: profile name '$name' may only use letters, digits, spaces, dots, dashes and underscores" >&2; exit 2 ;;
  esac
  cp "$1" "$profiles/$(plutil -extract UUID raw -o - "$plist").mobileprovision"
  echo "$name"
}
app_profile="$(install_profile "$SFM_IOS_PROFILE_PATH")"
share_profile="$(install_profile "$SFM_IOS_SHARE_PROFILE_PATH")"

ruby ios/tool/sign_project.rb "$SFM_APPLE_TEAM_ID" "$app_profile" "$share_profile"
sed -e "s/@TEAM_ID@/$SFM_APPLE_TEAM_ID/" -e "s/@APP_PROFILE@/$app_profile/" -e "s/@SHARE_PROFILE@/$share_profile/" \
  ios/ExportOptions.plist.tmpl >"$stage/ExportOptions.plist"
flutter build ipa --release --build-name="$(field name)" --build-number="$(field code)" \
  --export-options-plist="$stage/ExportOptions.plist"
cp build/ios/ipa/*.ipa "$out/sfm-$version-ios.ipa"
```

`apps/ios/ios/ExportOptions.plist.tmpl` (preenchido com valores de exemplo, passou no `plutil -lint`):

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!-- SPDX-License-Identifier: Apache-2.0 -->
<!-- Copyright 2026 The Syvoray File Master Authors -->
<!-- Filled in by apps/tool/package-ios.sh; the @...@ fields come from the signing secrets. -->
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>method</key>
	<string>app-store-connect</string>
	<key>provisioningProfiles</key>
	<dict>
		<key>com.syvoray.sfm</key>
		<string>@APP_PROFILE@</string>
		<key>com.syvoray.sfm.ShareExtension</key>
		<string>@SHARE_PROFILE@</string>
	</dict>
	<key>signingStyle</key>
	<string>manual</string>
	<key>teamID</key>
	<string>@TEAM_ID@</string>
	<key>uploadSymbols</key>
	<true/>
</dict>
</plist>
```

`apps/ios/ios/tool/sign_project.rb`:

```ruby
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Sets manual distribution signing on the Release configurations of Runner and ShareExtension.
# Used by apps/tool/package-ios.sh on CI; the project changes it makes are never committed.
# Usage: ruby tool/sign_project.rb <team id> <app profile name> <extension profile name> [Runner.xcodeproj]
require 'xcodeproj'

team, app_profile, extension_profile, path = ARGV
abort('usage: sign_project.rb <team id> <app profile> <extension profile> [Runner.xcodeproj]') unless team && app_profile && extension_profile

project = Xcodeproj::Project.open(path || File.expand_path('../Runner.xcodeproj', __dir__))
{ 'Runner' => app_profile, 'ShareExtension' => extension_profile }.each do |name, profile|
  target = project.targets.find { |t| t.name == name } || abort("no #{name} target")
  target.build_configurations.select { |c| c.name == 'Release' }.each do |config|
    config.build_settings.merge!(
      'CODE_SIGN_STYLE' => 'Manual',
      'DEVELOPMENT_TEAM' => team,
      'CODE_SIGN_IDENTITY' => 'Apple Distribution',
      'PROVISIONING_PROFILE_SPECIFIER' => profile
    )
  end
end
project.save
```

Todos os scripts ficam executáveis (`chmod +x apps/tool/*.sh apps/tool/tests/*.sh`).

- [ ] **Step 5: Run tests to verify they pass**

Run: `make apps-tool-test && make apps-native-test`
Expected: no macOS, `PASS` em `check-pub-licenses`, `package-dmg`, `signing-env` e `version`, `SKIP:` em `package-appimage` e `package-deb`; `sign_project_test.rb` com `2 runs, 11 assertions, 0 failures`. No job `linux` da Task 15, os dois `SKIP` viram `PASS` e o `package-dmg` vira `SKIP`.

Run: `bash -n apps/tool/*.sh` e, onde houver `shellcheck`, `shellcheck apps/tool/*.sh apps/tool/tests/*.sh`
Expected: nenhuma saída.

- [ ] **Step 6: Commit**

```bash
git add apps/tool apps/ios/ios/ExportOptions.plist.tmpl apps/ios/ios/tool Makefile
git commit -s -m "build(apps): package every platform, signed only when its CI secrets are present"
```

---

### Task 14: Testes de fumaça de abertura

Cada plataforma tem um teste de integração que abre o app de verdade e baixa um arquivo de um servidor HTTP sem TLS na mesma máquina, pelo serviço de transferência da plataforma. É o que prende o item 4 do Review Focus: se a configuração nativa bloquear HTTP local (ATS, configuração de rede do Android, sandbox do macOS), o download falha. Android e desktop rodam em modo profile, que compila como o release; o simulador de iOS só roda debug. No Android, um segundo script confere que um compartilhamento de outro app chega à entrada de compartilhamentos.

**Files:**
- Create: `apps/android/integration_test/launch_test.dart`, `apps/ios/integration_test/launch_test.dart`, `apps/macos/integration_test/launch_test.dart`, `apps/windows/integration_test/launch_test.dart`, `apps/linux/integration_test/launch_test.dart`
- Create: `apps/<plataforma>/test_driver/integration_test.dart` nas cinco
- Create: `apps/tool/launch-smoke.sh`, `apps/tool/android-share-smoke.sh`
- Modify: `apps/<plataforma>/pubspec.yaml` nas cinco (`dev_dependencies`), `Makefile`
- Test: `apps/tool/tests/launch-smoke.test.sh`

**Interfaces:**
- Consumes: `smokeDownload`, `TransferPhase` (Task 6); as cinco classes `<Plataforma>PlatformServices` (Tasks 7 a 12); `runSfm` (P08); a linha `queued <n> item(s)` da tag `SfmShare` no logcat (Task 7).
- Produces:
  - Em cada projeto, o teste de integração `launches and reaches a plain-HTTP server`, que lê `--dart-define=SFM_SMOKE_URL=<url>` e `--dart-define=SFM_SMOKE_SIZE=<bytes>`.
  - `apps/tool/launch-smoke.sh <android|ios|macos|windows|linux>`: sobe `python3 -m http.server` em `127.0.0.1` numa porta livre com um arquivo aleatório de 1 MiB e roda `flutter drive` (`--profile`, ou `--debug` no iOS) no dispositivo da plataforma: `emulator-5554` (ou `SFM_ANDROID_DEVICE`), que vê a máquina como `10.0.2.2`; o iPhone disponível do iOS mais novo; `macos` e `windows`; `linux` dentro de `xvfb-run`. Última linha `launch-smoke: <plataforma> passed`; código 2 para plataforma desconhecida.
  - `apps/tool/android-share-smoke.sh <apk>`: instala o APK no emulador ligado e confere que `SEND` (texto, imagem, PDF) e `SEND_MULTIPLE` resolvem para `com.syvoray.sfm` e que um texto compartilhado produz `queued 1 item(s)`.
  - Alvo `make apps-smoke PLATFORM=<plataforma>`.

- [ ] **Step 1: Write the failing tests**

`apps/tool/tests/launch-smoke.test.sh` (um `flutter` falso no `PATH` faz pela rede o que o teste de integração faz):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

script="$(cd "$(dirname "$0")/.." && pwd)/launch-smoke.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

# A fake flutter that does over the network what launch_test.dart does: fetch the URL it was given.
mkdir -p "$tmp/bin"
cat >"$tmp/bin/flutter" <<'FAKE'
#!/usr/bin/env bash
echo "$PWD $*" >"$FAKE_FLUTTER_LOG"
for arg in "$@"; do
  case "$arg" in
    --dart-define=SFM_SMOKE_URL=*) url="${arg#--dart-define=SFM_SMOKE_URL=}" ;;
    --dart-define=SFM_SMOKE_SIZE=*) size="${arg#--dart-define=SFM_SMOKE_SIZE=}" ;;
  esac
done
[ "$(curl -fsS "$url" | wc -c | tr -d ' ')" = "$size" ]
FAKE
chmod +x "$tmp/bin/flutter"
export PATH="$tmp/bin:$PATH" FAKE_FLUTTER_LOG="$tmp/flutter.log"

out="$(bash "$script" macos)" || fail "exit $?: $(cat "$tmp/flutter.log" 2>/dev/null)"
[ "$out" = "launch-smoke: macos passed" ] || fail "output: $out"
log="$(cat "$tmp/flutter.log")"
for part in '/apps/macos ' 'drive --profile ' '--driver=test_driver/integration_test.dart' \
  '--target=integration_test/launch_test.dart' '-d macos ' '--dart-define=SFM_SMOKE_URL=http://127.0.0.1:' \
  '--dart-define=SFM_SMOKE_SIZE=1048576'; do
  grep -qF -- "$part" <<<"$log" || fail "the flutter drive call lacks '$part': $log"
done
port="$(sed -n 's|.*SMOKE_URL=http://127.0.0.1:\([0-9]*\)/.*|\1|p' <<<"$log")"
if curl -fsS "http://127.0.0.1:$port/smoke.bin" >/dev/null 2>&1; then fail "the server must stop with the script"; fi

set +e
bash "$script" web >/dev/null 2>&1
code=$?
set -e
[ "$code" -eq 2 ] || fail "an unknown platform must exit 2, got $code"
echo "PASS"
```

`apps/android/integration_test/launch_test.dart`:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:path/path.dart' as p;
import 'package:sfm_android/android_platform_services.dart';
import 'package:sfm_app/sfm_app.dart';
import 'package:sfm_platform/sfm_platform.dart';

const _url = String.fromEnvironment('SFM_SMOKE_URL');
const _size = int.fromEnvironment('SFM_SMOKE_SIZE');

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('launches and reaches a plain-HTTP server', (tester) async {
    expect(_url, isNotEmpty, reason: 'run it through apps/tool/launch-smoke.sh');
    final services = AndroidPlatformServices();

    await runSfm(services);
    // The first screen may animate forever (a spinner while it looks for a server): pump, do not settle.
    await tester.pump(const Duration(seconds: 2));
    expect(tester.takeException(), isNull);

    final destination = p.join(Directory.systemTemp.path, 'sfm-smoke-${DateTime.now().microsecondsSinceEpoch}.bin');
    final result = await smokeDownload(services, url: Uri.parse(_url), destinationPath: destination);
    expect(result.phase, TransferPhase.completed, reason: 'error code: ${result.errorCode}');
    expect(File(destination).lengthSync(), _size);
  });
}
```

Nos outros quatro projetos o arquivo é o mesmo, trocando só o import e a classe:

| Projeto | Import | Classe |
|---|---|---|
| `apps/ios` | `package:sfm_ios/ios_platform_services.dart` | `IosPlatformServices` |
| `apps/macos` | `package:sfm_macos/macos_platform_services.dart` | `MacosPlatformServices` |
| `apps/windows` | `package:sfm_windows/windows_platform_services.dart` | `WindowsPlatformServices` |
| `apps/linux` | `package:sfm_linux/linux_platform_services.dart` | `LinuxPlatformServices` |

`apps/<plataforma>/test_driver/integration_test.dart`, igual nas cinco:

```dart
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
import 'package:integration_test/integration_test_driver.dart';

Future<void> main() => integrationDriver();
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `bash apps/tool/tests/launch-smoke.test.sh`
Expected: `FAIL: exit 127:` (o `launch-smoke.sh` não existe).

Run: `cd apps/android && flutter analyze integration_test test_driver`
Expected: erros `uri_does_not_exist` para `package:integration_test/...` (a dependência ainda não está no `pubspec.yaml`).

- [ ] **Step 3: Implement**

Nas cinco `pubspec.yaml`, em `dev_dependencies` (o `android` já tem `integration_test`, do P08: lá entram só os outros dois):

```yaml
  flutter_driver:
    sdk: flutter
  integration_test:
    sdk: flutter
  path: 1.9.1
```

`apps/tool/launch-smoke.sh` (aprovado pelo teste do Step 1 no macOS; o seletor de simulador foi conferido com uma lista de exemplo e escolhe o iPhone do runtime iOS mais novo):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Launch smoke test of one platform: serves a file over plain HTTP from this machine, then
# flutter drive runs integration_test/launch_test.dart, which starts the app and downloads that
# file through the platform's transfer service. Android and desktop run in profile mode; the iOS
# simulator runs debug builds only. Usage: launch-smoke.sh <android|ios|macos|windows|linux>
set -euo pipefail

usage="usage: launch-smoke.sh <android|ios|macos|windows|linux>"
platform="${1:?$usage}"
case "$platform" in
  android | ios | macos | windows | linux) ;;
  *) echo "launch-smoke: unknown platform $platform; $usage" >&2; exit 2 ;;
esac
apps="$(cd "$(dirname "$0")/.." && pwd)"
size=1048576
py=python3
case "$(uname -s)" in MINGW* | MSYS*) py=python ;; esac

tmp="$(mktemp -d)"
server=""
cleanup() {
  if [ -n "$server" ]; then
    kill "$server" 2>/dev/null || true
    wait "$server" 2>/dev/null || true
  fi
  rm -rf "$tmp"
}
trap cleanup EXIT

mkdir "$tmp/www"
head -c "$size" /dev/urandom >"$tmp/www/smoke.bin"
"$py" -u -m http.server 0 --bind 127.0.0.1 --directory "$tmp/www" >"$tmp/server.log" 2>&1 &
server=$!
port=""
for _ in $(seq 1 50); do
  port="$(sed -n 's/.* port \([0-9][0-9]*\) .*/\1/p' "$tmp/server.log" | head -1)"
  [ -n "$port" ] && break
  sleep 0.2
done
[ -n "$port" ] || { cat "$tmp/server.log" >&2; echo "launch-smoke: the HTTP server did not start" >&2; exit 2; }

# simulator: the udid of an available iPhone simulator of the newest iOS runtime.
simulator() {
  xcrun simctl list -j devices available | "$py" -c '
import json, sys
devices = json.load(sys.stdin)["devices"]
for runtime in sorted(devices, reverse=True):
    if ".iOS-" in runtime:
        for device in devices[runtime]:
            if device["name"].startswith("iPhone"):
                sys.exit(print(device["udid"]))
sys.exit("launch-smoke: no available iPhone simulator")'
}

host=127.0.0.1
mode=--profile
device="$platform"
runner=()
case "$platform" in
  android) host=10.0.2.2 device="${SFM_ANDROID_DEVICE:-emulator-5554}" ;; # 10.0.2.2 is the host seen from the emulator
  ios)
    mode=--debug
    device="$(simulator)"
    xcrun simctl boot "$device" >/dev/null 2>&1 || true # already booted is fine
    ;;
  linux) runner=(xvfb-run -a) ;;
esac

(cd "$apps/$platform" && ${runner[@]+"${runner[@]}"} flutter drive "$mode" \
  --driver=test_driver/integration_test.dart --target=integration_test/launch_test.dart -d "$device" \
  --dart-define=SFM_SMOKE_URL="http://$host:$port/smoke.bin" --dart-define=SFM_SMOKE_SIZE="$size")
echo "launch-smoke: $platform passed"
```

`apps/tool/android-share-smoke.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# On a running emulator: installs <apk> and checks that shares from other apps reach SFM's share
# intake. Usage: android-share-smoke.sh <apk>
set -euo pipefail

apk="${1:?usage: android-share-smoke.sh <apk>}"
package=com.syvoray.sfm
fail() { echo "FAIL: $1" >&2; exit 1; }

adb install -r "$apk" >/dev/null

echo "step: share intent resolves to the app"
for type in text/plain image/jpeg application/pdf; do
  adb shell cmd package query-activities --components -a android.intent.action.SEND -t "$type" |
    grep -q "^$package/" || fail "SEND of $type does not resolve to $package"
done
adb shell cmd package query-activities --components -a android.intent.action.SEND_MULTIPLE -t 'image/*' |
  grep -q "^$package/" || fail "SEND_MULTIPLE does not resolve to $package"

echo "step: a shared text reaches the share intake"
adb logcat -c
adb shell am start -W -a android.intent.action.SEND -t text/plain --es android.intent.extra.TEXT sfm-share-smoke -p "$package" >/dev/null
for _ in $(seq 1 30); do
  if adb logcat -d -s SfmShare:I | grep -q 'queued 1 item(s)'; then
    echo "android-share-smoke: passed"
    exit 0
  fi
  sleep 1
done
fail "SfmShare never logged 'queued 1 item(s)'"
```

No `Makefile`:

```make
.PHONY: apps-smoke

apps-smoke:
	bash apps/tool/launch-smoke.sh $(PLATFORM)
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `bash apps/tool/tests/launch-smoke.test.sh && for d in android ios macos windows linux; do (cd apps/$d && flutter analyze integration_test test_driver) || exit 1; done`
Expected: `PASS` e `No issues found!` nos cinco projetos.

Run, onde houver o dispositivo (num Mac com Xcode, `PLATFORM=macos` e `PLATFORM=ios`; num Linux com tela ou `xvfb`, `PLATFORM=linux`; com um emulador Android ligado, primeiro `cd apps/android && flutter build apk --profile && cd ../.. && bash apps/tool/android-share-smoke.sh apps/android/build/app/outputs/flutter-apk/app-profile.apk`): `make apps-smoke PLATFORM=<plataforma>`
Expected: `All tests passed.` do `flutter drive` e `launch-smoke: <plataforma> passed`; no Android, antes, `android-share-smoke: passed`. Sem o dispositivo, estes passos são os jobs da Task 15.

- [ ] **Step 5: Commit**

```bash
git add apps/android apps/ios apps/macos apps/windows apps/linux apps/tool apps/pubspec.lock Makefile
git commit -s -m "test(apps): launch smoke test per platform against a plain-HTTP server"
```

---

### Task 15: CI dos apps em todas as plataformas

O workflow `apps` do P08 ganha seis jobs: os testes Dart de todos os projetos, os testes dos scripts e a verificação de licenças num Ubuntu; e, por plataforma, build, testes nativos e o teste de fumaça no runner que a plataforma exige. Nenhum desses jobs vê segredos: pull requests de forks rodam igual.

| Job | Runner | O que roda |
|---|---|---|
| `platform-tests` | `ubuntu-24.04` | `make apps-platform-test apps-tool-test apps-license-check` |
| `android-smoke` | `ubuntu-24.04` com KVM | APK de profile, `android-share-smoke.sh` e `launch-smoke.sh android` no emulador API 34 |
| `ios` | `macos-26` | testes nativos (Ruby e Swift), `make apps-build-ios`, `launch-smoke.sh ios` no simulador |
| `macos` | `macos-26` | `make apps-build-macos`, `make apps-tool-test` (o DMG é montado de verdade), `launch-smoke.sh macos` |
| `windows` | `windows-2025` | `flutter test`, testes do runner em C++, build, `launch-smoke.sh windows` |
| `linux` | `ubuntu-24.04` | testes do runner em C++, build, validação do `.desktop` e do AppStream, deb e AppImage de verdade, `launch-smoke.sh linux` |

**Files:**
- Modify: `.github/workflows/apps.yml`
- Create: `apps/tool/tests/workflows.test.sh`

**Interfaces:**
- Consumes: `make apps-bootstrap` (P08); `apps-platform-test`, `apps-license-check` (Task 1); `apps-native-test` (Tasks 8 a 12); `apps-build-ios`, `apps-build-macos`, `apps-build-linux` (Tasks 8, 10, 12); `apps-tool-test` (Task 13); `launch-smoke.sh` e `android-share-smoke.sh` (Task 14).
- Produces: os jobs `platform-tests`, `android-smoke`, `ios`, `macos`, `windows` e `linux` do workflow `apps`; `apps/tool/tests/workflows.test.sh`, que a Task 16 estende.

- [ ] **Step 1: Write the failing test**

`apps/tool/tests/workflows.test.sh` (usa o YAML da biblioteca padrão do Ruby; aprovado sobre os jobs do Step 3 e reprovando seis mutações deles: runner trocado, plataforma errada no teste de fumaça, script de compartilhamento ausente, variável do iOS com outro valor, criação de release, segredo direto num `run`):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Checks what the app workflows promise: every platform is built and smoke-tested on its runner,
# and pull requests never see signing secrets.
set -euo pipefail

root="$(cd "$(dirname "$0")/../../.." && pwd)"
ruby -ryaml - "$root/.github/workflows" <<'RUBY'
dir = ARGV[0]
failures = []
check = ->(ok, message) { failures << message unless ok }
steps_text = ->(job) { (job['steps'] || []).map { |s| [s['run'], s.dig('with', 'script')].compact.join("\n") }.join("\n") }

apps = YAML.safe_load(File.read(File.join(dir, 'apps.yml')), aliases: false)
jobs = apps['jobs'] || {}
{ 'platform-tests' => 'ubuntu-24.04', 'android-smoke' => 'ubuntu-24.04', 'ios' => 'macos-26',
  'macos' => 'macos-26', 'windows' => 'windows-2025', 'linux' => 'ubuntu-24.04' }.each do |name, runner|
  check.(jobs.dig(name, 'runs-on') == runner, "apps.yml: job #{name} must run on #{runner}")
end
{ 'android-smoke' => 'android', 'ios' => 'ios', 'macos' => 'macos', 'windows' => 'windows', 'linux' => 'linux' }.each do |job, platform|
  check.(steps_text.(jobs[job] || {}).match?(/launch-smoke\.sh #{platform}(\s|$)/), "apps.yml: job #{job} must run launch-smoke.sh #{platform}")
end
check.(steps_text.(jobs['android-smoke'] || {}).include?('android-share-smoke.sh'), 'apps.yml: android-smoke must run android-share-smoke.sh')
%w[BYPASS_PERMISSION_IOSADDTOPHOTOLIBRARY BYPASS_PERMISSION_IOSCHANGEPHOTOLIBRARY].each do |name|
  check.(jobs.dig('ios', 'env', name) == '1', "apps.yml: job ios must set #{name}=1")
end
# audioplayers (sfm_app, P08) compiles against GStreamer on Linux.
check.(steps_text.(jobs['linux'] || {}).include?('libgstreamer-plugins-base1.0-dev'), 'apps.yml: job linux must install the GStreamer headers')
check.(!File.read(File.join(dir, 'apps.yml')).include?('secrets.'), 'apps.yml: pull request builds must not use secrets')

if failures.empty?
  puts 'PASS'
else
  failures.each { |f| warn "FAIL: #{f}" }
  exit 1
end
RUBY
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash apps/tool/tests/workflows.test.sh`
Expected: `FAIL: apps.yml: job platform-tests must run on ubuntu-24.04` e uma linha `FAIL:` para cada job que ainda não existe; código 1.

- [ ] **Step 3: Add the jobs**

Acrescente ao fim de `jobs:` em `.github/workflows/apps.yml` (aprovado pelo actionlint 1.7.12 com um cabeçalho e um job no lugar dos do P08). Se o P08 instala o Flutter de outro jeito (linha 10 de "A verificar no início"), use o passo dele no lugar do `subosito/flutter-action` em todos os jobs abaixo.

```yaml
  platform-tests:
    name: platform services and packaging scripts
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/checkout@v7
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - run: make apps-bootstrap
      - run: make apps-platform-test
      - run: make apps-tool-test
      - run: make apps-license-check

  android-smoke:
    name: android emulator smoke
    runs-on: ubuntu-24.04
    timeout-minutes: 45
    steps:
      - uses: actions/checkout@v7
      - name: Enable KVM
        run: |
          echo 'KERNEL=="kvm", GROUP="kvm", MODE="0666", OPTIONS+="static_node=kvm"' | sudo tee /etc/udev/rules.d/99-kvm4all.rules
          sudo udevadm control --reload-rules
          sudo udevadm trigger --name-match=kvm
      - uses: actions/setup-java@v6
        with:
          distribution: temurin
          java-version: "17"
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - run: make apps-bootstrap
      - name: Build the profile APK
        run: cd apps/android && flutter build apk --profile
      - uses: reactivecircus/android-emulator-runner@v2
        with:
          api-level: 34
          arch: x86_64
          target: google_apis
          disable-animations: true
          emulator-options: -no-window -gpu swiftshader_indirect -noaudio -no-boot-anim
          script: bash apps/tool/android-share-smoke.sh apps/android/build/app/outputs/flutter-apk/app-profile.apk && bash apps/tool/launch-smoke.sh android

  ios:
    name: ios build, native tests and simulator smoke
    runs-on: macos-26
    timeout-minutes: 60
    env:
      BYPASS_PERMISSION_IOSADDTOPHOTOLIBRARY: "1"
      BYPASS_PERMISSION_IOSCHANGEPHOTOLIBRARY: "1"
    steps:
      - uses: actions/checkout@v7
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - run: make apps-bootstrap
      - run: gem install --user-install --no-document xcodeproj -v 1.28.1
      - run: make apps-native-test
      - run: make apps-build-ios
      - run: bash apps/tool/launch-smoke.sh ios

  macos:
    name: macos build, packaging and smoke
    runs-on: macos-26
    timeout-minutes: 45
    steps:
      - uses: actions/checkout@v7
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - run: make apps-bootstrap
      - run: make apps-build-macos
      - run: make apps-tool-test
      - run: bash apps/tool/launch-smoke.sh macos

  windows:
    name: windows build, native tests and smoke
    runs-on: windows-2025
    timeout-minutes: 45
    defaults:
      run:
        shell: bash
    steps:
      - uses: actions/checkout@v7
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - run: cd apps && flutter pub get
      - run: cd apps/windows && flutter test
      - run: bash apps/tool/native-tests.sh
      - run: cd apps/windows && flutter build windows --release
      - run: bash apps/tool/launch-smoke.sh windows

  linux:
    name: linux build, packaging and smoke
    runs-on: ubuntu-24.04
    timeout-minutes: 45
    steps:
      - uses: actions/checkout@v7
      - name: Install the Linux build dependencies
        run: |
          sudo apt-get update
          sudo apt-get install -y clang cmake ninja-build pkg-config libgtk-3-dev liblzma-dev \
            libstdc++-12-dev libsecret-1-dev libgstreamer1.0-dev libgstreamer-plugins-base1.0-dev \
            desktop-file-utils appstream
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - run: make apps-bootstrap
      - run: make apps-native-test
      - run: make apps-build-linux
      - run: desktop-file-validate apps/linux/linux/packaging/com.syvoray.sfm.desktop
      - run: appstreamcli validate --no-net apps/linux/linux/packaging/com.syvoray.sfm.metainfo.xml
      - run: make apps-tool-test
      - run: bash apps/tool/launch-smoke.sh linux
```

O job `windows` não usa `make` (o runner não garante GNU Make): chama os mesmos comandos pelo Git Bash.

- [ ] **Step 4: Run tests to verify they pass**

Run: `bash apps/tool/tests/workflows.test.sh && make actionlint`
Expected: `PASS` e nenhum achado do actionlint.

- [ ] **Step 5: Commit**

```bash
git add .github/workflows/apps.yml apps/tool/tests/workflows.test.sh
git commit -s -m "ci(apps): build, test and smoke-test every platform on its hosted runner"
```

- [ ] **Step 6: See the jobs pass on GitHub**

Run: `git push -u origin p10-apps-platforms && gh run watch "$(gh run list --branch p10-apps-platforms --workflow apps --limit 1 --json databaseId --jq '.[0].databaseId')"`
Expected: os seis jobs novos verdes. Um job vermelho é corrigido nos arquivos da tarefa que os criou (por exemplo, um erro de C++ do runner Linux volta aos arquivos da Task 12), num commit `fix(...)` próprio, e este passo roda de novo.

---

### Task 16: Workflow de release, documentação de distribuição e `make ci`

Contrato §5: o workflow do P11 cria a release do GitHub na tag de versão; este só anexa os pacotes dos apps a ela. O job `attach` espera a release aparecer (até 30 minutos, porque os dois workflows começam juntos na mesma tag) e, se ela não aparecer, falha com uma mensagem que diz quem a cria. Ele nunca cria uma.

**Files:**
- Create: `.github/workflows/apps-release.yml`, `apps/tool/attach-release.sh`, `docs/apps/distribution.md`
- Modify: `apps/tool/tests/workflows.test.sh`, `Makefile` (receitas `shellcheck` e `ci`), `CONTRIBUTING.md`, `apps/README.md`, `infra/scripts/smoke.sh` (um passo numerado; o P10 não acrescenta serviço ao Compose)
- Test: `apps/tool/tests/attach-release.test.sh`, `apps/tool/tests/workflows.test.sh`

**Interfaces:**
- Consumes: `package-<plataforma>.sh` (Task 13); a release criada pelo workflow do P11 na mesma tag (contrato §5); `make shellcheck`, `make actionlint` e `make ci` (P01).
- Produces:
  - Workflow `apps-release`, disparado pelas mesmas tags de versão da release do servidor (`v1.2.3` e `v1.2.3-rc1`, padrões `v[0-9]+.[0-9]+.[0-9]+` e `v[0-9]+.[0-9]+.[0-9]+-*`): jobs `android`, `ios`, `macos`, `windows` e `linux` com permissão só de leitura, cada um subindo `dist/` como o artefato `apps-<plataforma>`; e `attach`, o único com `contents: write`, que depende dos cinco.
  - `apps/tool/attach-release.sh <tag> <pasta>`: grava `SHA256SUMS-apps.txt` na pasta, espera `gh release view <tag>` responder (`SFM_RELEASE_WAIT_SECONDS`, padrão 1800; `SFM_RELEASE_POLL_SECONDS`, padrão 30) e roda `gh release upload <tag> <pacotes> SHA256SUMS-apps.txt --clobber`; sem a release no prazo, sai com 1; sem pacotes, sai com 2.
  - `docs/apps/distribution.md`.
  - Um passo do `infra/scripts/smoke.sh` que confere no servidor de verdade o que os envios em segundo plano supõem: a URL de upload basta como credencial, e o `PATCH` final diz o id do arquivo em `Sfm-File-Id`.

- [ ] **Step 1: Write the failing tests**

`apps/tool/tests/attach-release.test.sh` (um `gh` falso no `PATH` registra cada chamada):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

script="$(cd "$(dirname "$0")/.." && pwd)/attach-release.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

# A fake gh: "release view" succeeds only when $tmp/release-exists is there; every call is logged.
mkdir -p "$tmp/bin" "$tmp/dist"
cat >"$tmp/bin/gh" <<'FAKE'
#!/usr/bin/env bash
echo "$*" >>"$FAKE_GH_LOG"
if [ "$1 $2" = "release view" ]; then [ -f "$FAKE_GH_STATE/release-exists" ]; exit; fi
if [ "$1 $2" = "release create" ]; then exit 99; fi
exit 0
FAKE
chmod +x "$tmp/bin/gh"
export PATH="$tmp/bin:$PATH" FAKE_GH_LOG="$tmp/gh.log" FAKE_GH_STATE="$tmp"
printf 'apk' >"$tmp/dist/sfm-1.2.3-android.apk"
printf 'dmg' >"$tmp/dist/sfm-1.2.3-macos.dmg"

# No release: wait, then fail with a message naming the tag and who creates it; never create it.
set +e
err="$(SFM_RELEASE_WAIT_SECONDS=0 bash "$script" v1.2.3 "$tmp/dist" 2>&1 >/dev/null)"
code=$?
set -e
[ "$code" -eq 1 ] || fail "missing release: expected exit 1, got $code"
grep -q 'release v1.2.3 does not exist' <<<"$err" || fail "message: $err"
grep -q 'server release workflow' <<<"$err" || fail "message must say who creates the release: $err"
if grep -q 'release create' "$tmp/gh.log"; then fail "the script must never create the release"; fi

# The release appears while waiting: every package and the checksum file are uploaded.
: >"$tmp/gh.log"
( sleep 1; touch "$tmp/release-exists" ) &
out="$(SFM_RELEASE_WAIT_SECONDS=10 SFM_RELEASE_POLL_SECONDS=1 bash "$script" v1.2.3 "$tmp/dist")"
wait
[ "$out" = "attach-release: attached 2 package(s) to v1.2.3" ] || fail "output: $out"
upload="$(grep '^release upload' "$tmp/gh.log")"
for name in sfm-1.2.3-android.apk sfm-1.2.3-macos.dmg SHA256SUMS-apps.txt; do
  grep -q "$name" <<<"$upload" || fail "$name not uploaded: $upload"
done
grep -q -- '--clobber' <<<"$upload" || fail "a rerun must replace earlier uploads"
grep -q 'sfm-1.2.3-macos.dmg$' "$tmp/dist/SHA256SUMS-apps.txt" || fail "checksums: $(cat "$tmp/dist/SHA256SUMS-apps.txt")"
[ "$(wc -l <"$tmp/dist/SHA256SUMS-apps.txt" | tr -d ' ')" = 2 ] || fail "the checksum file must not list itself"
echo "PASS"
```

Em `apps/tool/tests/workflows.test.sh`, dentro do Ruby, logo antes de `if failures.empty?`:

```ruby
release_path = File.join(dir, 'apps-release.yml')
text = File.read(release_path)
release = YAML.safe_load(text, aliases: false)
rjobs = release['jobs'] || {}
# YAML 1.1 reads the key "on" as true.
trigger = release['on'] || release[true]
check.(trigger == { 'push' => { 'tags' => ['v[0-9]+.[0-9]+.[0-9]+', 'v[0-9]+.[0-9]+.[0-9]+-*'] } }, 'apps-release.yml: must run on the same version tags as the server release (P11)')
check.(release['permissions'] == { 'contents' => 'read' }, 'apps-release.yml: default permission must be contents: read')
%w[android ios macos windows linux].each do |platform|
  check.(steps_text.(rjobs[platform] || {}).include?("package-#{platform}.sh"), "apps-release.yml: job #{platform} must run package-#{platform}.sh")
  check.(rjobs.dig(platform, 'permissions').nil?, "apps-release.yml: job #{platform} must not widen permissions")
end
check.(steps_text.(rjobs['linux'] || {}).include?('libgstreamer-plugins-base1.0-dev'), 'apps-release.yml: job linux must install the GStreamer headers')
attach = rjobs['attach'] || {}
check.(attach['needs'].to_a.sort == %w[android ios linux macos windows], 'apps-release.yml: attach must wait for every platform')
check.(attach['permissions'] == { 'contents' => 'write' }, 'apps-release.yml: only attach may write')
check.(steps_text.(attach).include?('attach-release.sh'), 'apps-release.yml: attach must run attach-release.sh')
check.(!text.match?(/gh\s+release\s+create\b/), 'apps-release.yml: the release is created by the server workflow, never here')
allowed = %w[SFM_ANDROID_KEYSTORE_BASE64 SFM_ANDROID_KEYSTORE_PASSWORD SFM_ANDROID_KEY_ALIAS SFM_ANDROID_KEY_PASSWORD
             SFM_IOS_CERTIFICATE_P12_BASE64 SFM_IOS_CERTIFICATE_PASSWORD SFM_IOS_PROFILE_BASE64
             SFM_IOS_SHARE_PROFILE_BASE64 SFM_APPLE_TEAM_ID SFM_MACOS_CERTIFICATE_P12_BASE64
             SFM_MACOS_CERTIFICATE_PASSWORD SFM_MACOS_SIGN_IDENTITY SFM_APPLE_NOTARY_KEY_BASE64
             SFM_APPLE_NOTARY_KEY_ID SFM_APPLE_NOTARY_ISSUER_ID SFM_WINDOWS_CERTIFICATE_PFX_BASE64
             SFM_WINDOWS_CERTIFICATE_PASSWORD SFM_WINDOWS_PUBLISHER]
text.scan(/secrets\.([A-Za-z0-9_]+)/).flatten.uniq.each do |name|
  check.(allowed.include?(name), "apps-release.yml: secret #{name} is not documented in docs/apps/distribution.md")
end
rjobs.each do |name, job|
  (job['steps'] || []).each do |step|
    check.(!step['run'].to_s.include?('secrets.'), "apps-release.yml: job #{name} must pass secrets through env, not inline in run")
  end
end
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `bash apps/tool/tests/attach-release.test.sh`
Expected: `FAIL: missing release: expected exit 1, got 127`.

Run: `bash apps/tool/tests/workflows.test.sh`
Expected: erro do Ruby `No such file or directory @ rb_sysopen - .../.github/workflows/apps-release.yml`; código diferente de 0.

- [ ] **Step 3: Implement the attach script and the workflow**

`apps/tool/attach-release.sh` (aprovado pelo teste no Bash 3.2 do macOS):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Attaches the app packages in <dir> to the GitHub release of <tag>. The release is created by the
# server release workflow on the same tag; this script never creates one. It waits for it, then
# uploads every file plus SHA256SUMS-apps.txt. Usage: attach-release.sh <tag> <dir>
# SFM_RELEASE_WAIT_SECONDS (default 1800) and SFM_RELEASE_POLL_SECONDS (default 30) tune the wait.
set -euo pipefail

usage="usage: attach-release.sh <tag> <dir>"
tag="${1:?$usage}"
dir="${2:?$usage}"
wait_total="${SFM_RELEASE_WAIT_SECONDS:-1800}"
poll="${SFM_RELEASE_POLL_SECONDS:-30}"

files=()
for f in "$dir"/*; do
  [ -f "$f" ] && [ "$(basename "$f")" != SHA256SUMS-apps.txt ] && files+=("$f")
done
[ "${#files[@]}" -gt 0 ] || { echo "attach-release: no packages in $dir" >&2; exit 2; }
if command -v sha256sum >/dev/null; then sum=(sha256sum); else sum=(shasum -a 256); fi
(cd "$dir" && for f in "${files[@]}"; do "${sum[@]}" "$(basename "$f")"; done) >"$dir/SHA256SUMS-apps.txt"

waited=0
until gh release view "$tag" --json tagName >/dev/null 2>&1; do
  if [ "$waited" -ge "$wait_total" ]; then
    echo "attach-release: release $tag does not exist after ${wait_total}s; it is created by the server release workflow on the same tag, which must run first" >&2
    exit 1
  fi
  sleep "$poll"
  waited=$((waited + poll))
done
gh release upload "$tag" "${files[@]}" "$dir/SHA256SUMS-apps.txt" --clobber
echo "attach-release: attached ${#files[@]} package(s) to $tag"
```

`.github/workflows/apps-release.yml` (aprovado pelo actionlint 1.7.12 e pelo teste do Step 1):

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Builds the app packages on a version tag and attaches them to the GitHub release of that tag.
# The release itself is created by the server release workflow; this one only attaches files.
# Signing comes only from repository secrets. Without them every job still produces its unsigned
# package, or says in one line why there is none (see docs/apps/distribution.md).
name: apps-release

on:
  push:
    # Same patterns as the server's release workflow (P11), which creates the release this one attaches to.
    tags:
      - "v[0-9]+.[0-9]+.[0-9]+"
      - "v[0-9]+.[0-9]+.[0-9]+-*"

permissions:
  contents: read

concurrency:
  group: apps-release-${{ github.ref }}
  cancel-in-progress: false

jobs:
  android:
    runs-on: ubuntu-24.04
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
      - run: make apps-bootstrap
      - name: Package
        env:
          SFM_ANDROID_KEYSTORE_BASE64: ${{ secrets.SFM_ANDROID_KEYSTORE_BASE64 }}
          SFM_ANDROID_KEYSTORE_PASSWORD: ${{ secrets.SFM_ANDROID_KEYSTORE_PASSWORD }}
          SFM_ANDROID_KEY_ALIAS: ${{ secrets.SFM_ANDROID_KEY_ALIAS }}
          SFM_ANDROID_KEY_PASSWORD: ${{ secrets.SFM_ANDROID_KEY_PASSWORD }}
        run: bash apps/tool/package-android.sh "${GITHUB_REF_NAME#v}" dist
      - uses: actions/upload-artifact@v7
        with:
          name: apps-android
          path: dist/*
          if-no-files-found: error

  ios:
    runs-on: macos-26
    timeout-minutes: 60
    steps:
      - uses: actions/checkout@v7
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - run: make apps-bootstrap
      - run: gem install --user-install --no-document xcodeproj -v 1.28.1
      - name: Package
        env:
          SFM_IOS_CERTIFICATE_P12_BASE64: ${{ secrets.SFM_IOS_CERTIFICATE_P12_BASE64 }}
          SFM_IOS_CERTIFICATE_PASSWORD: ${{ secrets.SFM_IOS_CERTIFICATE_PASSWORD }}
          SFM_IOS_PROFILE_BASE64: ${{ secrets.SFM_IOS_PROFILE_BASE64 }}
          SFM_IOS_SHARE_PROFILE_BASE64: ${{ secrets.SFM_IOS_SHARE_PROFILE_BASE64 }}
          SFM_APPLE_TEAM_ID: ${{ secrets.SFM_APPLE_TEAM_ID }}
        run: bash apps/tool/package-ios.sh "${GITHUB_REF_NAME#v}" dist
      # Without the signing secrets there is no IPA, and package-ios.sh says why.
      - uses: actions/upload-artifact@v7
        with:
          name: apps-ios
          path: dist/*
          if-no-files-found: ignore

  macos:
    runs-on: macos-26
    timeout-minutes: 60
    steps:
      - uses: actions/checkout@v7
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - run: make apps-bootstrap
      - name: Package
        env:
          SFM_MACOS_CERTIFICATE_P12_BASE64: ${{ secrets.SFM_MACOS_CERTIFICATE_P12_BASE64 }}
          SFM_MACOS_CERTIFICATE_PASSWORD: ${{ secrets.SFM_MACOS_CERTIFICATE_PASSWORD }}
          SFM_MACOS_SIGN_IDENTITY: ${{ secrets.SFM_MACOS_SIGN_IDENTITY }}
          SFM_APPLE_NOTARY_KEY_BASE64: ${{ secrets.SFM_APPLE_NOTARY_KEY_BASE64 }}
          SFM_APPLE_NOTARY_KEY_ID: ${{ secrets.SFM_APPLE_NOTARY_KEY_ID }}
          SFM_APPLE_NOTARY_ISSUER_ID: ${{ secrets.SFM_APPLE_NOTARY_ISSUER_ID }}
        run: bash apps/tool/package-macos.sh "${GITHUB_REF_NAME#v}" dist
      - uses: actions/upload-artifact@v7
        with:
          name: apps-macos
          path: dist/*
          if-no-files-found: error

  windows:
    runs-on: windows-2025
    timeout-minutes: 45
    defaults:
      run:
        shell: bash
    steps:
      - uses: actions/checkout@v7
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - run: cd apps && flutter pub get
      - name: Package
        env:
          SFM_WINDOWS_CERTIFICATE_PFX_BASE64: ${{ secrets.SFM_WINDOWS_CERTIFICATE_PFX_BASE64 }}
          SFM_WINDOWS_CERTIFICATE_PASSWORD: ${{ secrets.SFM_WINDOWS_CERTIFICATE_PASSWORD }}
          SFM_WINDOWS_PUBLISHER: ${{ secrets.SFM_WINDOWS_PUBLISHER }}
        run: bash apps/tool/package-windows.sh "${GITHUB_REF_NAME#v}" dist
      - uses: actions/upload-artifact@v7
        with:
          name: apps-windows
          path: dist/*
          if-no-files-found: error

  linux:
    runs-on: ubuntu-24.04
    timeout-minutes: 45
    steps:
      - uses: actions/checkout@v7
      - name: Install the Linux build dependencies
        run: |
          sudo apt-get update
          sudo apt-get install -y clang cmake ninja-build pkg-config libgtk-3-dev liblzma-dev \
            libstdc++-12-dev libsecret-1-dev libgstreamer1.0-dev libgstreamer-plugins-base1.0-dev
      - uses: subosito/flutter-action@v2
        with:
          flutter-version-file: apps/.fvmrc
          cache: true
      - run: make apps-bootstrap
      - run: bash apps/tool/package-linux.sh "${GITHUB_REF_NAME#v}" dist
      - uses: actions/upload-artifact@v7
        with:
          name: apps-linux
          path: dist/*
          if-no-files-found: error

  attach:
    needs: [android, ios, macos, windows, linux]
    runs-on: ubuntu-24.04
    timeout-minutes: 40
    permissions:
      contents: write
    steps:
      - uses: actions/checkout@v7
      - uses: actions/download-artifact@v8
        with:
          pattern: apps-*
          merge-multiple: true
          path: dist
      - name: Attach to the release created by the server release workflow
        env:
          GH_TOKEN: ${{ github.token }}
        run: bash apps/tool/attach-release.sh "$GITHUB_REF_NAME" dist
```

- [ ] **Step 4: Documentation and make targets**

`docs/apps/distribution.md`:

```markdown
<!-- SPDX-License-Identifier: Apache-2.0 -->
<!-- Copyright 2026 The Syvoray File Master Authors -->
# Distributing the SFM apps

A version tag (`v1.2.3`, `v1.2.3-rc.1`) starts two workflows. The server release workflow creates
the GitHub release of the tag and publishes the server image. The `apps-release` workflow builds the
app packages and attaches them to that release; it never creates a release. If the release does not
appear within 30 minutes, the `attach` job fails and says so: run the server release workflow for the
tag, then re-run the failed `attach` job.

## What each tag produces

| Platform | Package | Signed when the secrets are set | Without the secrets |
|---|---|---|---|
| Android | `sfm-<v>-android.aab`, `sfm-<v>-android.apk` | upload key | debug key: the APK installs, Google Play refuses the AAB |
| iOS | `sfm-<v>-ios.ipa` | Apple Distribution, for App Store Connect | no package; the job only proves that the app compiles |
| macOS | `sfm-<v>-macos.dmg` | Developer ID, notarized when the notary key is set | ad hoc signature: macOS asks the user to allow the app in System Settings, Privacy & Security |
| Windows | `sfm-<v>-windows-x64.zip`, `sfm-<v>-windows-x64.msix` | code signing certificate (the MSIX) | the zip only; SmartScreen may warn before the first run |
| Linux | `sfm_<v>_amd64.deb`, `sfm-<v>-x86_64.AppImage` | not signed | the same |

`SHA256SUMS-apps.txt` on the release lists the SHA-256 of every app package. Check a download with
`sha256sum -c SHA256SUMS-apps.txt --ignore-missing`.

## Signing secrets

Set them in the repository settings, under Secrets and variables, Actions. Files are stored
base64-encoded (`base64 -i <file>` on macOS, `base64 -w0 <file>` on Linux). A platform signs only when
its first secret is set; if that one is set and a companion is missing, the job fails and names the
missing secret. No script prints a secret. Decoded files live in the runner's temporary directory with
mode 600 and disappear with the runner.

| Secret | Content |
|---|---|
| `SFM_ANDROID_KEYSTORE_BASE64` | the upload keystore (`.jks`) |
| `SFM_ANDROID_KEYSTORE_PASSWORD`, `SFM_ANDROID_KEY_ALIAS`, `SFM_ANDROID_KEY_PASSWORD` | its password, the key alias and the key password |
| `SFM_IOS_CERTIFICATE_P12_BASE64`, `SFM_IOS_CERTIFICATE_PASSWORD` | the Apple Distribution certificate with its private key (`.p12`) and its password |
| `SFM_IOS_PROFILE_BASE64`, `SFM_IOS_SHARE_PROFILE_BASE64` | App Store provisioning profiles for `com.syvoray.sfm` and `com.syvoray.sfm.ShareExtension`, both with the app group `group.com.syvoray.sfm`; their names may use only letters, digits, spaces, dots, dashes and underscores |
| `SFM_APPLE_TEAM_ID` | the ten-character Apple team id |
| `SFM_MACOS_CERTIFICATE_P12_BASE64`, `SFM_MACOS_CERTIFICATE_PASSWORD` | the Developer ID Application certificate with its private key (`.p12`) and its password |
| `SFM_MACOS_SIGN_IDENTITY` | the certificate's name, as in `Developer ID Application: <name> (<team id>)` |
| `SFM_APPLE_NOTARY_KEY_BASE64`, `SFM_APPLE_NOTARY_KEY_ID`, `SFM_APPLE_NOTARY_ISSUER_ID` | an App Store Connect API key (`.p8`), its key id and its issuer id, for notarization |
| `SFM_WINDOWS_CERTIFICATE_PFX_BASE64`, `SFM_WINDOWS_CERTIFICATE_PASSWORD` | a code signing certificate (`.pfx`) and its password |
| `SFM_WINDOWS_PUBLISHER` | the certificate subject, exactly, as in `CN=<name>, O=<organization>, C=<country>`; the MSIX publisher must match it |

## What needs a developer account

- Google Play: a Google Play Console account. Without it, people install the APK by hand.
- iOS: the Apple Developer Program, for any install on a device, TestFlight or the App Store. Without it there is no iOS package.
- macOS: the Apple Developer Program, for Developer ID and notarization. Without it, the DMG works after the user allows the app once.
- Windows: a code signing certificate from a trusted authority, for the MSIX. Without it, the zip runs from any folder.
- Linux: nothing.

## What Linux must provide

The app uses these from the system and does not ship them. The deb declares them; with the
AppImage, install them yourself (Debian and Ubuntu names):

- GTK 3, libsecret and GStreamer 1.0: `libgtk-3-0t64` (or `libgtk-3-0`), `libsecret-1-0`,
  `libgstreamer1.0-0` and `libgstreamer-plugins-base1.0-0`. Without them the app does not start.
- Audio previews need the GStreamer good plugins (`gstreamer1.0-plugins-good`).
- Voice notes record with `parecord` and `pactl` (`pulseaudio-utils`, which also works on PipeWire)
  and encode with `ffmpeg`. Without them the app says why it cannot record.
- Videos do not play inside the app on Linux: every video player library available for Linux uses
  libmpv, distributed under the GPL, or a commercially licensed library, which the project's license
  rules exclude. The app shows the video's thumbnail and opens it with another app.

## Building a package on your machine

Run `bash apps/tool/package-<platform>.sh <version> dist` on the matching system (on Windows, in Git
Bash). Without the `SFM_*` variables the result is the unsigned package of the table above.

## The AppImage tools

`apps/tool/package-appimage.sh` downloads appimagetool and the type 2 runtime from the AppImage
project's `continuous` releases and checks their SHA-256. When the project replaces a build, packaging
stops with `changed upstream`: read what changed in the new build, then update `APPIMAGETOOL_SHA256` or
`RUNTIME_SHA256` in that script in a commit of its own.
```

Em `CONTRIBUTING.md`, uma seção nova:

```markdown
## Apps on every platform

- `make apps-platform-test`: Dart tests of `apps/shared/sfm_platform` and of the five platform projects.
- `make apps-native-test`: the native tests this machine can run; it names the ones it skips. The iOS
  and macOS project tests need `gem install --user-install --no-document xcodeproj -v 1.28.1`; the Swift
  tests need `swiftc` (Xcode or its Command Line Tools); the Windows runner tests need Visual Studio 2022
  and CMake; the Linux runner tests need `cmake` and `libgtk-3-dev`.
- `make apps-tool-test`: tests of the packaging and release scripts.
- `make apps-smoke PLATFORM=<platform>`: starts the app on a device of that platform and downloads a
  file from a plain-HTTP server on this machine.
- Packages and signing: `docs/apps/distribution.md`.
```

Em `apps/README.md`, uma seção nova:

```markdown
## Platform projects

`android/`, `ios/`, `macos/`, `windows/` and `linux/` hold only `main.dart`, the platform's
`PlatformServices`, the native project and its configuration. What the five share lives in
`shared/sfm_platform`, which has no screens. Packages and signing: `docs/apps/distribution.md`.
```

No `Makefile`, acrescente à receita `shellcheck` os caminhos `apps/tool/*.sh apps/tool/tests/*.sh apps/ios/ios/tool/*.sh apps/macos/macos/tool/*.sh`, e ao fim dos pré-requisitos de `ci` (depois dos alvos `apps-*` que o P08 tiver posto ali): `apps-platform-test apps-tool-test apps-license-check apps-native-test`.

- [ ] **Step 5: O passo do `smoke.sh`**

Acrescente ao `infra/scripts/smoke.sh`, antes de `echo "SMOKE PASS"` e com o próximo número livre no lugar de `<N>`, o passo abaixo. A criação do upload é a do passo de upload do P02 no mesmo script (linha 17 de "A verificar no início"), com um arquivo de 5 bytes, guardando o cabeçalho `Location` em `location`; o resto é exato:

```bash
echo "<N>. an upload URL is the upload's credential (the apps send no token in the background)"
# location=<Location of a new 5-byte upload, created as in the upload step of P02 above>
case "$location" in http*) ;; *) location="$api$location" ;; esac
code="$(curl -s -o /dev/null -w '%{http_code}' -I -H 'Tus-Resumable: 1.0.0' "$location")"
case "$code" in 200 | 204) ;; *) fail "HEAD of an upload URL without Authorization answered $code" ;; esac
headers="$(printf 'hello' | curl -fsS -D - -o /dev/null -X PATCH -H 'Tus-Resumable: 1.0.0' -H 'Upload-Offset: 0' \
  -H 'Content-Type: application/offset+octet-stream' --data-binary @- "$location" | tr -d '\r')" \
  || fail "PATCH of an upload URL without Authorization was refused"
grep -qi '^upload-offset: 5$' <<<"$headers" || fail "the PATCH did not finish the 5-byte upload"
grep -qi '^sfm-file-id: ..*' <<<"$headers" || fail "the final PATCH must name the created file in Sfm-File-Id"
```

O `Sfm-File-Id` no `PATCH` final e no `HEAD` de um upload concluído é do P02 parte A (Task 15 dele) e do contrato §6.2; este passo confere que a pilha real o manda.

- [ ] **Step 6: Run tests to verify they pass**

Run: `bash apps/tool/tests/attach-release.test.sh && bash apps/tool/tests/workflows.test.sh && make actionlint`
Expected: `PASS`, `PASS` e nenhum achado do actionlint.

Run (no CI, ou onde houver `shellcheck`): `make shellcheck`
Expected: nenhum aviso.

- [ ] **Step 7: Commit**

```bash
git add .github/workflows/apps-release.yml apps/tool docs/apps/distribution.md CONTRIBUTING.md apps/README.md Makefile infra/scripts/smoke.sh
git commit -s -m "ci(apps): attach the app packages to the release of a version tag"
```

- [ ] **Step 8: Ensaio da release num fork**

Nunca no repositório principal, onde uma tag publica uma versão. Num fork com o Actions ligado e sem nenhum segredo `SFM_*`:

```bash
git push fork p10-apps-platforms
git push fork p10-apps-platforms:refs/tags/v0.0.1-rc.1
gh run watch --repo <fork> "$(gh run list --repo <fork> --workflow apps-release --limit 1 --json databaseId --jq '.[0].databaseId')"
```

Expected: `android`, `macos`, `windows` e `linux` sobem os pacotes sem assinatura com os nomes de `docs/apps/distribution.md`; o log de `ios` tem a linha `package-ios: no IPA without SFM_IOS_CERTIFICATE_P12_BASE64; ...`; `attach` anexa os pacotes e o `SHA256SUMS-apps.txt` à release `v0.0.1-rc.1` criada pelo workflow do servidor. Se o fork não tiver esse workflow, `attach` falha depois de 30 minutos com `attach-release: release v0.0.1-rc.1 does not exist ...`, que também é o comportamento esperado. Depois, apague a tag e a release do fork (`gh release delete v0.0.1-rc.1 --repo <fork> --cleanup-tag --yes`).

- [ ] **Step 9: `make ci` verde**

Run: `make ci`
Expected: código 0, com os alvos do P01, os `apps-*` do P08 e `apps-platform-test`, `apps-tool-test`, `apps-license-check` e `apps-native-test`, este último dizendo quais suítes rodaram e quais pulou; o `smoke` imprime o passo `<N>. an upload URL is the upload's credential ...` e termina em `SMOKE PASS`.

---

## Pendências de interface

O que este plano precisa e o contrato não fixa, e onde ele se afasta do contrato. Cada item diz o que muda se a outra parte decidir diferente.

**Pacote a mais no workspace (contrato §6.1).** O contrato lista quatro pacotes em `apps/shared/`; este plano acrescenta o quinto, `sfm_platform`, dele, sem telas e sem dependência de `sfm_app`, com o que as cinco implementações de `PlatformServices` têm em comum. Os projetos de plataforma continuam só com `main.dart`, a sua classe de serviços, o diretório nativo e a configuração.

**Tipos do `sfm_core` (P08), contrato §6.2.** Só `core_bridge.dart` (Task 1) e os testes que constroem `UploadTask`, `DownloadTask` e `SfmNotification` dependem destas formas:

```dart
class PickedFile { const PickedFile({required String path, required String name, required int size, required DateTime modified, String? mimeType}); }
class PickedFolderEntry { const PickedFolderEntry({required String relativePath, required bool isDirectory, required int size, required DateTime modified}); }
class PickedFolder { const PickedFolder({required String path, required String name, required List<PickedFolderEntry> entries, required int skipped}); }
// IncomingShare has three forms: a file (PickedFile), a folder (PickedFolder) or text (String).
class UploadTask { const UploadTask({required String id, required String localPath, required Uri uploadUrl, required int size, required int offset, required String displayName}); }
class DownloadTask { const DownloadTask({required String id, required Uri url, required String destinationPath, required String displayName}); }
enum TransferState { queued, running, completed, failed, canceled }
class TransferUpdate { const TransferUpdate({required String taskId, required TransferState state, required int bytesDone, required int bytesTotal, String? errorCode, String? fileId}); }
class SfmNotification { const SfmNotification({required String id, required String title, required String body}); }
```

**Resolvido:** o contrato §6.2 fixa estas formas e a Task 8 do P08 as adota, com `PickedFolder.skipped`, `TransferUpdate.fileId` e a `IncomingShare` selada nas formas `IncomingFile(PickedFile)`, `IncomingFolder(PickedFolder)` e `IncomingText(String)`, que são as que `core_bridge.dart` usa.

- **Fluxo de envio (P08 e P02). Resolvido** pelo contrato §6.2 e pela Task 12 do P08. O P08 cria o upload tus (`POST /v1/uploads`, com o token de acesso e os metadados: espaço, pasta, nome, data no cliente) e entrega ao P10 a URL devolvida e o deslocamento atual. O P10 só usa essa URL, sem `Authorization`, porque ela é a credencial do upload (spec, tabela da API). Numa pasta, o P08 cria as subpastas a partir de `PickedFolderEntry.relativePath` e manda `modified` de cada arquivo como a data no cliente; é assim que estrutura e datas chegam ao servidor.
- **`Sfm-File-Id` (P02 parte A). Resolvido** pela Task 15 do P02 parte A e pelo contrato §6.2: a resposta 204 ao `PATCH` final, e a um `PATCH` no deslocamento final de um upload concluído, traz `Sfm-File-Id` e `Sfm-Version-Id` (mesmo depois que os dados temporários sumiram), e um upload concluído responde ao `HEAD` com 200, `Upload-Offset` igual ao tamanho e os mesmos cabeçalhos. É o que os passos 4 e 6 de `ResumableTransfers` e `OffsetProbe.finish` (Task 3) usam.
- **Regra de "endereço local" (P08), spec §16. Resolvido:** o `isLocalAddress` do P08 (Task 10 e Pendências 9 dele) cabe dentro do que a configuração nativa libera. A configuração nativa libera HTTP sem TLS assim: Android para qualquer endereço (quem decide é o app); iOS e macOS para endereços IP, nomes sem ponto, `.local` e os domínios `lan`, `home.arpa` e `internal` com subdomínios. Um nome como `nas.example.com` que aponta para um IP privado é bloqueado pelo ATS no iOS e no macOS, e o P08 também não o considera local.
- **Armazenamento seguro no macOS (P08). Resolvido:** o `defaultSecureStorage` do P08 (Task 10) usa `MacOsOptions(usesDataProtectionKeychain: false)`, então a Task 10 continua sem `keychain-access-groups` e o DMG roda fora da máquina que o assinou.
- **`runSfm` (P08). Resolvido:** o `runSfm` do P08 (Task 15) inicializa o binding antes de usar qualquer membro de `PlatformServices`. Os construtores do P10 não tocam canal nenhum (`live_construction_test.dart`, Task 6).
- **`AndroidPlatformServices` (P08 → P10). Resolvido:** o P10 substitui a classe mínima do P08 (Task 21 dele) pela da Task 7, com o parâmetro opcional `components`; `main.dart` continua `runSfm(AndroidPlatformServices())`. Das dependências que o P08 pôs no `apps/android/pubspec.yaml`, a Task 7 mantém `file_picker` 13.4.1 como seletor do Android (`androidFilePickers`), porque o file_selector_android lê o arquivo escolhido inteiro para a memória antes de copiá-lo (aviso do P08, Pendências 8 dele), e retira `open_file`, que passa a vir do `sfm_platform`.
- **Versões de pacotes (P08), contrato §6.4. Resolvido:** o P08 fixa `path` 1.9.1, `intl` 0.20.3, `open_file` 4.0.0, `file_picker` 13.4.1 e `flutter_lints` 6.0.0, as mesmas versões deste plano; `file_selector`, `background_downloader`, `flutter_local_notifications`, `dbus`, `xml`, `msix` e `video_player_win` o P08 não usa (linha 16 de "A verificar no início").
- **Vídeo no Windows e no Linux (P08, Task 19).** O video_player do P08 não tem implementação para Windows nem para Linux. No Windows, a Task 11 acrescenta `video_player_win` 3.3.2 (BSD-3-Clause, Media Foundation do sistema) ao projeto, e a prévia de vídeo do P08 toca. No Linux, todo reprodutor disponível usa a libmpv, que o Debian distribui sob GPL-3+, ou uma biblioteca de licença comercial: a prévia de vídeo é a miniatura e "abrir com" (P08), e `docs/apps/distribution.md` (Task 16) registra a limitação.
- **Licenças que o pub.dev não detecta (P08 e este plano).** O `html` 0.15.7, que o video_player do P08 traz, e o `console` 4.1.0, que o msix da Task 11 traz, têm o texto da licença MIT, mas o pub.dev marca os dois `license:unknown`. As linhas `html MIT` e `console MIT` de `apps/tool/license-overrides.txt` (Task 1) os classificam, com a origem citada, e o teste do verificador confere que elas existem. Os demais pacotes do grafo dos três planos dos apps saem com licença permitida no pub.dev (conferido em 2026-11-22 sobre as versões fixadas e as mais novas das dependências delas).
- **Notas de voz (P09).** O `record` 7.2.0 (BSD-3-Clause) que o P09 usa no `sfm_core` precisa, em cada plataforma: Android, `RECORD_AUDIO` no manifesto e um `ensureMicrophonePermission` de verdade (Task 7; o `AndroidPlatformServices` mínimo do P08 respondia `false`); iOS, `NSMicrophoneUsageDescription` (Task 8) e alvo mínimo 12 (o projeto usa 15.0); macOS, `com.apple.security.device.audio-input` nas duas entitlements e `NSMicrophoneUsageDescription` (Task 10) e alvo mínimo 10.15 (o projeto usa 12.0); Windows, a capacidade `microphone` do MSIX (Task 11); Linux, `parecord`, `pactl` e `ffmpeg` em tempo de execução, chamados como processos separados, que o deb recomenda (Task 13) e `docs/apps/distribution.md` documenta para o AppImage (Task 16).
- **GStreamer no Linux (P08).** O audioplayers do P08 compila e liga contra o GStreamer 1.0 no Linux (LGPL, ligação dinâmica com o do sistema): os jobs `linux` (Tasks 15 e 16) instalam `libgstreamer1.0-dev` e `libgstreamer-plugins-base1.0-dev`, e o deb depende de `libgstreamer1.0-0` e `libgstreamer-plugins-base1.0-0` e recomenda `gstreamer1.0-plugins-good`.
- **Release (P11), contrato §5. Resolvido.** O workflow do P11 cria a release nas tags `v[0-9]+.[0-9]+.[0-9]+` e `v[0-9]+.[0-9]+.[0-9]+-*`; o `apps-release` usa os mesmos dois padrões (Task 16), só anexa os pacotes e espera até 30 minutos pela release.
- **Endereço do projeto (spec §21 item 7).** `Homepage` do deb, `url` do AppStream e o mantenedor do deb (`The Syvoray File Master Authors <sfm@invalid>`, o domínio reservado `.invalid` marca que não há endereço ainda) são provisórios até o projeto ter repositório e contato definitivos.
- **`backgroundTransfers` falso no desktop. Resolvido** pelo contrato §6.2 e pela Task 12 do P08, que envia dentro do app quando a capacidade é falsa. As três classes de desktop implementam `BackgroundTransfers` por inteiro, mas o sistema não mantém a transferência depois de o app fechar; o que não terminou é retomado do deslocamento do servidor na abertura seguinte.
- **Microfone no Windows e no Linux. Resolvido:** `ensureMicrophonePermission` devolve `true` ali (não há pergunta do sistema para um app de desktop fora de sandbox); se a privacidade do Windows bloquear o microfone, ou faltar `parecord` no Linux, o gravador do P09 recebe o erro ao abrir o dispositivo e o mostra (`notesMicFailed`, Tasks 8 e 12 do P09).

## Fora do escopo deste plano

- Telas e textos de interface: o aviso de HTTP em rede local, a tela de transferências, o gravador de voz e o que fazer com um compartilhamento recebido são do P08 e do P09. Os textos deste plano são os das notificações do plugin de transferência e os dos recursos nativos (permissões, menu, extensão de compartilhamento).
- Enviar às lojas (Google Play Console, App Store Connect, TestFlight, Microsoft Store): o plano produz os pacotes certos para cada uma, mas o envio exige as contas da spec §21 item 6 e é manual.
- Atualização automática dentro do app (Sparkle, AppImageUpdate, App Installer do Windows).
- Assinatura GPG do deb e do AppImage e um repositório apt: a release publica o SHA-256 de cada pacote.
- Flatpak, Snap, Linux e Windows em ARM64 e a plataforma web.
- Vídeo dentro do app no Linux: nenhum reprodutor para Linux cumpre a regra de licença (spec §4); o app mostra a miniatura e abre o vídeo com outro programa (P08, Task 19).
- Pasta inteira no celular: o Android não compartilha pastas e o seletor do iOS não devolve uma árvore com datas; `pickFolder` devolve `null` e `folderUpload` é falso nos dois.
- Transferências do desktop com o app fechado: não há serviço do sistema que as mantenha; a retomada na abertura seguinte é o que o plano entrega.
- No iOS, transferências depois de o usuário forçar o fechamento do app: o sistema cancela as sessões em segundo plano nesse caso; elas recomeçam do deslocamento do servidor quando o app abre de novo.
- Testes em aparelhos físicos e em versões antigas dos sistemas: o CI usa o emulador Android API 34, o simulador iOS mais novo do runner `macos-26` e os runners `windows-2025` e `ubuntu-24.04`.
- Identidade visual: os ícones são os do template do Flutter até o P08 entregar os definitivos.
