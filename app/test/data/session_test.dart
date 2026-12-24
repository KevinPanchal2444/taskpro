import 'dart:async';
import 'dart:convert';

import 'package:dio/dio.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:taskpro/data/repositories/session.dart';

class MemoryKeys implements KeyStore {
  final values = <String, String?>{};
  void Function()? whileWriting;
  bool full = false;
  @override
  Future<String?> read(String key) async => values[key];
  @override
  Future<void> write(String key, String? value) async {
    final now = whileWriting;
    whileWriting = null;
    now?.call();
    if (full) throw PlatformException(code: 'FULL');
    await Future<void>.delayed(value == null ? Duration.zero : const Duration(milliseconds: 5)); // the slower one must not win
    values[key] = value;
  }
}

/// Answers like the server: a refresh token works once, and a repeated one gets the same answer.
class FakeServer implements HttpClientAdapter {
  int number = 0, renewals = 0, lostAnswers = 0, lifetime = 900;
  bool ended = false, broken = false;
  Duration renewalTakes = Duration.zero;

  @override
  void close({bool force = false}) {}

  @override
  Future<ResponseBody> fetch(RequestOptions options, Stream<List<int>>? body, Future<void>? cancel) async {
    await Future<void>.delayed(const Duration(milliseconds: 5));
    ResponseBody answer(int status, Object value) => ResponseBody.fromString(
      jsonEncode(value),
      status,
      headers: {
        'content-type': ['application/json'],
      },
    );
    if (broken) return answer(500, 'fault');
    if (options.path == '/me') return options.headers['Authorization'] == 'Bearer access$number' && !ended ? answer(200, {'name': 'Ann'}) : answer(401, 'no');
    final question = jsonDecode(options.data as String) as Map<String, dynamic>;
    if (question.containsKey('refresh_token')) {
      renewals++;
      await Future<void>.delayed(renewalTakes);
      final old = question['refresh_token'];
      if (ended || (old != 'refresh$number' && old != 'refresh${number - 1}')) return answer(401, 'no');
      if (old == 'refresh$number') number++;
    }
    if (lostAnswers > 0) {
      lostAnswers--;
      throw DioException.connectionError(requestOptions: options, reason: 'the network dropped');
    }
    return answer(200, {'access_token': 'access$number', 'refresh_token': 'refresh$number', 'expires_in': lifetime});
  }
}

void main() {
  late FakeServer server;
  late MemoryKeys keys;
  Session open() => Session(Dio(BaseOptions(baseUrl: 'https://tasks.example.com'))..httpClientAdapter = server, keys, pause: Duration.zero);
  Future<Session> signedIn() async {
    final session = open();
    await session.signIn((code: 'c', verifier: 'v', redirectUri: 'r'));
    return session;
  }

  setUp(() {
    server = FakeServer();
    keys = MemoryKeys();
  });

  test('many requests with an old token renew once', () async {
    server.lifetime = 0;
    final session = await signedIn();
    server.lifetime = 900;
    final answers = await Future.wait(List.generate(10, (_) => session.get<dynamic>('/me')));
    expect(answers.every((a) => a.statusCode == 200), isTrue);
    expect(server.renewals, 1);
  });

  test('a refused access token is renewed once, also for many requests', () async {
    final session = await signedIn();
    server.number = 1; // the server knows only newer tokens
    final answers = await Future.wait(List.generate(10, (_) => session.get<dynamic>('/me')));
    expect(answers.every((a) => a.statusCode == 200), isTrue);
    expect(server.renewals, 1);
  });

  test('a lost answer is asked for again', () async {
    final session = await signedIn();
    server.lostAnswers = 2;
    await session.renew();
    expect(keys.values['session'], 'refresh1');
    expect((await session.get<dynamic>('/me')).statusCode, 200);
  });

  test('without a network the session stays', () async {
    final session = await signedIn();
    server.lostAnswers = 3;
    await expectLater(session.renew(), throwsA(isA<DioException>()));
    expect(keys.values['session'], 'refresh0');
    await session.renew();
    expect((await session.get<dynamic>('/me')).statusCode, 200);
  });

  test('a fault of the server does not sign out', () async {
    final session = await signedIn();
    server.broken = true;
    await expectLater(session.renew(), throwsA(isA<DioException>()));
    expect(keys.values['session'], 'refresh0');
  });

  test('an ended session is forgotten', () async {
    final session = await signedIn();
    server.ended = true;
    await expectLater(session.get<dynamic>('/me'), throwsA(isA<SignedOut>()));
    expect(keys.values['session'], isNull);
    await expectLater(session.get<dynamic>('/me'), throwsA(isA<SignedOut>()));
  });

  test('signing out while the server is asked holds', () async {
    final session = await signedIn();
    final renewal = expectLater(session.renew(), throwsA(isA<SignedOut>()));
    await session.forget();
    await renewal;
    expect(keys.values['session'], isNull);
    await expectLater(session.get<dynamic>('/me'), throwsA(isA<SignedOut>()));
  });

  test('signing out while the new token is saved holds', () async {
    final session = await signedIn();
    late Future<void> gone;
    keys.whileWriting = () => gone = session.forget();
    await expectLater(session.renew(), throwsA(isA<SignedOut>()));
    await gone;
    expect(keys.values['session'], isNull);
    await expectLater(session.get<dynamic>('/me'), throwsA(isA<SignedOut>()));
  });

  test('a late refusal does not end the session of the next person', () async {
    final session = await signedIn();
    server.ended = true;
    server.renewalTakes = const Duration(milliseconds: 50); // later than the next sign-in
    final renewal = expectLater(session.renew(), throwsA(isA<SignedOut>()));
    await session.forget();
    await session.signIn((code: 'c', verifier: 'v', redirectUri: 'r'));
    await renewal;
    server.ended = false;
    expect(keys.values['session'], 'refresh0');
    expect((await session.get<dynamic>('/me')).statusCode, 200);
  });

  test('a token that cannot be saved still counts', () async {
    final session = await signedIn();
    keys.full = true;
    await session.renew();
    keys.full = false;
    await session.renew(); // with the old one the server would see a thief
    expect((await session.get<dynamic>('/me')).statusCode, 200);
    expect(keys.values['session'], 'refresh2');
  });

  test('the next start goes on with the saved token', () async {
    expect(await open().restore(), isFalse);
    await signedIn();
    final session = open();
    expect(await session.restore(), isTrue);
    expect((await session.get<dynamic>('/me')).statusCode, 200);
    expect(server.renewals, 1);
  });
}
