package app.lute.airgap

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.os.Bundle
import android.os.SystemClock
import android.view.MotionEvent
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
 * about 3 s per unlock on a 2.7 GB phone. It runs in a short-lived process
 * (Kdf.kt), so the memory goes back to Android after each use.
 */
private const val KDF_MIB = 512L

class MainActivity : ComponentActivity() {
    private lateinit var app: App
    private lateinit var device: AndroidDevice

    private val radios = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) = app.airgapChanged()
    }

    private val networks = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) = runOnUiThread { app.airgapChanged() }
        override fun onLost(network: Network) = runOnUiThread { app.airgapChanged() }
    }

    /**
     * Registered from onCreate to onDestroy, not only while started: the
     * file picker for an update runs over this activity, which is stopped
     * then, and in tier 2 there is no Home button to leave the picker. The
     * screen going off brings this activity back over the picker, which
     * closes it, and goes to Unlock.
     */
    private val screenOff = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if (device.readingStick) {
                // Allowed with the screen off: a device owner may start
                // activities from the background.
                runCatching {
                    startActivity(
                        Intent(this@MainActivity, MainActivity::class.java)
                            .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP),
                    )
                }
            }
            app.screenOff()
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // No screenshots, screen recording or app-switcher thumbnails.
        window.setFlags(WindowManager.LayoutParams.FLAG_SECURE, WindowManager.LayoutParams.FLAG_SECURE)
        val prefs = getSharedPreferences("settings", MODE_PRIVATE)
        val settings = object : App.Settings {
            override var autoLockSeconds: Long
                get() = prefs.getLong("autoLock", DEFAULT_AUTO_LOCK)
                set(v) = prefs.edit().putLong("autoLock", v).apply()
            override var theme: String
                get() = prefs.getString("theme", "system") ?: "system"
                set(v) = prefs.edit().putString("theme", v).apply()
        }
        val backend = GoBackend(File(filesDir, "keys").apply { mkdirs() }, KDF_MIB, RemoteKeyDeriver(applicationContext))
        device = AndroidDevice(this, backend.policyRestrictions())
        app = App(backend, { Facts.gather(applicationContext) }, lifecycleScope, settings, device)
        setContent { AirgapTheme(app.theme) { AppRoot(app) } }
        InstallEvents.listener = { text -> runOnUiThread { app.installFailed(text) } }
        ContextCompat.registerReceiver(
            this, screenOff, IntentFilter(Intent.ACTION_SCREEN_OFF), ContextCompat.RECEIVER_NOT_EXPORTED,
        )
        // Touches are ignored while another app draws over this one, so an
        // overlay cannot trick the user into sliding to sign.
        findViewById<View>(android.R.id.content).filterTouchesWhenObscured = true
    }

    override fun onStart() {
        super.onStart()
        ContextCompat.registerReceiver(
            this, radios, IntentFilter(Intent.ACTION_AIRPLANE_MODE_CHANGED), ContextCompat.RECEIVER_NOT_EXPORTED,
        )
        // Any network coming or going: Wi-Fi turned on in airplane mode,
        // say. Called off the main thread.
        getSystemService(ConnectivityManager::class.java).registerDefaultNetworkCallback(networks)
        app.airgapChanged()
    }

    override fun onDestroy() {
        InstallEvents.listener = null
        unregisterReceiver(screenOff)
        super.onDestroy()
    }

    override fun onResume() {
        super.onResume()
        // Tier 2: applied at every start, so a restriction lifted for an
        // update, or by anything else, comes back.
        device.lockDown()
    }

    override fun onStop() {
        unregisterReceiver(radios)
        getSystemService(ConnectivityManager::class.java).unregisterNetworkCallback(networks)
        // Leaving the app locks the keys, whatever the auto-lock.
        app.lock()
        super.onStop()
    }

    override fun onUserInteraction() {
        super.onUserInteraction()
        app.interaction()
    }

    /**
     * Every touch's time goes into the entropy mixed into new keys, as every
     * key press does on the stick: the time only, never where the finger
     * was, so nothing about what was typed is kept.
     */
    override fun dispatchTouchEvent(ev: MotionEvent): Boolean {
        when (ev.actionMasked) {
            MotionEvent.ACTION_DOWN, MotionEvent.ACTION_UP,
            MotionEvent.ACTION_POINTER_DOWN, MotionEvent.ACTION_POINTER_UP,
            -> app.backend.addTiming(SystemClock.elapsedRealtimeNanos())
        }
        return super.dispatchTouchEvent(ev)
    }
}
