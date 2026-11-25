// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:io';

import 'package:flutter_local_notifications/flutter_local_notifications.dart';

import 'l10n/platform_localizations.dart';
import 'models.dart';

/// FNV-1a (32 bits) of the UTF-8 bytes, masked to 31 bits: a stable, positive int id.
int notificationIdFor(String id) {
  var hash = 0x811c9dc5;
  for (final byte in utf8.encode(id)) {
    hash = ((hash ^ byte) * 0x01000193) & 0xffffffff;
  }
  return hash & 0x7fffffff;
}

abstract interface class NotificationBackend {
  Future<void> initialize();

  Future<bool> requestPermission();

  Future<void> show(int id, String title, String body);
}

/// The GUID PluginNotificationBackend passes to WindowsInitializationSettings: the toast activator
/// the MSIX declares (apps/windows/pubspec.yaml, msix_config).
const windowsToastActivatorClsid = '378F1DF2-FB40-4F27-8204-87D7EEA9245B';

/// flutter_local_notifications on every platform.
class PluginNotificationBackend implements NotificationBackend {
  PluginNotificationBackend({required this._strings});

  final PlatformLocalizations _strings;
  // On first use: the plugin may only be touched once the binding exists.
  late final _plugin = FlutterLocalNotificationsPlugin();

  @override
  Future<void> initialize() async {
    await _plugin.initialize(
      settings: InitializationSettings(
        android: const AndroidInitializationSettings('@mipmap/ic_launcher'),
        iOS: const DarwinInitializationSettings(
          requestAlertPermission: false,
          requestSoundPermission: false,
          requestBadgePermission: false,
        ),
        macOS: const DarwinInitializationSettings(
          requestAlertPermission: false,
          requestSoundPermission: false,
          requestBadgePermission: false,
        ),
        linux: LinuxInitializationSettings(defaultActionName: _strings.notificationOpen),
        windows: const WindowsInitializationSettings(
          appName: 'SFM',
          appUserModelId: 'Syvoray.SFM',
          guid: windowsToastActivatorClsid,
        ),
      ),
    );
  }

  @override
  Future<bool> requestPermission() async {
    if (Platform.isAndroid) {
      return await _plugin
              .resolvePlatformSpecificImplementation<AndroidFlutterLocalNotificationsPlugin>()
              ?.requestNotificationsPermission() ??
          false;
    }
    if (Platform.isIOS) {
      return await _plugin
              .resolvePlatformSpecificImplementation<IOSFlutterLocalNotificationsPlugin>()
              ?.requestPermissions(alert: true, sound: true) ??
          false;
    }
    if (Platform.isMacOS) {
      return await _plugin
              .resolvePlatformSpecificImplementation<MacOSFlutterLocalNotificationsPlugin>()
              ?.requestPermissions(alert: true, sound: true) ??
          false;
    }
    return true; // Linux and Windows do not ask
  }

  @override
  Future<void> show(int id, String title, String body) => _plugin.show(
    id: id,
    title: title,
    body: body,
    notificationDetails: NotificationDetails(
      android: AndroidNotificationDetails(
        'sfm_messages',
        _strings.notificationChannelName,
        channelDescription: _strings.notificationChannelDescription,
      ),
    ),
  );
}

/// Messages to the user outside the app: finished and failed transfers.
class LocalNotifier {
  LocalNotifier({required this.backend});

  final NotificationBackend backend;
  Future<bool>? _permission;

  /// Initializes and asks the user once per process. True when notifications may be shown. A
  /// prompt that fails (on Android: a request already open, no activity yet) counts as a no, and
  /// is asked again next time.
  Future<bool> ensurePermission() => _permission ??= _ask().catchError((Object _) {
    _permission = null;
    return false;
  }, test: (error) => error is Exception);

  Future<bool> _ask() async {
    await backend.initialize();
    return backend.requestPermission();
  }

  /// Shows nothing when the user refused.
  Future<void> show(NotificationRequest request) async {
    if (await ensurePermission()) {
      await backend.show(notificationIdFor(request.id), request.title, request.body);
    }
  }
}
