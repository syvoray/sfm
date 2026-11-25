// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:open_file/open_file.dart';
import 'package:path/path.dart' as p;
import 'package:sfm_core/platform.dart';
import 'package:sfm_platform/sfm_platform.dart';
import 'package:sfm_platform/src/core_bridge.dart';
import 'package:sfm_platform/testing.dart';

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
    nativeChannelName,
    const StandardMethodCodec().encodeMethodCall(MethodCall(method, arguments)),
    (_) {},
  );

  test('desktop capabilities', () {
    for (final platform in [SfmPlatform.macos, SfmPlatform.windows, SfmPlatform.linux]) {
      final c = DesktopPlatformServices(platform, fakeDesktopComponents(platform)).capabilities;
      expect(
        (
          c.dragAndDrop,
          c.folderUpload,
          c.backgroundTransfers,
          c.shareIntake,
          c.revealInFileManager,
          c.saveAs,
        ),
        (true, true, false, false, true, true),
        reason: '$platform',
      );
    }
  });

  test('a dropped folder reaches incomingShares as a PickedFolder', () async {
    final folder = Directory(p.join(dir.path, 'Docs'))..createSync();
    File(p.join(folder.path, 'a.txt')).writeAsStringSync('x');
    final services = DesktopPlatformServices(
      SfmPlatform.linux,
      fakeDesktopComponents(SfmPlatform.linux),
    );
    final next = services.incomingShares.first;
    await fromNative('filesDropped', {
      'paths': [folder.path],
    });
    final share = shareItemOf((await next).single) as ShareFolder;
    expect(share.folder.name, 'Docs');
    expect(share.folder.entries.map((e) => e.relativePath), ['a.txt']);
  });

  test('the File menu command opens the picker and sends the files', () async {
    final file = File(p.join(dir.path, 'a.pdf'))..writeAsStringSync('12345');
    final pickers = FilePickers(openFiles: () async => [file.path]);
    final services = DesktopPlatformServices(
      SfmPlatform.macos,
      fakeDesktopComponents(SfmPlatform.macos, pickers: pickers),
    );
    final next = services.incomingShares.first;
    await fromNative('menuCommand', {'command': 'upload_files'});
    expect((shareItemOf((await next).single) as ShareFile).file.name, 'a.pdf');
  });

  // A plain test with the binding initialized: a testWidgets never ends once a broadcast stream
  // added a keyboard handler in its onListen (seen with a hand-written controller too).
  test('Ctrl+O and Ctrl+Shift+O send the same commands on Windows and Linux', () async {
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
        opener: FileOpener(
          open: (path) async {
            opened.add(path);
            return OpenResult();
          },
        ),
      ),
    );
    expect(await services.pickSaveLocation('a.pdf'), 'C:\\Users\\ana\\Downloads\\a.pdf');
    await services.revealInFileManager('C:\\data\\a.pdf');
    await services.openWith('C:\\data\\a.pdf');
    expect(revealer.revealed, ['C:\\data\\a.pdf']);
    expect(opened, ['C:\\data\\a.pdf']);
  });

  test('the microphone is asked natively on macOS only', () async {
    expect(
      await DesktopPlatformServices(
        SfmPlatform.windows,
        fakeDesktopComponents(SfmPlatform.windows),
      ).ensureMicrophonePermission(),
      isTrue,
    );
    expect(calls, isEmpty);
    expect(
      await DesktopPlatformServices(
        SfmPlatform.macos,
        fakeDesktopComponents(SfmPlatform.macos),
      ).ensureMicrophonePermission(),
      isTrue,
    );
    expect(calls.single.method, 'requestMicrophone');
  });

  test('notify shows the notification on the desktop too', () async {
    final components = fakeDesktopComponents(SfmPlatform.linux);
    await DesktopPlatformServices(
      SfmPlatform.linux,
      components,
    ).notify(SfmNotification(id: 'upload:abd', title: 'Upload failed', body: 'b.pdf'));
    final backend = components.notifier.backend as FakeNotificationBackend;
    expect(backend.shown, [(2069147791, 'Upload failed', 'b.pdf')]);
  });

  test('a picked folder, the folder command and a canceled pick', () async {
    final folder = Directory(p.join(dir.path, 'Docs'))..createSync();
    File(p.join(folder.path, 'a.txt')).writeAsStringSync('x');
    var folders = 0;
    final pickers = FilePickers(
      openFiles: () async => const [],
      directory: () async => folders++ == 0 ? folder.path : null,
    );
    final services = DesktopPlatformServices(
      SfmPlatform.macos,
      fakeDesktopComponents(SfmPlatform.macos, pickers: pickers),
    );
    expect((await services.pickFolder())!.entries.single.relativePath, 'a.txt');
    expect(await services.pickFolder(), isNull);
    final received = <List<IncomingShare>>[];
    services.incomingShares.listen(received.add);
    await fromNative('menuCommand', {'command': 'upload_files'}); // canceled: nothing
    folders = 0;
    await fromNative('menuCommand', {'command': 'upload_folder'});
    await fromNative('menuCommand', {'command': 'something_else'});
    // The folder is walked on the disk.
    for (var i = 0; i < 200 && received.isEmpty; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(received, hasLength(1));
    expect((shareItemOf(received.single.single) as ShareFolder).folder.name, 'Docs');
  });

  test('on Windows and Linux the commands come from the shortcuts, not the native menu', () async {
    var asked = 0;
    final services = DesktopPlatformServices(
      SfmPlatform.linux,
      fakeDesktopComponents(
        SfmPlatform.linux,
        pickers: FilePickers(
          openFiles: () async {
            asked++;
            return const [];
          },
        ),
      ),
    );
    services.incomingShares.listen((_) {});
    await fromNative('menuCommand', {'command': 'upload_files'});
    await Future<void>.delayed(Duration.zero);
    expect(asked, 0);
    await simulateKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await simulateKeyDownEvent(LogicalKeyboardKey.keyO);
    await simulateKeyUpEvent(LogicalKeyboardKey.keyO);
    await simulateKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await Future<void>.delayed(Duration.zero);
    expect(asked, 1);
  });

  test('Alt or Meta with Ctrl+O is not a command, nor a key release', () async {
    final commands = <String>[];
    final subscription = DesktopShortcuts().commands.listen(commands.add);
    for (final modifier in [LogicalKeyboardKey.altLeft, LogicalKeyboardKey.metaLeft]) {
      await simulateKeyDownEvent(LogicalKeyboardKey.controlLeft);
      await simulateKeyDownEvent(modifier);
      await simulateKeyDownEvent(LogicalKeyboardKey.keyO);
      await simulateKeyUpEvent(LogicalKeyboardKey.keyO);
      await simulateKeyUpEvent(modifier);
      await simulateKeyUpEvent(LogicalKeyboardKey.controlLeft);
    }
    await simulateKeyDownEvent(LogicalKeyboardKey.keyP);
    await simulateKeyUpEvent(LogicalKeyboardKey.keyP);
    expect(commands, isEmpty);
    // A shortcut goes no further into the app; plain typing does.
    await simulateKeyDownEvent(LogicalKeyboardKey.controlLeft);
    expect(await simulateKeyDownEvent(LogicalKeyboardKey.keyO), isTrue);
    await simulateKeyUpEvent(LogicalKeyboardKey.keyO);
    await simulateKeyUpEvent(LogicalKeyboardKey.controlLeft);
    expect(await simulateKeyDownEvent(LogicalKeyboardKey.keyO), isFalse);
    await simulateKeyUpEvent(LogicalKeyboardKey.keyO);
    expect(commands, ['upload_files']);
    await subscription.cancel();
  });
}
