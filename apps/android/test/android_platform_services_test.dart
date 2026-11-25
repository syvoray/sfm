// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:file_picker/file_picker.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_android/android_platform_services.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_platform/testing.dart';

void main() {
  test('constructing the live services needs no binding', () {
    expect(AndroidPlatformServices.new, returnsNormally);
  });

  test('Android shares in, transfers in the background and offers no folders', () {
    final services = AndroidPlatformServices(components: fakeMobileComponents());
    final c = services.capabilities;
    expect(services.platform, SfmPlatform.android);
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

  test('Android picks through file_picker and drops what it could not copy', () async {
    final dir = Directory.systemTemp.createTempSync('sfm-android-pick-');
    addTearDown(() => dir.deleteSync(recursive: true));
    final video = File('${dir.path}/video.mp4')..writeAsStringSync('12345');
    final pickers = androidFilePickers(
      pickMany: () async => [video.path, null],
      pickOne: () async => video.path,
    );
    expect(
      (await pickers.pickFiles(allowMultiple: true)).map((f) => (f.path, f.name, f.size)).toList(),
      [(video.path, 'video.mp4', 5)],
    );
    expect((await pickers.pickFiles(allowMultiple: false)).single.name, 'video.mp4');
  });

  test('the live services take the paths file_picker copied and delete them after use', () async {
    final dir = Directory.systemTemp.createTempSync('sfm-android-live-');
    addTearDown(() => dir.deleteSync(recursive: true));
    final photo = File('${dir.path}/photo.jpg')..writeAsStringSync('123');
    final note = File('${dir.path}/note.txt')..writeAsStringSync('1');
    final original = FilePickerPlatform.instance;
    addTearDown(() => FilePickerPlatform.instance = original);
    FilePickerPlatform.instance = _FakeFilePicker(
      many: [_Pick(photo.uri), _Pick(Uri.parse('content://media/external/file/7'))],
      one: _Pick(note.uri),
    );
    final services = AndroidPlatformServices();
    expect(
      (await services.pickFiles()).map((f) => (f.path, f.name, f.size, f.temporary)).toList(),
      [(photo.path, 'photo.jpg', 3, true)],
    );
    expect(
      (await services.pickFiles(allowMultiple: false)).map((f) => (f.path, f.temporary)).toList(),
      [(note.path, true)],
    );
  });

  test('the services use the components they are given', () async {
    final dir = Directory.systemTemp.createTempSync('sfm-android-given-');
    addTearDown(() => dir.deleteSync(recursive: true));
    final note = File('${dir.path}/note.txt')..writeAsStringSync('1');
    final services = AndroidPlatformServices(
      components: fakeMobileComponents(
        pickers: androidFilePickers(pickMany: () async => [note.path], pickOne: () async => null),
      ),
    );
    expect((await services.pickFiles()).map((f) => (f.path, f.temporary)).toList(), [
      (note.path, false),
    ]);
  });
}

/// file_picker's platform side, answering every pick with the same files.
class _FakeFilePicker extends FilePickerPlatform {
  _FakeFilePicker({required this.many, required this.one});

  final List<PlatformFile> many;
  final PlatformFile? one;

  @override
  Future<List<PlatformFile>> pickFiles({
    String? dialogTitle,
    String? initialDirectory,
    FileType type = FileType.any,
    List<String>? allowedExtensions,
    Function(FilePickerStatus)? onFileLoading,
    int compressionQuality = 0,
    AndroidOptions androidOptions = const AndroidOptions(),
    DarwinOptions darwinOptions = const DarwinOptions(),
    WindowsOptions windowsOptions = const WindowsOptions(),
    LinuxOptions linuxOptions = const LinuxOptions(),
    WebOptions webOptions = const WebOptions(),
  }) async => many;

  @override
  Future<PlatformFile?> pickFile({
    String? dialogTitle,
    String? initialDirectory,
    FileType type = FileType.any,
    List<String>? allowedExtensions,
    Function(FilePickerStatus)? onFileLoading,
    int compressionQuality = 0,
    AndroidOptions androidOptions = const AndroidOptions(),
    DarwinOptions darwinOptions = const DarwinOptions(),
    WindowsOptions windowsOptions = const WindowsOptions(),
    LinuxOptions linuxOptions = const LinuxOptions(),
    WebOptions webOptions = const WebOptions(),
  }) async => one;
}

/// A pick as the channel reports it: a file URI when file_picker copied the document, its path
/// null otherwise. The services never read the contents.
final class _Pick extends PlatformFile {
  _Pick(this.uri);

  @override
  final Uri uri;

  @override
  String get name => uri.pathSegments.last;

  @override
  int? lengthSync() => null;

  @override
  Future<int?> length() async => null;

  // Never is a subtype of cross_file's XFile and of the byte types, which this app does not name.
  @override
  Never get xFile => throw UnimplementedError();

  @override
  Never readAsBytes() => throw UnimplementedError();

  @override
  Never readAsByteStream() => throw UnimplementedError();
}
