import 'dart:async';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import 'data/repositories/session.dart';
import 'data/services/browser_sign_in.dart';
import 'data/services/system_key_store.dart';

/// The server to sign in at. The screen that asks for it comes in phase 5.
const server = String.fromEnvironment('server', defaultValue: 'http://127.0.0.1:8089');

Session openSession(KeyStore keys) =>
    Session(Dio(BaseOptions(baseUrl: server, connectTimeout: const Duration(seconds: 10), receiveTimeout: const Duration(seconds: 10))), keys);

void main() => runApp(
  SignInTrial(
    session: openSession(SystemKeyStore()),
    openBrowser: (page) => launchUrl(page, mode: LaunchMode.externalApplication),
  ),
);

/// One button that tries the way to the browser and back (P0-06).
class SignInTrial extends StatefulWidget {
  const SignInTrial({super.key, required this.session, required this.openBrowser});

  final Session session;
  final Future<bool> Function(Uri page) openBrowser;

  @override
  State<SignInTrial> createState() => _SignInTrialState();
}

class _SignInTrialState extends State<SignInTrial> {
  String _status = 'Signed out';
  bool _signedIn = false;
  Completer<void>? _waiting;

  @override
  void initState() {
    super.initState();
    unawaited(
      _try(() async {
        if (await widget.session.restore()) await _greet();
      }),
    );
  }

  Future<void> _greet() async {
    final me = await widget.session.get<Map<String, dynamic>>('/me');
    _show('Signed in as ${me.data!['name']}', signedIn: true);
  }

  void _show(String status, {bool signedIn = false}) {
    if (!mounted) return;
    setState(() {
      _status = status;
      _signedIn = signedIn;
      _waiting = null;
    });
  }

  Future<void> _try(Future<void> Function() action) async {
    try {
      await action();
    } on SignInEnd catch (end) {
      _show(switch (end) {
        SignInEnd.cancelled || SignInEnd.refused => 'Sign-in was cancelled',
        SignInEnd.timedOut => 'No answer from the browser. Try again.',
        SignInEnd.noBrowser => 'The browser could not be opened',
      });
    } on SignedOut {
      _show('Sign in again');
    } on DioException catch (fault) {
      _show(fault.response?.statusCode == 401 ? 'Sign in again' : 'The server cannot be reached');
    }
  }

  Future<void> _signIn() => _try(() async {
    final waiting = Completer<void>();
    setState(() {
      _status = 'Go on in your browser';
      _waiting = waiting;
    });
    final code = await signInWithBrowser(server: Uri.parse(server), device: Platform.localHostname, openBrowser: widget.openBrowser, cancelled: waiting.future);
    _show('Signing in');
    await widget.session.signIn(code);
    await _greet();
  });

  Future<void> _signOut() async {
    await widget.session.forget();
    _show('Signed out');
  }

  @override
  Widget build(BuildContext context) {
    final waiting = _waiting;
    return MaterialApp(
      home: Scaffold(
        body: Center(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            spacing: 16,
            children: [
              Text(_status),
              if (waiting != null)
                FilledButton(onPressed: waiting.complete, child: const Text('Cancel'))
              else if (_signedIn)
                FilledButton(onPressed: _signOut, child: const Text('Sign out'))
              else
                FilledButton(onPressed: _signIn, child: const Text('Sign in')),
            ],
          ),
        ),
      ),
    );
  }
}
