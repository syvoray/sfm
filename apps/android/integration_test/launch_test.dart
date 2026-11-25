// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:path/path.dart' as p;
import 'package:sfm_android/android_platform_services.dart';
import 'package:sfm_app/sfm_app.dart';
import 'package:sfm_platform/sfm_platform.dart';

const _url = String.fromEnvironment('SFM_SMOKE_URL');
const _size = int.fromEnvironment('SFM_SMOKE_SIZE');

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('launches and reaches a plain-HTTP server', (tester) async {
    expect(_url, isNotEmpty, reason: 'run it through apps/tool/launch-smoke.sh');
    final services = AndroidPlatformServices();

    await runSfm(services);
    // The first screen may animate forever (a spinner while it looks for a server): pump, do not
    // settle.
    await tester.pump(const Duration(seconds: 2));
    expect(tester.takeException(), isNull);

    final destination = p.join(
      Directory.systemTemp.path,
      'sfm-smoke-${DateTime.now().microsecondsSinceEpoch}.bin',
    );
    final result = await smokeDownload(
      services,
      url: Uri.parse(_url),
      destinationPath: destination,
    );
    expect(result.phase, TransferPhase.completed, reason: 'error code: ${result.errorCode}');
    expect(File(destination).lengthSync(), _size);
  });
}
