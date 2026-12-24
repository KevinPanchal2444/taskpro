package io.github.kevinpanchal2444.taskpro

import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import java.security.KeyStore

class MainActivity : FlutterActivity() {
    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "taskpro/authorities").setMethodCallHandler { call, result ->
            if (call.method == "installed") result.success(installedAuthorities()) else result.notImplemented()
        }
    }

    /** The certificate authorities that a person or an organisation has added to this phone. */
    private fun installedAuthorities(): List<ByteArray> {
        val store = KeyStore.getInstance("AndroidCAStore").apply { load(null) }
        return store.aliases().toList().filter { it.startsWith("user:") }.mapNotNull { store.getCertificate(it)?.encoded }
    }
}
