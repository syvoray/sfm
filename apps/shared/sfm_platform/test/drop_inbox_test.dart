// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:sfm_platform/sfm_platform.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  late Directory dir;
  setUp(() => dir = Directory.systemTemp.createTempSync('sfm-drop-'));
  tearDown(() => dir.deleteSync(recursive: true));

  Future<void> drop(List<String> paths) => messenger.handlePlatformMessage(
    nativeChannelName,
    const StandardMethodCodec().encodeMethodCall(MethodCall('filesDropped', {'paths': paths})),
    (_) {},
  );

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

  test('links and folders that cannot be read are left out; start twice listens once', () async {
    final folder = Directory(p.join(dir.path, 'Docs'))..createSync();
    final locked = Directory(p.join(dir.path, 'Locked'))..createSync();
    final file = File(p.join(dir.path, 'a.pdf'))..writeAsStringSync('1');
    final link = Link(p.join(dir.path, 'alias'))..createSync(folder.path);
    final inbox =
        DropInbox(
            SfmNativeChannel(),
            walk: (path) => path == locked.path
                ? throw FileSystemException('cannot list', path)
                : walkFolder(path),
          )
          ..start()
          ..start();
    final received = await collect(inbox, () => drop([link.path, locked.path, file.path]));
    expect(received.single.map((i) => (i as ShareFile).file.name), ['a.pdf']);
  }, skip: Platform.isWindows ? 'creating links needs developer mode on Windows' : false);
}
