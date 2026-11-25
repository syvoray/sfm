// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_app/src/router.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import 'support/harness.dart';

void main() {
  final server = ServerRecord(
    id: 's',
    baseUrl: Uri.parse('http://nas.local:8080'),
    name: 'nas.local',
    lastUsedAt: DateTime.utc(2026),
  );
  final admin = SfmUser(
    id: 'u',
    email: 'a@x',
    name: 'A',
    role: SfmUserRole.admin,
    locale: 'en',
    disabled: false,
    createdAt: DateTime.utc(2026),
  );
  final user = SfmUser(
    id: 'v',
    email: 'b@x',
    name: 'B',
    role: SfmUserRole.user,
    locale: 'en',
    disabled: false,
    createdAt: DateTime.utc(2026),
  );
  String? go(SessionState s, String location) => redirectFor(AsyncData(s), Uri.parse(location));

  test('the session decides where a location goes', () {
    expect(go(const NoServer(), '/home'), '/connect');
    expect(go(const NoServer(), '/connect'), isNull);
    expect(go(NeedsSetup(server), '/home'), '/setup');
    expect(go(NeedsSetup(server), '/connect'), isNull);
    expect(go(SignedOut(server), '/browse/root'), '/login');
    expect(go(SignedOut(server), '/connect'), isNull);
    expect(go(SignedIn(server, admin), '/setup'), '/home');
    expect(go(SignedIn(server, admin), '/login'), '/home');
    expect(go(SignedIn(server, admin), '/connect'), '/home');
    expect(go(SignedIn(server, admin), '/connect?add=1'), isNull);
    expect(go(SignedIn(server, user), '/admin/users'), '/home');
    expect(go(SignedIn(server, admin), '/admin/users'), isNull);
    expect(redirectFor(const AsyncLoading(), Uri.parse('/home')), isNull);
    expect(
      redirectFor(AsyncError(StateError('x'), StackTrace.empty), Uri.parse('/home')),
      '/connect',
    );
  });

  test('file route arguments come from the query', () {
    final args = FileRouteArgs.fromUri('n1', Uri.parse('/file/n1?tab=versions&page=3&t=754000'));
    expect(
      (args.tab, args.page, args.position),
      ('versions', 3, const Duration(milliseconds: 754000)),
    );
    final bad = FileRouteArgs.fromUri('n1', Uri.parse('/file/n1?page=-2&t=abc'));
    expect((bad.page, bad.position), (null, null));
    expect(
      const FileRouteArgs(nodeId: 'n1', tab: 'preview', page: 2).toLocation(),
      '/file/n1?tab=preview&page=2',
    );
    expect(const FileRouteArgs(nodeId: 'n1').toLocation(), '/file/n1');
    expect(
      const FileRouteArgs(nodeId: 'n1', position: Duration(seconds: 3)).toLocation(),
      '/file/n1?t=3000',
    );
  });

  testWidgets('a user who is not an admin cannot open the admin pages', (tester) async {
    final h = await AppHarness.create(tester, admin: false);
    await h.pump(tester, location: '/admin/users');
    expect(h.locationOf(tester), '/home');
  });

  testWidgets('the file route arguments reach the widgets below the scope', (tester) async {
    FileRouteArgs? seen;
    await tester.pumpWidget(
      FileRouteScope(
        args: const FileRouteArgs(nodeId: 'n1', page: 4),
        child: Builder(
          builder: (context) {
            seen = FileRouteArgs.of(context);
            return const SizedBox.shrink();
          },
        ),
      ),
    );
    expect(seen?.page, 4);
  });

  testWidgets('a session that fails to start sends the app to the connect screen', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, extra: [sessionControllerProvider.overrideWith(_FailingSession.new)]);
    expect(h.locationOf(tester), '/connect');
  });
}

class _FailingSession extends SessionController {
  @override
  Future<SessionState> build() async => throw StateError('the cache cannot be read');
}
