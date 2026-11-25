// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:open_file/open_file.dart';
import 'package:sfm_core/platform.dart';

import '../desktop_platform_services.dart';
import '../desktop_shortcuts.dart';
import '../drop_inbox.dart';
import '../file_opener.dart';
import '../file_pickers.dart';
import '../file_revealer.dart';
import '../local_notifier.dart';
import '../mobile_platform_services.dart';
import '../native_channel.dart';
import '../transfers/offset_probe.dart';
import '../transfers/resumable_transfers.dart';
import '../transfers/transfer_engine.dart';

class FakeTransferEngine implements TransferEngine {
  final uploads = <EngineUpload>[];
  final downloads = <EngineDownload>[];
  final cancelled = <String>[];
  var started = 0;
  final _events = StreamController<EngineEvent>.broadcast(sync: true);

  /// What enqueue answers: false as an engine that refuses the task.
  var accepts = true;

  /// What enqueue throws instead of answering, as a platform error.
  Exception? enqueueError;

  /// The tasks it holds, by task id: those it took, until a final status of theirs is emitted or
  /// they are canceled. A test adds the tasks of a process before this one.
  final held = <String, String>{};

  void emit(EngineEvent event) {
    if (event case EngineStatus(
      state: EngineState.complete ||
          EngineState.failed ||
          EngineState.notFound ||
          EngineState.canceled,
    )) {
      held.remove(event.taskId);
    }
    _events.add(event);
  }

  @override
  Future<void> start() async => started++;
  @override
  Future<bool> enqueueUpload(EngineUpload upload) async {
    uploads.add(upload);
    return _take(upload.taskId, upload.metaData);
  }

  @override
  Future<bool> enqueueDownload(EngineDownload download) async {
    downloads.add(download);
    return _take(download.taskId, download.metaData);
  }

  bool _take(String taskId, String metaData) {
    if (enqueueError case final error?) {
      throw error;
    }
    if (accepts) {
      held[taskId] = metaData;
    }
    return accepts;
  }

  @override
  Future<bool> cancel(String taskId) async {
    cancelled.add(taskId);
    return held.remove(taskId) != null;
  }

  @override
  Future<List<EngineTask>> liveTasks() async => [
    for (final MapEntry(:key, :value) in held.entries) EngineTask(key, value),
  ];

  @override
  Stream<EngineEvent> get events => _events.stream;
}

/// Answers from queues filled by the test, in order.
class FakeOffsetProbe implements OffsetProbe {
  final offsets = <TusOffset>[];
  final finishes = <String?>[];

  /// The next calls that do not answer (TusProbeException), before the queues are read.
  var silentOffsets = 0;
  var silentFinishes = 0;
  final probed = <Uri>[];
  final finished = <(Uri, int)>[];

  @override
  Future<TusOffset> offset(Uri uploadUrl) async {
    probed.add(uploadUrl);
    if (silentOffsets > 0) {
      silentOffsets--;
      throw const TusProbeException('no answer');
    }
    return offsets.removeAt(0);
  }

  @override
  Future<String?> finish(Uri uploadUrl, int size) async {
    finished.add((uploadUrl, size));
    if (silentFinishes > 0) {
      silentFinishes--;
      throw const TusProbeException('no answer');
    }
    return finishes.removeAt(0);
  }
}

/// Lets queued microtasks and zero-length timers run.
Future<void> settle() async {
  for (var i = 0; i < 20; i++) {
    await Future<void>.delayed(Duration.zero);
  }
}

class FakeNotificationBackend implements NotificationBackend {
  /// [answer], when given, is the user's answer to the prompt, which may never come.
  FakeNotificationBackend({this.allowed = true, this.answer});
  final bool allowed;
  final Future<bool>? answer;
  var initialized = 0;
  var asked = 0;
  final shown = <(int, String, String)>[];
  @override
  Future<void> initialize() async => initialized++;
  @override
  Future<bool> requestPermission() {
    asked++;
    return answer ?? Future.value(allowed);
  }

  @override
  Future<void> show(int id, String title, String body) async => shown.add((id, title, body));
}

class RecordingRevealer implements FileRevealer {
  final revealed = <String>[];

  @override
  Future<void> reveal(String path) async => revealed.add(path);
}

/// Pickers the user always cancels.
FilePickers _cancelingPickers() => FilePickers(
  openFiles: () async => const [],
  openFile: () async => null,
  directory: () async => null,
  saveLocation: (_) async => null,
);

ResumableTransfers _fakeTransfers() => ResumableTransfers(
  engine: FakeTransferEngine(),
  probe: FakeOffsetProbe(),
  backoff: (_) => Duration.zero,
);

MobileComponents fakeMobileComponents({FilePickers? pickers, FileOpener? opener}) =>
    MobileComponents(
      channel: SfmNativeChannel(),
      pickers: pickers ?? _cancelingPickers(),
      transfers: _fakeTransfers(),
      notifier: LocalNotifier(backend: FakeNotificationBackend()),
      opener: opener ?? FileOpener(open: (_) async => OpenResult()),
    );

DesktopComponents fakeDesktopComponents(
  SfmPlatform platform, {
  FilePickers? pickers,
  FileOpener? opener,
  FileRevealer? revealer,
}) {
  final channel = SfmNativeChannel();
  return DesktopComponents(
    channel: channel,
    pickers: pickers ?? _cancelingPickers(),
    transfers: _fakeTransfers(),
    notifier: LocalNotifier(backend: FakeNotificationBackend()),
    opener: opener ?? FileOpener(open: (_) async => OpenResult()),
    revealer: revealer ?? RecordingRevealer(),
    drops: DropInbox(channel),
    shortcuts: platform == SfmPlatform.macos ? null : DesktopShortcuts(),
  );
}
