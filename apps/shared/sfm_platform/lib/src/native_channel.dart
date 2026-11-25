// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter/services.dart';

const nativeChannelName = 'com.syvoray.sfm/native';

/// The one channel between the shared code and the little native code of each platform. Its
/// handler is set on first use, never here: the services are built before runSfm initializes the
/// binding. A call from the native side that comes before that is lost on purpose: the shares are
/// always drained on start.
class SfmNativeChannel {
  SfmNativeChannel({this._channel = const MethodChannel(nativeChannelName)});

  final MethodChannel _channel;
  final _sharesAvailable = StreamController<void>.broadcast();
  final _drops = StreamController<List<String>>.broadcast();
  final _menuCommands = StreamController<String>.broadcast();
  var _listening = false;

  void _listen() {
    if (!_listening) {
      _listening = true;
      _channel.setMethodCallHandler(_handle);
    }
  }

  Future<Object?> _handle(MethodCall call) async {
    final arguments = call.arguments;
    switch (call.method) {
      case 'sharesAvailable':
        _sharesAvailable.add(null);
      case 'filesDropped':
        if (arguments case {'paths': final List<Object?> paths}) {
          _drops.add([for (final path in paths) ?(path is String ? path : null)]);
        }
      case 'menuCommand':
        if (arguments case {'command': final String command}) {
          _menuCommands.add(command);
        }
    }
    return null;
  }

  /// Dart -> native 'requestMicrophone' -> bool.
  Future<bool> requestMicrophone() async {
    _listen();
    return await _channel.invokeMethod<bool>('requestMicrophone') ?? false;
  }

  /// Dart -> native 'reveal' {'path'} -> bool.
  Future<bool> reveal(String path) async {
    _listen();
    return await _channel.invokeMethod<bool>('reveal', {'path': path}) ?? false;
  }

  /// Dart -> native 'drainShares' -> the batches waiting, each
  /// {"id": String, "items": [{"kind": "file", ...} | {"kind": "text", "text": String}]}.
  Future<List<Map<String, Object?>>> drainShares() async {
    _listen();
    final batches = await _channel.invokeListMethod<Object?>('drainShares') ?? const [];
    return [
      for (final batch in batches)
        if (batch is Map) _stringKeys(batch),
    ];
  }

  /// native -> Dart 'sharesAvailable'.
  Stream<void> get sharesAvailable {
    _listen();
    return _sharesAvailable.stream;
  }

  /// native -> Dart 'filesDropped' {'paths': [...]}.
  Stream<List<String>> get drops {
    _listen();
    return _drops.stream;
  }

  /// native -> Dart 'menuCommand' {'command': ...}.
  Stream<String> get menuCommands {
    _listen();
    return _menuCommands.stream;
  }
}

/// The codec gives maps of Object? keys, at every depth.
Map<String, Object?> _stringKeys(Map<Object?, Object?> map) => {
  for (final MapEntry(:key, :value) in map.entries)
    '$key': switch (value) {
      final Map<Object?, Object?> inner => _stringKeys(inner),
      final List<Object?> list => [
        for (final item in list) item is Map<Object?, Object?> ? _stringKeys(item) : item,
      ],
      _ => value,
    },
};
