// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter/services.dart';
import 'package:sfm_core/platform.dart';

import 'core_bridge.dart';
import 'core_transfers.dart';
import 'file_opener.dart';
import 'file_pickers.dart';
import 'local_notifier.dart';
import 'native_channel.dart';
import 'platform_strings.dart';
import 'share_inbox.dart';
import 'transfers/offset_probe.dart';
import 'transfers/plugin_transfer_engine.dart';
import 'transfers/resumable_transfers.dart';
import 'transfers/transfer_journal.dart';

/// What the mobile services are made of.
class MobileComponents {
  const MobileComponents({
    required this.channel,
    required this.pickers,
    required this.transfers,
    required this.notifier,
    required this.opener,
    this.picksAreCopies = false,
  });

  /// The real implementations. Touches no platform channel. pickers defaults to FilePickers()
  /// (file_selector); Android passes its own, over file_picker (Task 7), whose picks are copies.
  factory MobileComponents.live({FilePickers? pickers, bool picksAreCopies = false}) {
    final strings = platformStrings();
    return MobileComponents(
      channel: SfmNativeChannel(),
      pickers: pickers ?? FilePickers(),
      transfers: ResumableTransfers(
        engine: PluginTransferEngine(texts: transferTexts(strings)),
        probe: OffsetProbe(),
        journal: FileTransferJournal.appSupport(),
      ),
      notifier: LocalNotifier(backend: PluginNotificationBackend(strings: strings)),
      opener: FileOpener(),
      picksAreCopies: picksAreCopies,
    );
  }

  final SfmNativeChannel channel;
  final FilePickers pickers;
  final ResumableTransfers transfers;
  final LocalNotifier notifier;
  final FileOpener opener;

  /// The pickers hand copies the app made in its cache (P08's PickedFile.temporary): the
  /// transfer manager deletes them once their upload ends.
  final bool picksAreCopies;
}

/// Android and iOS: share sheet in, background transfers, no folders, no "save as", no reveal.
class MobilePlatformServices implements PlatformServices {
  MobilePlatformServices(this._platform, this._components);

  final SfmPlatform _platform;
  final MobileComponents _components;
  late final _shares = ShareInbox(_components.channel);
  late final _transfers = CoreBackgroundTransfers(_components.transfers, _components.notifier);
  late final Stream<List<IncomingShare>> _incoming = _startShares();

  @override
  SfmPlatform get platform => _platform;

  @override
  PlatformCapabilities get capabilities => const PlatformCapabilities(
    dragAndDrop: false,
    folderUpload: false,
    backgroundTransfers: true,
    shareIntake: true,
    revealInFileManager: false,
    saveAs: false,
  );

  /// The first listen drains what was shared before the app was ready.
  @override
  Stream<List<IncomingShare>> get incomingShares => _incoming;

  Stream<List<IncomingShare>> _startShares() {
    unawaited(_startQuietly());
    // The native side copied each shared file into the app's cache or app group: a copy to delete
    // once uploaded.
    return _shares.batches.map(
      (batch) => [for (final item in batch) toIncomingShare(item, temporary: true)],
    );
  }

  /// A first drain that fails leaves the shares on the native side, for its next nudge.
  Future<void> _startQuietly() async {
    try {
      await _shares.start();
    } on PlatformException {
      // Drained again when the native side says shares are available.
    }
  }

  @override
  Future<List<PickedFile>> pickFiles({bool allowMultiple = true}) async => [
    for (final file in await _components.pickers.pickFiles(allowMultiple: allowMultiple))
      toPickedFile(file, temporary: _components.picksAreCopies),
  ];

  @override
  Future<PickedFolder?> pickFolder() async => null;

  @override
  Future<String?> pickSaveLocation(String suggestedName) async => null;

  @override
  Future<void> openWith(String localPath) => _components.opener.open(localPath);

  @override
  Future<void> revealInFileManager(String localPath) async =>
      throw UnsupportedError('no file manager to reveal a file in on ${_platform.name}');

  @override
  BackgroundTransfers get backgroundTransfers => _transfers;

  @override
  Future<bool> ensureMicrophonePermission() => _components.channel.requestMicrophone();

  @override
  Future<void> notify(SfmNotification notification) =>
      _components.notifier.show(notificationFrom(notification));
}
