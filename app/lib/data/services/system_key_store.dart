import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import '../repositories/session.dart';

/// Keychain, Keystore, or on Windows a file that only the signed-in account can read.
class SystemKeyStore implements KeyStore {
  static const _storage = FlutterSecureStorage();

  @override
  Future<String?> read(String key) => _storage.read(key: key);

  @override
  Future<void> write(String key, String? value) => _storage.write(key: key, value: value);
}
