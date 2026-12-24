import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';

/// On Android, Dart trusts only the certificate authorities that came with the phone. Organisations with an authority
/// of their own install it on their phones; browsers accept it then, and so should this app. Elsewhere Dart does it.
Future<void> trustInstalledAuthorities() async {
  if (!Platform.isAndroid) return;
  final installed = await const MethodChannel('taskpro/authorities').invokeListMethod<Uint8List>('installed') ?? [];
  for (final authority in installed) {
    final text = '-----BEGIN CERTIFICATE-----\n${base64.encode(authority)}\n-----END CERTIFICATE-----\n';
    try {
      SecurityContext.defaultContext.setTrustedCertificatesBytes(ascii.encode(text));
    } on TlsException {
      // One that cannot be read must not keep the others out.
    }
  }
}
