package app.lute.airgap

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.os.Bundle
import android.view.View
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.core.content.ContextCompat
import androidx.lifecycle.lifecycleScope
import app.lute.airgap.ui.AirgapTheme
import app.lute.airgap.ui.AppRoot
import java.io.File

/**
 * Argon2id memory for the keystore, as on the stick. Spike 0b measured
 * about 3 s per unlock on a 2.7 GB phone. Step H moves the derivation to a
 * short-lived process, so the memory goes back to Android after each use.
 */
private const val KDF_MIB = 512L

class MainActivity : ComponentActivity() {
    private lateinit var app: App

    private val radios = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) = app.airgapChanged()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // No screenshots, screen recording or app-switcher thumbnails.
        window.setFlags(WindowManager.LayoutParams.FLAG_SECURE, WindowManager.LayoutParams.FLAG_SECURE)
        val prefs = getSharedPreferences("settings", MODE_PRIVATE)
        val settings = object : App.Settings {
            override var autoLockSeconds: Long
                get() = prefs.getLong("autoLock", AUTO_LOCKS.first().first)
                set(v) = prefs.edit().putLong("autoLock", v).apply()
        }
        val backend = GoBackend(File(filesDir, "keys").apply { mkdirs() }, KDF_MIB)
        app = App(backend, { Facts.gather(applicationContext) }, lifecycleScope, settings)
        setContent { AirgapTheme { AppRoot(app) } }
        // Touches are ignored while another app draws over this one, so an
        // overlay cannot trick the user into sliding to sign.
        findViewById<View>(android.R.id.content).filterTouchesWhenObscured = true
    }

    override fun onStart() {
        super.onStart()
        ContextCompat.registerReceiver(
            this, radios, IntentFilter(Intent.ACTION_AIRPLANE_MODE_CHANGED), ContextCompat.RECEIVER_NOT_EXPORTED,
        )
        app.airgapChanged()
    }

    override fun onStop() {
        unregisterReceiver(radios)
        // Leaving the app locks the keys, whatever the auto-lock.
        app.lock("Locked because Lute Airgap was left.")
        super.onStop()
    }

    override fun onUserInteraction() {
        super.onUserInteraction()
        app.interaction()
    }
}
