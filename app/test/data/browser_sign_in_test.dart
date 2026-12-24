import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:taskpro/data/services/browser_sign_in.dart';

void main() {
  test('no secret comes from numbers that can be guessed', () {
    final code = Directory('lib').listSync(recursive: true).whereType<File>().where((f) => f.path.endsWith('.dart'));
    expect(code.where((f) => RegExp(r'\bRandom\(').hasMatch(f.readAsStringSync())), isEmpty);
  });

  group('with the browser in front', () {
    Future<SignInCode> start(String Function(String state) answer) => signInInFront(
      server: Uri.parse('https://tasks.example.com'),
      device: 'phone',
      authenticate: (page) async {
        expect(page.queryParameters['redirect_uri'], 'taskpro://auth');
        return answer(page.queryParameters['state']!);
      },
    );

    test('the system brings the code', () async {
      final code = await start((state) => 'taskpro://auth?code=the+code&state=$state');
      expect((code.code, code.redirectUri, code.verifier.length), ('the code', 'taskpro://auth', 43));
    });

    for (final (name, answer) in [
      ('refused', (String state) => 'taskpro://auth?error=access_denied&state=$state'),
      ('a guessed state', (_) => 'taskpro://auth?code=foreign&state=guessed'),
      ('no state', (_) => 'taskpro://auth?code=foreign'),
      ('another address', (state) => 'taskpro://other?code=foreign&state=$state'),
      ('a path behind the address', (state) => 'taskpro://auth/x?code=foreign&state=$state'),
      ('no address', (_) => 'taskpro://auth?code=%E0%A4%A&state=%'),
      ('no text', (_) => 'taskpro://auth?code=%FF&state=%FF'),
    ]) {
      test(name, () => expectLater(start(answer), throwsA(SignInEnd.refused)));
    }

    test('closed, or no browser', () async {
      await expectLater(start((_) => throw PlatformException(code: 'CANCELED')), throwsA(SignInEnd.cancelled));
      await expectLater(start((_) => throw PlatformException(code: 'NO_BROWSER')), throwsA(SignInEnd.noBrowser));
    });
  });

  late Uri page; // what the app opened
  final browser = HttpClient();

  Future<SignInCode> start({Future<void>? cancelled, Duration timeLimit = const Duration(minutes: 5), bool opens = true}) {
    final opened = Completer<void>();
    final result = signInWithBrowser(
      server: Uri.parse('https://tasks.example.com'),
      device: "Ann's laptop",
      cancelled: cancelled,
      timeLimit: timeLimit,
      openBrowser: (uri) async {
        page = uri;
        opened.complete();
        return opens;
      },
    );
    return opened.future.then((_) => result);
  }

  Uri back([Map<String, String> answer = const {}]) =>
      Uri.parse(page.queryParameters['redirect_uri']!).replace(queryParameters: answer.isEmpty ? null : answer);
  Map<String, String> good() => {'code': 'the code', 'state': page.queryParameters['state']!};
  Future<int> visit(Uri uri, {String method = 'GET'}) async {
    final request = await browser.openUrl(method, uri);
    final response = await request.close();
    await response.drain<void>();
    return response.statusCode;
  }

  Future<void> closed() => expectLater(visit(back(good())), throwsA(isA<SocketException>()));

  test('the browser brings the code', () async {
    final result = start();
    await pumpEventQueue();
    expect(page.toString(), startsWith('https://tasks.example.com/app-sign-in?'));
    expect(page.queryParameters['device'], "Ann's laptop");
    expect(back().host, '127.0.0.1');
    expect(await visit(back(good())), 200);
    final code = await result;
    expect(code.code, 'the code');
    expect(code.redirectUri, page.queryParameters['redirect_uri']);
    expect(code.verifier, hasLength(43));
    expect(page.toString(), isNot(contains(code.verifier)));
    expect(page.queryParameters['code_challenge'], base64Url.encode(sha256.convert(utf8.encode(code.verifier)).bytes).replaceAll('=', ''));
    await closed();
  });

  test('other requests change nothing', () async {
    final result = start();
    await pumpEventQueue();
    expect(await visit(back({'code': 'foreign', 'state': 'guessed'})), 404);
    expect(await visit(back({'code': 'foreign'})), 404);
    expect(await visit(back({'error': 'access_denied', 'state': 'guessed'})), 404);
    expect(await visit(back(good()).replace(path: '/other')), 404);
    expect(await visit(back(good()), method: 'POST'), 404);
    expect(await visit(back()), 404);
    expect(await visit(Uri.parse('${back()}?code=%FF&state=%FF')), 404);
    expect(await visit(back(good())), 200);
    expect((await result).code, 'the code');
  });

  test('refused in the browser', () async {
    final result = expectLater(start(), throwsA(SignInEnd.refused));
    await pumpEventQueue();
    expect(await visit(back({'error': 'access_denied', 'state': page.queryParameters['state']!})), 200);
    await result;
    await closed();
  });

  test('cancelled in the app', () async {
    final cancel = Completer<void>();
    final result = expectLater(start(cancelled: cancel.future), throwsA(SignInEnd.cancelled));
    await pumpEventQueue();
    cancel.complete();
    await result;
    await closed();
  });

  test('nobody answers', () async {
    await expectLater(start(timeLimit: const Duration(milliseconds: 50)), throwsA(SignInEnd.timedOut));
    await closed();
  });

  test('no browser', () async {
    await expectLater(start(opens: false), throwsA(SignInEnd.noBrowser));
    await closed();
  });

  test('every sign-in has its own secrets', () async {
    final seen = <String>{};
    for (var i = 0; i < 3; i++) {
      final cancel = Completer<void>();
      final result = expectLater(start(cancelled: cancel.future), throwsA(SignInEnd.cancelled));
      await pumpEventQueue();
      seen.addAll([page.queryParameters['state']!, page.queryParameters['code_challenge']!]);
      cancel.complete();
      await result;
    }
    expect(seen, hasLength(6));
  });
}
