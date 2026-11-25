// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// The real video and audio previews over fake player platforms: what the Android plugins report
// for a file they can play, and for one they cannot.

import 'dart:async';

import 'package:audioplayers/audioplayers.dart' show AudioLogLevel, AudioLogger;
import 'package:audioplayers_platform_interface/audioplayers_platform_interface.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_app/src/router.dart';
import 'package:video_player_platform_interface/video_player_platform_interface.dart';

import 'support/harness.dart';

class _FakeVideoPlatform extends VideoPlayerPlatform {
  _FakeVideoPlatform({this.fail = false});

  final bool fail;
  bool playing = false;
  final calls = <String>[];

  @override
  Future<void> init() async {}

  @override
  Future<int?> createWithOptions(VideoCreationOptions options) async => 1;

  @override
  Stream<VideoEvent> videoEventsFor(int playerId) {
    late StreamController<VideoEvent> events;
    events = StreamController<VideoEvent>(
      onListen: () => fail
          // What video_player_android sends when ExoPlayer cannot play the source.
          ? events.addError(
              PlatformException(code: 'VideoError', message: 'Video player had error'),
            )
          : events.add(
              VideoEvent(
                eventType: VideoEventType.initialized,
                duration: const Duration(minutes: 1),
                size: const Size(640, 360),
              ),
            ),
    );
    return events.stream;
  }

  @override
  Future<void> setLooping(int playerId, bool looping) async {}

  @override
  Future<void> play(int playerId) async {
    calls.add('play');
    playing = true;
  }

  @override
  Future<void> pause(int playerId) async {
    calls.add('pause');
    playing = false;
  }

  @override
  Future<void> setVolume(int playerId, double volume) async {}

  @override
  Future<void> seekTo(int playerId, Duration position) async =>
      calls.add('seekTo ${position.inMilliseconds}');

  @override
  Future<void> setPlaybackSpeed(int playerId, double speed) async {}

  @override
  Future<Duration> getPosition(int playerId) async => Duration.zero;

  @override
  Widget buildViewWithOptions(VideoViewOptions options) =>
      const ColoredBox(color: Color(0xFF000000));

  @override
  Future<void> dispose(int playerId) async {
    calls.add('dispose');
    playing = false;
  }
}

class _FakeAudioPlatform extends AudioplayersPlatformInterface {
  _FakeAudioPlatform({this.fail = false});

  final bool fail;
  bool playing = false;
  final _events = <String, StreamController<AudioEvent>>{};

  StreamController<AudioEvent> _of(String id) => _events.putIfAbsent(id, StreamController.new);

  @override
  Future<void> create(String playerId) async => _of(playerId);

  @override
  Future<void> setSourceUrl(String playerId, String url, {bool? isLocal, String? mimeType}) async {
    if (fail) {
      // As the Android plugin does: an error on the events, and on the call.
      final error = PlatformException(code: 'AndroidAudioError', message: 'unsupported format');
      _of(playerId).addError(error);
      throw error;
    }
    _of(playerId)
      ..add(const AudioEvent(eventType: AudioEventType.prepared, isPrepared: true))
      ..add(const AudioEvent(eventType: AudioEventType.duration, duration: Duration(minutes: 2)));
  }

  @override
  Future<void> resume(String playerId) async => playing = true;

  @override
  Future<void> pause(String playerId) async => playing = false;

  @override
  Future<void> stop(String playerId) async => playing = false;

  @override
  Future<void> release(String playerId) async => playing = false;

  @override
  Future<void> dispose(String playerId) async {
    playing = false;
    await _events.remove(playerId)?.close();
  }

  @override
  Stream<AudioEvent> getEventStream(String playerId) => _of(playerId).stream;

  @override
  Future<int?> getDuration(String playerId) async => 120000;

  @override
  Future<int?> getCurrentPosition(String playerId) async => 0;

  @override
  Future<void> seek(String playerId, Duration position) async {}

  @override
  Future<void> setBalance(String playerId, double balance) async {}

  @override
  Future<void> setVolume(String playerId, double volume) async {}

  @override
  Future<void> setReleaseMode(String playerId, ReleaseMode releaseMode) async {}

  @override
  Future<void> setPlaybackRate(String playerId, double playbackRate) async {}

  @override
  Future<void> setSourceBytes(String playerId, Uint8List bytes, {String? mimeType}) async {}

  @override
  Future<void> setAudioContext(String playerId, AudioContext audioContext) async {}

  @override
  Future<void> setPlayerMode(String playerId, PlayerMode playerMode) async {}

  @override
  Future<void> emitLog(String playerId, String message) async {}

  @override
  Future<void> emitError(String playerId, String code, String message) async {}
}

class _FakeGlobalAudioPlatform extends GlobalAudioplayersPlatformInterface {
  @override
  Future<void> init() async {}

  @override
  Future<void> setGlobalAudioContext(AudioContext ctx) async {}

  @override
  Future<void> emitGlobalLog(String message) async {}

  @override
  Future<void> emitGlobalError(String code, String message) async {}

  @override
  Stream<GlobalAudioEvent> getGlobalEventStream() => const Stream.empty();
}

void main() {
  late VideoPlayerPlatform video;
  late AudioplayersPlatformInterface audio;
  late GlobalAudioplayersPlatformInterface global;
  setUp(() {
    video = VideoPlayerPlatform.instance;
    audio = AudioplayersPlatformInterface.instance;
    global = GlobalAudioplayersPlatformInterface.instance;
    GlobalAudioplayersPlatformInterface.instance = _FakeGlobalAudioPlatform();
  });
  tearDown(() {
    VideoPlayerPlatform.instance = video;
    AudioplayersPlatformInterface.instance = audio;
    GlobalAudioplayersPlatformInterface.instance = global;
  });

  Future<void> goHome(WidgetTester tester) async {
    await tester.tap(find.descendant(of: find.byType(NavigationBar), matching: find.text('Home')));
    await tester.pump(const Duration(milliseconds: 600));
  }

  testWidgets('a video stops when the user goes to another destination', (tester) async {
    final fake = _FakeVideoPlatform();
    VideoPlayerPlatform.instance = fake;
    final h = await AppHarness.create(tester);
    final v = h.server.seedFile(h.account!, h.account!.rootId, 'v.mp4', [0], mime: 'video/mp4');
    await h.pump(tester, location: '/file/${v.id}');
    await tester.tap(find.byTooltip('Play'));
    await tester.pump(const Duration(milliseconds: 100));
    expect(fake.playing, isTrue);
    await goHome(tester);
    expect(h.locationOf(tester), '/home');
    final playing = fake.playing;
    await tester.pumpWidget(const SizedBox()); // let the player go before the test ends
    expect(playing, isFalse);
  });

  testWidgets('a video the device cannot play says so, with Open with', (tester) async {
    VideoPlayerPlatform.instance = _FakeVideoPlatform(fail: true);
    final h = await AppHarness.create(tester);
    final v = h.server.seedFile(h.account!, h.account!.rootId, 'v.mkv', [
      0,
    ], mime: 'video/x-matroska');
    await h.pump(tester, location: '/file/${v.id}');
    expect(tester.takeException(), isNull);
    expect(find.text("This file can't be played here. Open it with another app."), findsOneWidget);
    expect(find.byKey(const Key('file.openWith')), findsOneWidget);
    expect(find.byType(CircularProgressIndicator), findsNothing);
  });

  testWidgets('a link to another point of the open file goes there', (tester) async {
    final fake = _FakeVideoPlatform();
    VideoPlayerPlatform.instance = fake;
    final h = await AppHarness.create(tester);
    final v = h.server.seedFile(h.account!, h.account!.rootId, 'v.mp4', [0], mime: 'video/mp4');
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    await h.pump(tester, location: '/file/${v.id}?t=1000');
    tester.container().read(routerProvider).go('/file/${v.id}?t=42000');
    await tester.pumpAndSettle();
    final calls = [...fake.calls];
    await h.pump(tester, location: '/file/${a.id}?tab=details');
    expect(find.text('Location'), findsOneWidget);
    tester.container().read(routerProvider).go('/file/${a.id}?tab=versions');
    await tester.pumpAndSettle();
    expect(find.text('Version 1'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
    expect(calls, contains('seekTo 42000'));
  });

  testWidgets('audio stops when the user goes to another destination', (tester) async {
    final fake = _FakeAudioPlatform();
    AudioplayersPlatformInterface.instance = fake;
    final h = await AppHarness.create(tester);
    final m = h.server.seedFile(h.account!, h.account!.rootId, 'm.mp3', [0], mime: 'audio/mpeg');
    await h.pump(tester, location: '/file/${m.id}');
    await tester.tap(find.byTooltip('Play'));
    await tester.pump(const Duration(milliseconds: 100));
    expect(fake.playing, isTrue);
    await goHome(tester);
    final playing = fake.playing;
    await tester.pumpWidget(const SizedBox());
    expect(playing, isFalse);
  });

  testWidgets('audio the device cannot play says so, with Open with', (tester) async {
    AudioplayersPlatformInterface.instance = _FakeAudioPlatform(fail: true);
    // The player prints the source error the test makes on purpose.
    final level = AudioLogger.logLevel;
    AudioLogger.logLevel = AudioLogLevel.none;
    addTearDown(() => AudioLogger.logLevel = level);
    final h = await AppHarness.create(tester);
    final m = h.server.seedFile(h.account!, h.account!.rootId, 'm.opus', [0], mime: 'audio/ogg');
    await h.pump(tester, location: '/file/${m.id}');
    expect(tester.takeException(), isNull);
    expect(find.text("This file can't be played here. Open it with another app."), findsOneWidget);
    expect(find.byKey(const Key('file.openWith')), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
  });
}
