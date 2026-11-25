// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import '../../platform.dart';

/// No drag and drop, no folders, transfers in the app, shares taken in, no file manager, no
/// save-as: a phone that does the least.
const PlatformCapabilities fakeCapabilities = PlatformCapabilities(
  dragAndDrop: false,
  folderUpload: false,
  backgroundTransfers: false,
  shareIntake: true,
  revealInFileManager: false,
  saveAs: false,
);

/// PlatformServices for tests: scripted picks and recorded calls.
class FakePlatformServices implements PlatformServices {
  FakePlatformServices({this.platform = SfmPlatform.android, this.capabilities = fakeCapabilities});

  @override
  final SfmPlatform platform;

  @override
  PlatformCapabilities capabilities;

  /// Each pickFiles() takes the first; none left gives [].
  final List<List<PickedFile>> pickFilesResults = [];

  /// What the next pickFolder() returns (once); null is a cancel.
  PickedFolder? nextFolder;

  /// What the next pickSaveLocation() returns (once); null is a cancel.
  String? nextSaveLocation;

  final List<String> openedWith = [];
  final List<String> revealed = [];
  final List<SfmNotification> notifications = [];

  /// What ensureMicrophonePermission() answers.
  bool microphoneAllowed = true;

  @override
  final FakeBackgroundTransfers backgroundTransfers = FakeBackgroundTransfers();

  final StreamController<List<IncomingShare>> _shares = StreamController.broadcast();

  /// Delivered on incomingShares.
  void share(List<IncomingShare> items) => _shares.add(List.unmodifiable(items));

  @override
  Stream<List<IncomingShare>> get incomingShares => _shares.stream;

  @override
  Future<List<PickedFile>> pickFiles({bool allowMultiple = true}) async =>
      pickFilesResults.isEmpty ? const [] : pickFilesResults.removeAt(0);

  @override
  Future<PickedFolder?> pickFolder() async {
    final folder = nextFolder;
    nextFolder = null;
    return folder;
  }

  @override
  Future<String?> pickSaveLocation(String suggestedName) async {
    final location = nextSaveLocation;
    nextSaveLocation = null;
    return location;
  }

  @override
  Future<void> openWith(String localPath) async => openedWith.add(localPath);

  @override
  Future<void> revealInFileManager(String localPath) async => revealed.add(localPath);

  @override
  Future<bool> ensureMicrophonePermission() async => microphoneAllowed;

  @override
  Future<void> notify(SfmNotification notification) async => notifications.add(notification);
}

/// BackgroundTransfers for tests: records what was enqueued and canceled; emit plays updates.
class FakeBackgroundTransfers implements BackgroundTransfers {
  final List<UploadTask> uploads = [];
  final List<DownloadTask> downloads = [];
  final List<String> canceled = [];
  final StreamController<TransferUpdate> _updates = StreamController.broadcast();

  /// Delivered on updates.
  void emit(TransferUpdate update) => _updates.add(update);

  @override
  Future<void> enqueueUpload(UploadTask task) async => uploads.add(task);

  @override
  Future<void> enqueueDownload(DownloadTask task) async => downloads.add(task);

  @override
  Stream<TransferUpdate> get updates => _updates.stream;

  @override
  Future<void> cancel(String taskId) async => canceled.add(taskId);
}
