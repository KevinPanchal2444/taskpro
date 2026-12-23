import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:taskpro/data/repositories/session.dart';
import 'package:taskpro/data/services/system_key_store.dart';
import 'package:taskpro/main.dart';

/// The whole way with a real server and the system's key store. Only the browser is played by this file.
/// Start `go run ./server/cmd/trysignin` first.
void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  /// Opens the page, presses a button on it and follows the way back to the app.
  Future<bool> browser(Uri page, String button) async {
    final client = HttpClient();
    final shown = await (await client.getUrl(page)).close();
    expect(shown.statusCode, 200);
    await shown.drain<void>();
    final form = {...page.queryParameters, 'email': 'test@example.com', 'password': 'x', 'answer': button};
    final post = await client.postUrl(page.replace(path: '/auth/app/authorize', query: ''));
    post.followRedirects = false;
    post.headers.contentType = ContentType('application', 'x-www-form-urlencoded');
    post.write(Uri(queryParameters: form).query);
    final answer = await post.close();
    await answer.drain<void>();
    expect(answer.statusCode, 303);
    final back = await (await client.getUrl(Uri.parse(answer.headers.value('location')!))).close();
    await back.drain<void>();
    expect(back.statusCode, 200);
    client.close();
    return true;
  }

  Future<void> until(WidgetTester tester, String text) async {
    for (var i = 0; i < 100 && find.text(text).evaluate().isEmpty; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(find.text(text), findsOneWidget);
  }

  testWidgets('sign in, start again, sign out', (tester) async {
    final keys = SystemKeyStore();
    await openSession(keys).forget();
    addTearDown(openSession(keys).forget);

    Future<Session> start(String button) async {
      final session = openSession(keys);
      await tester.pumpWidget(SignInTrial(key: UniqueKey(), session: session, openBrowser: (page) => browser(page, button)));
      return session;
    }

    await start('cancel');
    await tester.tap(find.text('Sign in'));
    await until(tester, 'Sign-in was cancelled');

    final session = await start('allow');
    await tester.tap(find.text('Sign in'));
    await until(tester, 'Signed in as Test Person');

    final before = await keys.read('session');
    await Future.wait([session.renew(), session.renew()]); // one renewal
    final after = await keys.read('session');
    expect(after, isNot(before));

    // Two copies of the app renew the same token at the same moment. Both get tokens that work.
    final copies = [openSession(keys), openSession(keys)];
    for (final copy in copies) {
      await copy.restore();
    }
    await Future.wait([for (final copy in copies) copy.renew()]);
    for (final copy in copies) {
      expect((await copy.get<dynamic>('/me')).statusCode, 200);
    }

    await start('allow');
    await until(tester, 'Signed in as Test Person'); // without a browser

    await tester.tap(find.text('Sign out'));
    await until(tester, 'Signed out');
    expect(await keys.read('session'), isNull);
  });
}
