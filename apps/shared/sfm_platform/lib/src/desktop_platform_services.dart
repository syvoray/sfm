// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:sfm_core/platform.dart';

import 'buffered_broadcast.dart';
import 'core_bridge.dart';
import 'core_transfers.dart';
import 'desktop_shortcuts.dart';
import 'drop_inbox.dart';
import 'file_opener.dart';
import 'file_pickers.dart';
import 'file_revealer.dart';
import 'local_notifier.dart';
import 'models.dart';
import 'native_channel.dart';
import 'platform_strings.dart';
import 'transfers/offset_probe.dart';
import 'transfers/plugin_transfer_engine.dart';
import 'transfers/resumable_transfers.dart';
import 'transfers/transfer_journal.dart';

/// What the desktop services are made of.
class DesktopComponents {
  const DesktopComponents({
    required this.channel,
    required this.pickers,
    required this.transfers,
    required this.notifier,
    required this.opener,
    required this.revealer,
    required this.drops,
    this.shortcuts,
  });

  /// macOS and Windows reveal through the native channel, Linux over D-Bus; Windows and Linux
  /// get DesktopShortcuts, macOS uses its native menu. Touches no platform channel.
  factory DesktopComponents.live(SfmPlatform platform) {
    final strings = platformStrings();
    final channel = SfmNativeChannel();
    return DesktopComponents(
      channel: channel,
      pickers: FilePickers(),
      transfers: ResumableTransfers(
        engine: PluginTransferEngine(texts: transferTexts(strings)),
        probe: OffsetProbe(),
        journal: FileTransferJournal.appSupport(),
      ),
      notifier: LocalNotifier(backend: PluginNotificationBackend(strings: strings)),
      opener: FileOpener(),
      revealer: platform == SfmPlatform.linux ? LinuxRevealer() : ChannelRevealer(channel),
      drops: DropInbox(channel),
      shortcuts: platform == SfmPlatform.macos ? null : DesktopShortcuts(),
    );
  }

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
/// Transfers go on while the app is open, minimized too; those a closed app left unfinished
/// resume from the server's offset when it opens again, so backgroundTransfers is false.
class DesktopPlatformServices implements PlatformServices {
  DesktopPlatformServices(this._platform, this._components);

  final SfmPlatform _platform;
  final DesktopComponents _components;
  late final _transfers = CoreBackgroundTransfers(_components.transfers, _components.notifier);
  final _incoming = BufferedBroadcast<List<IncomingShare>>();
  var _listening = false;

  @override
  SfmPlatform get platform => _platform;

  @override
  PlatformCapabilities get capabilities => const PlatformCapabilities(
    dragAndDrop: true,
    folderUpload: true,
    backgroundTransfers: false,
    shareIntake: false,
    revealInFileManager: true,
    saveAs: true,
  );

  /// The first access starts the drops and the commands (the File menu on macOS, the shortcuts
  /// on Windows and Linux).
  @override
  Stream<List<IncomingShare>> get incomingShares {
    if (!_listening) {
      _listening = true;
      final drops = _components.drops..start();
      drops.batches.listen(_deliver);
      final commands = _platform == SfmPlatform.macos
          ? _components.channel.menuCommands
          : _components.shortcuts?.commands;
      commands?.listen((command) => unawaited(_command(command)));
    }
    return _incoming.stream;
  }

  void _deliver(List<ShareItem> items) =>
      _incoming.add([for (final item in items) toIncomingShare(item)]);

  /// upload_files and upload_folder open their pickers; a cancel sends nothing.
  Future<void> _command(String command) async {
    switch (command) {
      case 'upload_files':
        final files = await _components.pickers.pickFiles(allowMultiple: true);
        if (files.isNotEmpty) {
          _deliver([for (final file in files) ShareFile(file)]);
        }
      case 'upload_folder':
        if (await _components.pickers.pickFolder() case final folder?) {
          _deliver([ShareFolder(folder)]);
        }
    }
  }

  @override
  Future<List<PickedFile>> pickFiles({bool allowMultiple = true}) async => [
    for (final file in await _components.pickers.pickFiles(allowMultiple: allowMultiple))
      toPickedFile(file),
  ];

  @override
  Future<PickedFolder?> pickFolder() async => switch (await _components.pickers.pickFolder()) {
    final scan? => toPickedFolder(scan),
    null => null,
  };

  @override
  Future<String?> pickSaveLocation(String suggestedName) =>
      _components.pickers.pickSaveLocation(suggestedName);

  @override
  Future<void> openWith(String localPath) => _components.opener.open(localPath);

  @override
  Future<void> revealInFileManager(String localPath) => _components.revealer.reveal(localPath);

  @override
  BackgroundTransfers get backgroundTransfers => _transfers;

  /// macOS asks natively; Windows and Linux have no system question for an unsandboxed desktop
  /// app (a microphone blocked by Windows' privacy settings reaches P09's recorder as its error).
  @override
  Future<bool> ensureMicrophonePermission() async =>
      _platform != SfmPlatform.macos || await _components.channel.requestMicrophone();

  @override
  Future<void> notify(SfmNotification notification) =>
      _components.notifier.show(notificationFrom(notification));
}
