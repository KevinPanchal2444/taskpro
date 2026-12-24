import 'dart:convert';

import 'package:dio/dio.dart';

import '../services/browser_sign_in.dart';

/// Where the tokens are kept: the system's key store, or memory in tests.
abstract interface class KeyStore {
  Future<String?> read(String key);
  Future<void> write(String key, String? value);
}

/// The person has to sign in again.
class SignedOut implements Exception {}

/// Holds the tokens of the signed-in person and renews them.
class Session {
  Session(this._server, this._keys, {this._pause = const Duration(seconds: 1)});

  static const _key = 'session';

  final Dio _server;
  final KeyStore _keys;
  final Duration _pause;

  ({String access, String refresh, DateTime renewAt})? _tokens;
  Future<void>? _renewing;
  Future<void> _saving = Future.value();

  /// Reads the tokens from the last time. Says whether there are any.
  Future<bool> restore() async {
    final saved = await _keys.read(_key);
    if (saved == null) return false;
    // Only the refresh token is worth keeping: it gives a new access token.
    _tokens = (access: '', refresh: saved, renewAt: DateTime.fromMillisecondsSinceEpoch(0));
    return true;
  }

  Future<void> signIn(SignInCode signIn) => _ask({'code': signIn.code, 'code_verifier': signIn.verifier, 'redirect_uri': signIn.redirectUri});

  Future<void> forget() async {
    _tokens = null;
    await _save(null);
  }

  /// One after the other, so that the last one counts.
  Future<void> _save(String? refresh) {
    final saved = _saving.then((_) => _keys.write(_key, refresh));
    _saving = saved.catchError((_) {}); // a fault ends only its own saving
    return saved;
  }

  /// Asks the server for something in the name of the person.
  Future<Response<T>> get<T>(String path) async {
    if (_tokens?.renewAt.isBefore(DateTime.now()) ?? false) await renew();
    final used = _tokens ?? (throw SignedOut());
    try {
      return await _server.get<T>(path, options: Options(headers: {'Authorization': 'Bearer ${used.access}'}));
    } on DioException catch (fault) {
      if (fault.response?.statusCode != 401) rethrow;
      // Another request may have renewed the tokens in the meantime.
      if (used == _tokens) await renew();
      final next = _tokens ?? (throw SignedOut());
      return _server.get<T>(path, options: Options(headers: {'Authorization': 'Bearer ${next.access}'}));
    }
  }

  /// Only one renewal runs at a time; the others wait for it.
  Future<void> renew() => _renewing ??= _renew().whenComplete(() => _renewing = null);

  Future<void> _renew() async {
    final old = _tokens ?? (throw SignedOut());
    // The answer can be lost on the way. For 30 seconds the server gives the same one again.
    for (var tries = 1; ; tries++) {
      try {
        return await _ask({'refresh_token': old.refresh});
      } on DioException catch (fault) {
        if (fault.response?.statusCode == 401) {
          if (_tokens == old) await forget(); // otherwise somebody else has signed in
          throw SignedOut();
        }
        if (fault.response != null || tries == 3) rethrow;
        await Future<void>.delayed(_pause);
      }
    }
  }

  Future<void> _ask(Map<String, String> question) async {
    final before = _tokens;
    final answer = (await _server.post<Map<String, dynamic>>('/auth/app/token', data: jsonEncode(question))).data!;
    final refresh = answer['refresh_token'] as String;
    // Saved before it is used: if the app stops in between, the old token is no longer worth anything.
    // Whoever signed out in the meantime stays signed out.
    if (_tokens != before) throw SignedOut();
    try {
      await _save(refresh);
    } on Exception {
      // The old token is worth nothing any more, so this one counts all the same. The next renewal saves again.
    }
    if (_tokens != before) throw SignedOut();
    _tokens = (
      access: answer['access_token'] as String,
      refresh: refresh,
      renewAt: DateTime.now().add(Duration(seconds: answer['expires_in'] as int) - const Duration(minutes: 1)),
    );
  }
}
