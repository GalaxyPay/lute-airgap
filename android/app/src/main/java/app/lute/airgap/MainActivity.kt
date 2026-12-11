package app.lute.airgap

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import android.os.Bundle
import android.os.SystemClock
import android.view.InputDevice
import android.view.KeyEvent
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
 * Argon2id memory for the keystore, as on the stick: about 3 s per unlock,
 * measured on a phone with 2.7 GB of memory. It runs in a short-lived process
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
        val backend = GoBackend(File(filesDir, "keys").apply { mkdirs() }, KDF_MIB, AndroidHardwareKey(), RemoteKeyDeriver(applicationContext))
        device = AndroidDevice(this, backend.policyRestrictions())
        app = App(backend, { Facts.gather(applicationContext) }, lifecycleScope, settings, device)
        setContent { AirgapTheme(app.theme) { AppRoot(app) } }
        InstallEvents.listener = { text -> runOnUiThread { app.installFailed(text) } }
        ContextCompat.registerReceiver(
            this, screenOff, IntentFilter(Intent.ACTION_SCREEN_OFF), ContextCompat.RECEIVER_NOT_EXPORTED,
        )
        // Touches are ignored while another app draws over this one, so an
        // overlay cannot trick the user into sliding to sign. This covers a
        // touch on the overlay itself; dispatchTouchEvent below also refuses
        // touches while an overlay covers any part of the window, such as
        // the review above the slider. From Android 12 other apps' overlays
        // are not drawn over this window at all.
        findViewById<View>(android.R.id.content).filterTouchesWhenObscured = true
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) window.setHideOverlayWindows(true)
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
        refusal(ev)?.let { why ->
            // A gesture already under way (a slide) is cancelled, not left
            // half done.
            val cancel = MotionEvent.obtain(ev).apply { action = MotionEvent.ACTION_CANCEL }
            super.dispatchTouchEvent(cancel)
            cancel.recycle()
            if (ev.actionMasked == MotionEvent.ACTION_DOWN) app.message = why
            return true
        }
        when (ev.actionMasked) {
            MotionEvent.ACTION_DOWN, MotionEvent.ACTION_UP,
            MotionEvent.ACTION_POINTER_DOWN, MotionEvent.ACTION_POINTER_UP,
            -> app.backend.addTiming(SystemClock.elapsedRealtimeNanos())
        }
        return super.dispatchTouchEvent(ev)
    }

    /**
     * Keys from an external keyboard are ignored: the app types on its own
     * keyboard, and a USB or Bluetooth device that claims to be a keyboard
     * could otherwise answer for the user, as one can on the stick.
     */
    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        if (external(event.device)) {
            if (event.action == KeyEvent.ACTION_DOWN) app.message = EXTERNAL_INPUT
            return true
        }
        return super.dispatchKeyEvent(event)
    }

    /**
     * Why a touch is not the user's own on this screen, or null. A touch
     * from an external device (a USB or Bluetooth mouse or touch panel,
     * which a hostile cable or stick can pretend to be) is refused, as is
     * one while another app's window covers part of this one.
     */
    private fun refusal(ev: MotionEvent): String? {
        val obscured = MotionEvent.FLAG_WINDOW_IS_OBSCURED or
            (if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) MotionEvent.FLAG_WINDOW_IS_PARTIALLY_OBSCURED else 0)
        return when {
            ev.flags and obscured != 0 -> OVERLAY
            external(ev.device) -> EXTERNAL_INPUT
            else -> null
        }
    }

    private fun external(device: InputDevice?): Boolean =
        Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q && device?.isExternal == true

    private companion object {
        const val OVERLAY = "Another app is drawing over Lute Airgap, so touches are ignored. Close that app, or turn off its permission to appear on top, then try again."
        const val EXTERNAL_INPUT = "Input from a connected keyboard, mouse or other device is ignored. Use the phone's own screen."
    }
}
