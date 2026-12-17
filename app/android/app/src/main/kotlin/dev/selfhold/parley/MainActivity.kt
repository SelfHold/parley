package dev.selfhold.parley

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.view.WindowManager
import io.flutter.embedding.android.FlutterFragmentActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import java.util.concurrent.Executors

// A FragmentActivity: BiometricPrompt needs one.
class MainActivity : FlutterFragmentActivity() {
    private val worker = Executors.newSingleThreadExecutor()

    // Links the app was opened with (tg://, https://t.me), kept until the
    // app takes them ("dev.selfhold.parley/links", lib/data/link_inbox.dart).
    private val pendingLinks = mutableListOf<String>()
    private var links: MethodChannel? = null

    // "enable" on the contacts channel waits here for the permission dialog.
    private var contactsResult: MethodChannel.Result? = null

    private fun keepLink(intent: Intent?) {
        if (intent?.action != Intent.ACTION_VIEW) return
        val link = intent.dataString ?: return
        pendingLinks.add(link)
        links?.invokeMethod("changed", null)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        keepLink(intent)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // Not again when the activity is recreated: that link was taken.
        if (savedInstanceState == null) keepLink(intent)
        // Android 13+: message notifications need the user's consent.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 1)
        }
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode != CONTACTS_REQUEST) return
        val result = contactsResult ?: return
        contactsResult = null
        val ok = PhoneBook.granted(this)
        if (!ok) return result.success(false)
        worker.execute {
            PhoneBook.setEnabled(this, true)
            runOnUiThread { result.success(true) }
        }
    }

    override fun onResume() {
        super.onResume()
        Core.visible = true
    }

    override fun onPause() {
        Core.visible = false
        super.onPause()
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "dev.selfhold.parley/biometric").setMethodCallHandler(Biometric(this))
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "dev.selfhold.parley/files").setMethodCallHandler(Files(this, worker))
        links = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "dev.selfhold.parley/links").also {
            it.setMethodCallHandler { call, result ->
                if (call.method != "take") return@setMethodCallHandler result.notImplemented()
                result.success(pendingLinks.toList())
                pendingLinks.clear()
            }
        }
        // The video player keeps the screen on while it plays.
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "dev.selfhold.parley/wakelock").setMethodCallHandler { call, result ->
            if (call.method != "toggle") return@setMethodCallHandler result.notImplemented()
            if (call.arguments == true) {
                window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            } else {
                window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            }
            result.success(null)
        }
        // Phone book sync (PhoneBook.kt), from Settings.
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "dev.selfhold.parley/contacts").setMethodCallHandler { call, result ->
            when (call.method) {
                "state" -> result.success(mapOf("enabled" to (PhoneBook.enabled(this) && PhoneBook.granted(this))))
                // Asks for the contacts permissions when needed; true when it is on.
                "enable" -> if (PhoneBook.granted(this)) {
                    worker.execute {
                        PhoneBook.setEnabled(this, true)
                        runOnUiThread { result.success(true) }
                    }
                } else {
                    contactsResult?.success(false)
                    contactsResult = result
                    requestPermissions(PhoneBook.PERMISSIONS, CONTACTS_REQUEST)
                }
                // Off: Parley's entries leave the phone book.
                "disable" -> worker.execute {
                    PhoneBook.setEnabled(this, false)
                    runOnUiThread { result.success(null) }
                }
                else -> result.notImplemented()
            }
        }
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "dev.selfhold.parley/core").setMethodCallHandler { call, result ->
            when (call.method) {
                // Starts the core (if needed) and returns where the UI connects.
                "start" -> worker.execute {
                    try {
                        val e = Core.start(this)
                        runCatching { CoreService.start(this) }
                        runOnUiThread { result.success(mapOf("socket" to e.socket, "token" to e.token)) }
                    } catch (t: Throwable) {
                        runOnUiThread { result.error("core", t.message, null) }
                    }
                }
                // Shard, to unlock it or answer a pairing request.
                "openShard" -> {
                    val i = packageManager.getLaunchIntentForPackage(Shard.PACKAGE)
                    if (i == null) {
                        result.error("shard", "Shard is not installed", null)
                    } else {
                        startActivity(i)
                        result.success(null)
                    }
                }
                // "all", "mentions" or "off": what message notifications show.
                "notifications" -> {
                    Notifications.setMode(this, call.arguments as? String ?: "all")
                    result.success(null)
                }
                // "en" or "ru": the UI language picked in the app, for notifications.
                "language" -> {
                    Notifications.setLanguage(this, call.arguments as? String ?: "en")
                    result.success(null)
                }
                else -> result.notImplemented()
            }
        }
    }

    private companion object {
        const val CONTACTS_REQUEST = 2
    }
}
