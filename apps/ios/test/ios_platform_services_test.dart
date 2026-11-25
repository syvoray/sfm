// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:file_selector_platform_interface/file_selector_platform_interface.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_ios/ios_platform_services.dart';
import 'package:sfm_platform/sfm_platform.dart';
import 'package:sfm_platform/testing.dart';

void main() {
  test('constructing the live services needs no binding', () {
    expect(IosPlatformServices.new, returnsNormally);
  });

  test('iOS shares in, transfers in the background and offers no folders', () {
    final services = IosPlatformServices(components: fakeMobileComponents());
    final c = services.capabilities;
    expect(services.platform, SfmPlatform.ios);
    expect(
      (
        c.dragAndDrop,
        c.folderUpload,
        c.backgroundTransfers,
        c.shareIntake,
        c.revealInFileManager,
        c.saveAs,
      ),
      (false, false, true, true, false, false),
    );
  });

  test(
    'the live services take the copies the document picker made and delete them after use',
    () async {
      final dir = Directory.systemTemp.createTempSync('sfm-ios-live-');
      addTearDown(() => dir.deleteSync(recursive: true));
      final photo = File('${dir.path}/photo.jpg')..writeAsStringSync('123');
      final note = File('${dir.path}/note.txt')..writeAsStringSync('1');
      final original = FileSelectorPlatform.instance;
      addTearDown(() => FileSelectorPlatform.instance = original);
      FileSelectorPlatform.instance = _FakeFileSelector(many: [photo.path], one: note.path);
      final services = IosPlatformServices();
      expect(
        (await services.pickFiles()).map((f) => (f.path, f.name, f.size, f.temporary)).toList(),
        [(photo.path, 'photo.jpg', 3, true)],
      );
      expect(
        (await services.pickFiles(allowMultiple: false)).map((f) => (f.path, f.temporary)).toList(),
        [(note.path, true)],
      );
    },
  );

  test('the services use the components they are given', () async {
    final dir = Directory.systemTemp.createTempSync('sfm-ios-given-');
    addTearDown(() => dir.deleteSync(recursive: true));
    final note = File('${dir.path}/note.txt')..writeAsStringSync('1');
    final services = IosPlatformServices(
      components: fakeMobileComponents(
        pickers: FilePickers(openFiles: () async => [note.path], openFile: () async => null),
      ),
    );
    expect((await services.pickFiles()).map((f) => (f.path, f.temporary)).toList(), [
      (note.path, false),
    ]);
  });
}

/// file_selector's platform side, answering every pick with the same files.
class _FakeFileSelector extends FileSelectorPlatform {
  _FakeFileSelector({required this.many, required this.one});

  final List<String> many;
  final String one;

  @override
  Future<List<XFile>> openFiles({
    List<XTypeGroup>? acceptedTypeGroups,
    String? initialDirectory,
    String? confirmButtonText,
  }) async => [for (final path in many) XFile(path)];

  @override
  Future<XFile?> openFile({
    List<XTypeGroup>? acceptedTypeGroups,
    String? initialDirectory,
    String? confirmButtonText,
  }) async => XFile(one);
}
