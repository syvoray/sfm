// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_core/providers.dart';

import '../support/harness.dart';

Future<void> connect(WidgetTester tester, String address, {bool http = true}) async {
  if (http) await tester.tap(find.text('HTTP'));
  await tester.enterText(find.byKey(const Key('connect.address')), address);
  await tester.tap(find.byKey(const Key('connect.submit')));
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('http to a public address is refused and a LAN address shows the warning', (
    tester,
  ) async {
    final h = await AppHarness.create(tester, signedIn: false);
    await h.pump(tester, location: '/connect');
    expect(find.textContaining('without encryption'), findsNothing);
    await tester.tap(find.text('HTTP'));
    await tester.pump();
    expect(
      find.text(
        'HTTP sends your password and your files without encryption. '
        'Use it only on your own network.',
      ),
      findsOneWidget,
    );
    await connect(tester, '203.0.113.5:8080', http: false);
    expect(
      find.text('Plain HTTP is only accepted for addresses on your local network. Use HTTPS.'),
      findsOneWidget,
    );
    expect(h.server.requests, isEmpty);
    await connect(tester, 'nas.local:8080', http: false);
    expect(h.locationOf(tester), '/setup');
  });

  testWidgets('a scheme typed in the address moves the switch, and the warning with it', (
    tester,
  ) async {
    final h = await AppHarness.create(tester, signedIn: false);
    await h.pump(tester, location: '/connect');
    final address = find.byKey(const Key('connect.address'));
    SegmentedButton<bool> scheme() =>
        tester.widget<SegmentedButton<bool>>(find.byKey(const Key('connect.scheme')));
    // HTTPS is the default; the address comes pasted from the browser's bar.
    await tester.enterText(address, 'http://nas.local:8080');
    await tester.pump();
    expect(scheme().selected, {false});
    expect(find.textContaining('without encryption'), findsOneWidget);
    await tester.enterText(address, 'HTTPS://nas.local');
    await tester.pump();
    expect(scheme().selected, {true});
    expect(find.textContaining('without encryption'), findsNothing);
    // And the switch rewrites a typed scheme, which would win over it.
    await tester.tap(find.text('HTTP'));
    await tester.pump();
    expect(tester.widget<TextField>(address).controller!.text, 'http://nas.local');
    expect(find.textContaining('without encryption'), findsOneWidget);
  });

  testWidgets('setup and sign-in say when the server is not encrypted', (tester) async {
    final h = await AppHarness.create(tester, signedIn: false);
    await h.pump(tester, location: '/connect');
    await connect(tester, 'nas.local:8080');
    expect(h.locationOf(tester), '/setup');
    expect(find.text('Not encrypted'), findsOneWidget);
    final signedIn = await AppHarness.create(tester);
    await signedIn.pump(tester);
    await tester.runAsync(
      () => tester.container().read(sessionControllerProvider.notifier).signOut(),
    );
    await tester.pumpAndSettle();
    expect(signedIn.locationOf(tester), '/login');
    expect(find.text('Not encrypted'), findsOneWidget);
  });

  testWidgets('an app older than the server minimum is told which version it needs', (
    tester,
  ) async {
    final h = await AppHarness.create(tester, signedIn: false);
    h.server.minClientVersion = '9.0.0';
    await h.pump(tester, location: '/connect');
    await connect(tester, 'nas.local:8080');
    expect(find.text('This server needs version 9.0.0 of the app or newer.'), findsOneWidget);
  });

  testWidgets('an address that is not an SFM server is reported', (tester) async {
    final h = await AppHarness.create(tester, signedIn: false);
    h.server.failNext(
      'GET',
      '/v1/server-info',
      FakeResponse.text(200, '<html>router</html>', contentType: 'text/html'),
    );
    await h.pump(tester, location: '/connect');
    await connect(tester, 'router.lan');
    expect(find.text('This address does not answer as an SFM server.'), findsOneWidget);
  });

  testWidgets('setup creates the first admin and lands on home', (tester) async {
    final h = await AppHarness.create(tester, signedIn: false);
    await h.pump(tester, location: '/connect');
    await connect(tester, 'nas.local:8080');
    await tester.enterText(find.byKey(const Key('setup.name')), 'Ana');
    await tester.enterText(find.byKey(const Key('setup.email')), 'ana@example.com');
    await tester.enterText(find.byKey(const Key('setup.password')), 'correct horse battery staple');
    await tester.tap(find.byKey(const Key('setup.submit')));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/home');
    expect(h.server.accountByEmail('ana@example.com')!.role, 'admin');
  });

  testWidgets('login explains wrong passwords and rate limiting', (tester) async {
    final h = await AppHarness.create(tester, signedIn: false);
    h.server.seedAdmin();
    await h.pump(tester, location: '/connect');
    await connect(tester, 'nas.local:8080');
    expect(h.locationOf(tester), '/login');
    Future<void> signIn(String password) async {
      await tester.enterText(find.byKey(const Key('login.email')), 'admin@example.com');
      await tester.enterText(find.byKey(const Key('login.password')), password);
      await tester.tap(find.byKey(const Key('login.submit')));
      await tester.pumpAndSettle();
    }

    await signIn('wrong-password');
    expect(find.text('Wrong email or password.'), findsOneWidget);
    h.server.failNext(
      'POST',
      '/v1/auth/login',
      FakeResponse.problem(429, 'rate_limited', headers: {'Retry-After': '6'}),
    );
    await signIn(SfmFakeServer.defaultPassword);
    expect(find.text('Too many attempts. Try again in 6 s.'), findsOneWidget);
    await signIn(SfmFakeServer.defaultPassword);
    expect(h.locationOf(tester), '/home');
  });

  testWidgets('the login page says why the last session ended', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    h.server.revokeSessionsOf(h.account!);
    h.server.expireAccessTokens();
    // Inside runAsync: Dio runs its interceptors in Future(...), which the fake clock never fires.
    final api = tester.container().read(apiProvider)!;
    await tester.runAsync(() => expectLater(api.auth.me(), throwsA(isA<SfmApiException>())));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/login');
    expect(find.text('Your session ended. Sign in again.'), findsOneWidget);
  });

  testWidgets('an address that cannot be read or reached is reported', (tester) async {
    final h = await AppHarness.create(tester, signedIn: false);
    await h.pump(tester, location: '/connect');
    await connect(tester, 'not a server!', http: false);
    expect(find.text('Enter an address such as nas.local:8080.'), findsOneWidget);
    expect(h.server.requests, isEmpty);
    h.server.offline = true;
    await connect(tester, 'nas.local:8080', http: false);
    expect(find.text("Can't reach this address."), findsOneWidget);
    expect(h.locationOf(tester), '/connect');
  });

  testWidgets('setup explains a short password; a server set up meanwhile sends to sign in', (
    tester,
  ) async {
    final h = await AppHarness.create(tester, signedIn: false);
    await h.pump(tester, location: '/connect');
    await connect(tester, 'nas.local:8080');
    Future<void> submit(String password) async {
      await tester.enterText(find.byKey(const Key('setup.name')), 'Ana');
      await tester.enterText(find.byKey(const Key('setup.email')), 'ana@example.com');
      await tester.enterText(find.byKey(const Key('setup.password')), password);
      await tester.tap(find.byKey(const Key('setup.submit')));
      await tester.pumpAndSettle();
    }

    await submit('short');
    expect(find.text('The password needs at least 8 characters.'), findsOneWidget);
    expect(h.locationOf(tester), '/setup');
    h.server.seedAdmin();
    await submit('correct horse battery staple');
    expect(h.locationOf(tester), '/login');
    expect(find.text('This server already has an administrator. Sign in instead.'), findsOneWidget);
    expect(h.server.accountByEmail('ana@example.com'), isNull);
  });

  testWidgets('sign-in names the server, reports a disabled account and can change server', (
    tester,
  ) async {
    final h = await AppHarness.create(tester, signedIn: false);
    await h.pump(tester, location: '/connect');
    await connect(tester, 'nas.local:8080');
    expect(h.locationOf(tester), '/setup');
    await tester.tap(find.text('Change server'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/connect');
    h.server.seedAdmin();
    await connect(tester, 'nas.local:8080');
    expect(h.locationOf(tester), '/login');
    expect(find.text('nas.local'), findsOneWidget);
    expect(find.text('Your session ended. Sign in again.'), findsNothing);
    h.server.failNext('POST', '/v1/auth/login', FakeResponse.problem(401, 'account_disabled'));
    await tester.enterText(find.byKey(const Key('login.email')), 'admin@example.com');
    await tester.enterText(find.byKey(const Key('login.password')), SfmFakeServer.defaultPassword);
    await tester.tap(find.byKey(const Key('login.submit')));
    await tester.pumpAndSettle();
    expect(find.text('This account is disabled.'), findsOneWidget);
    await tester.tap(find.text('Change server'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/connect');
  });

  testWidgets('adding a server from Settings can go back', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/connect?add=1');
    expect(h.locationOf(tester), '/connect?add=1');
    await tester.tap(find.byType(BackButton));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/settings');
  });

  testWidgets('a form is not sent twice while it runs', (tester) async {
    final h = await AppHarness.create(tester, signedIn: false);
    h.server.seedAdmin();
    await h.pump(tester, location: '/connect');
    await connect(tester, 'nas.local:8080');
    await tester.enterText(find.byKey(const Key('login.email')), 'admin@example.com');
    await tester.enterText(find.byKey(const Key('login.password')), SfmFakeServer.defaultPassword);
    await tester.tap(find.byKey(const Key('login.submit')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('login.submit')));
    await tester.pumpAndSettle();
    expect(h.server.count('POST', '/v1/auth/login'), 1);
    expect(h.locationOf(tester), '/home');
  });
}
