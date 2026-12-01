package app.lute.airgap

import android.accessibilityservice.AccessibilityServiceInfo
import android.app.admin.DevicePolicyManager
import android.content.Context
import android.content.pm.ApplicationInfo
import android.net.ConnectivityManager
import android.nfc.NfcAdapter
import android.provider.Settings
import android.view.accessibility.AccessibilityManager
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.net.InetSocketAddress
import java.net.Socket

/**
 * Gathers what the airgap policy needs to know about the phone, as the
 * FactsJSON the Go core reads. It only reports; the core decides. Call it
 * off the main thread: it tries a socket.
 */
object Facts {
    fun gather(context: Context): String {
        val dpm = context.getSystemService(DevicePolicyManager::class.java)
        return JSONObject()
            .put("socketOpened", socketOpens())
            .put("networkConnected", connected(context))
            .put("airplaneMode", global(context, Settings.Global.AIRPLANE_MODE_ON))
            // Both settings say more than on or off; see the values below.
            .put("wifiOn", setting(context, Settings.Global.WIFI_ON) in WIFI_RADIO_ON)
            .put("bluetoothOn", setting(context, Settings.Global.BLUETOOTH_ON) == BLUETOOTH_RADIO_ON)
            .put("nfcOn", NfcAdapter.getDefaultAdapter(context)?.isEnabled == true)
            .put("accessibilityServices", JSONArray(accessibilityServices(context)))
            .put("debuggingEnabled", global(context, Settings.Global.ADB_ENABLED))
            .put("deviceOwner", dpm?.isDeviceOwnerApp(context.packageName) == true)
            .put("lockTask", AndroidDevice.lockTask(context))
            .put("restrictions", JSONArray(AndroidDevice.restrictions(context)))
            .toString()
    }

    /** Whether the phone is on any network, which other apps could use. */
    private fun connected(context: Context): Boolean =
        context.getSystemService(ConnectivityManager::class.java)?.activeNetwork != null

    private fun setting(context: Context, name: String) = Settings.Global.getInt(context.contentResolver, name, 0)

    private fun global(context: Context, name: String) = setting(context, name) != 0

    // wifi_on: 0 off, 1 on, 2 on with airplane mode, 3 off for airplane mode
    // (it was on before). bluetooth_on: 0 off, 1 on, 2 off for airplane mode.
    // Seen on a phone in airplane mode: wifi_on 3, bluetooth_on 2.
    private val WIFI_RADIO_ON = setOf(1, 2)
    private const val BLUETOOTH_RADIO_ON = 1

    /**
     * Whether the app could open a network socket. Without the INTERNET
     * permission Android refuses the socket itself (EPERM or EACCES); any
     * other failure means a socket was made, which should be impossible.
     */
    private fun socketOpens(): Boolean = try {
        Socket().use { it.connect(InetSocketAddress("192.0.2.1", 9), 200) }
        true
    } catch (e: SecurityException) {
        false
    } catch (e: IOException) {
        val m = e.message.orEmpty()
        !(m.contains("EPERM") || m.contains("EACCES"))
    }

    /**
     * Enabled accessibility services that are not part of the phone's
     * system image. Any of them could read the screen and slide to sign.
     */
    private fun accessibilityServices(context: Context): List<String> {
        val am = context.getSystemService(AccessibilityManager::class.java) ?: return emptyList()
        return am.getEnabledAccessibilityServiceList(AccessibilityServiceInfo.FEEDBACK_ALL_MASK)
            .filter { (it.resolveInfo.serviceInfo.applicationInfo.flags and ApplicationInfo.FLAG_SYSTEM) == 0 }
            .map { it.id }
    }
}
