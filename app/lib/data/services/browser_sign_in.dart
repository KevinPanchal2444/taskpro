import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:crypto/crypto.dart';

/// What the browser brought back, and what the server needs to see that it is this app.
typedef SignInCode = ({String code, String verifier, String redirectUri});

/// Why there is no code. None of these is a fault of the program.
enum SignInEnd implements Exception { cancelled, refused, timedOut, noBrowser }

/// Lets the person sign in with the system's browser, so that this app never sees the password.
///
/// On Windows the browser comes back to a listener on 127.0.0.1, which is open only as long as this runs.
/// "localhost" is not used, because that name can point elsewhere.
Future<SignInCode> signInWithBrowser({
  required Uri server,
  required String device,
  required Future<bool> Function(Uri page) openBrowser,
  Future<void>? cancelled,
  Duration timeLimit = const Duration(minutes: 5),
}) async {
  final verifier = _random(), state = _random();
  final listener = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
  final redirectUri = 'http://127.0.0.1:${listener.port}/';
  final result = Completer<SignInCode>();
  void end(SignInEnd reason) => result.isCompleted ? null : result.completeError(reason);

  final timer = Timer(timeLimit, () => end(SignInEnd.timedOut));
  unawaited(cancelled?.then((_) => end(SignInEnd.cancelled)));
  final requests = listener.listen((request) async {
    final answer = request.uri.queryParameters;
    // Any web page can send requests here. Without the right state they change nothing.
    final fits = request.method == 'GET' && request.uri.path == '/' && answer['state'] == state && !result.isCompleted;
    final code = answer['code'];
    request.response
      ..statusCode = fits ? 200 : 404
      ..headers.contentType = ContentType.html
      ..headers.set('Cache-Control', 'no-store')
      ..headers.set('Content-Security-Policy', "default-src 'none'")
      ..persistentConnection = false
      ..write(fits ? '<!doctype html><title>Taskpro</title><p>You can close this window and go back to Taskpro.' : '');
    try {
      await request.response.close();
    } on IOException {
      // The browser is gone. The code still counts.
    }
    if (!fits) return;
    if (code == null) return end(SignInEnd.refused);
    if (!result.isCompleted) result.complete((code: code, verifier: verifier, redirectUri: redirectUri));
  });

  try {
    final page = server.replace(
      path: '/app-sign-in',
      queryParameters: {
        'redirect_uri': redirectUri,
        'state': state,
        'code_challenge': base64Url.encode(sha256.convert(ascii.encode(verifier)).bytes).replaceAll('=', ''),
        'code_challenge_method': 'S256',
        'device': device,
      },
    );
    openBrowser(page).then((opened) => opened ? null : end(SignInEnd.noBrowser), onError: (_) => end(SignInEnd.noBrowser)).ignore();
    return await result.future;
  } finally {
    timer.cancel();
    await requests.cancel();
    await listener.close();
  }
}

String _random() {
  final random = Random.secure();
  return base64Url.encode(List.generate(32, (_) => random.nextInt(256))).replaceAll('=', '');
}
