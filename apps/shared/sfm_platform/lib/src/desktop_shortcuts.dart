// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter/services.dart';

/// Ctrl+O ('upload_files') and Ctrl+Shift+O ('upload_folder') for Windows and Linux: the same
/// commands the File menu sends on macOS. Handles keys while someone listens.
class DesktopShortcuts {
  /// The keyboard is resolved on the first listen: HardwareKeyboard.instance needs the binding.
  DesktopShortcuts({this._keyboard});

  final HardwareKeyboard? _keyboard;
  late final _commands = StreamController<String>.broadcast(
    onListen: () => _resolved.addHandler(_handle),
    onCancel: () => _resolved.removeHandler(_handle),
  );

  HardwareKeyboard get _resolved => _keyboard ?? HardwareKeyboard.instance;

  Stream<String> get commands => _commands.stream;

  /// True for the two shortcuts, which then go no further into the app.
  bool _handle(KeyEvent event) {
    final keyboard = _resolved;
    if (event is! KeyDownEvent ||
        event.logicalKey != LogicalKeyboardKey.keyO ||
        !keyboard.isControlPressed ||
        keyboard.isAltPressed ||
        keyboard.isMetaPressed) {
      return false;
    }
    _commands.add(keyboard.isShiftPressed ? 'upload_folder' : 'upload_files');
    return true;
  }
}
