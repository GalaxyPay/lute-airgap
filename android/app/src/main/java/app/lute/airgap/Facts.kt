package app.lute.airgap

import android.accessibilityservice.AccessibilityServiceInfo
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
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
            .put("debuggingEnabled", debugging(context))
            .put("deviceOwner", dpm?.isDeviceOwnerApp(context.packageName) == true)
            .put("lockTask", AndroidDevice.lockTask(context))
            .put("restrictions", JSONArray(AndroidDevice.restrictions(context)))
            .toString()
    }

    /**
     * Whether the phone is on any network, which other apps could use. If
     * that cannot be asked, it counts as connected: the keys stay locked.
     */
    private fun connected(context: Context): Boolean {
        val cm = context.getSystemService(ConnectivityManager::class.java) ?: return true
        return cm.activeNetwork != null
    }

    /**
     * USB debugging, or wireless debugging (Android 11), which is adb too,
     * with its own switch. If Android refuses to say, it counts as on: the
     * keys stay locked.
     */
    private fun debugging(context: Context): Boolean = try {
        global(context, Settings.Global.ADB_ENABLED) || global(context, ADB_WIFI_ENABLED)
    } catch (e: Exception) {
        true
    }

    private fun setting(context: Context, name: String) = Settings.Global.getInt(context.contentResolver, name, 0)

    private fun global(context: Context, name: String) = setting(context, name) != 0

    // wifi_on: 0 off, 1 on, 2 on with airplane mode, 3 off for airplane mode
    // (it was on before). bluetooth_on: 0 off, 1 on, 2 off for airplane mode.
    // Seen on a phone in airplane mode: wifi_on 3, bluetooth_on 2.
    private val WIFI_RADIO_ON = setOf(1, 2)
    // Settings.Global.ADB_WIFI_ENABLED is hidden from apps; the name is stable
    // since Android 11, and reads as 0 where it does not exist.
    private const val ADB_WIFI_ENABLED = "adb_wifi_enabled"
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
     * Every enabled accessibility service, each with whether it is part of
     * the phone's system image. Any of them could read the screen and slide
     * to sign; the core decides which keep the keys locked.
     *
     * Two sources, together: the services running now, and the setting
     * that lists every enabled one. The first misses a service that is
     * enabled but not bound at this moment, or that declares no feedback
     * type, on some Android versions; the second misses nothing enabled.
     * A service named in the setting that cannot be found installed is
     * reported too, as not the system's. If accessibility cannot be asked
     * at all, that is reported as such a service, so the keys stay locked.
     */
    private fun accessibilityServices(context: Context): List<JSONObject> {
        fun service(name: String, system: Boolean) = JSONObject().put("name", name).put("system", system)
        val am = context.getSystemService(AccessibilityManager::class.java)
            ?: return listOf(service("(accessibility services could not be checked)", false))
        fun system(info: AccessibilityServiceInfo) =
            (info.resolveInfo.serviceInfo.applicationInfo.flags and ApplicationInfo.FLAG_SYSTEM) != 0
        fun component(info: AccessibilityServiceInfo) =
            ComponentName(info.resolveInfo.serviceInfo.packageName, info.resolveInfo.serviceInfo.name)

        // By name; a service seen both ways is listed once.
        val found = linkedMapOf<String, Boolean>()
        am.getEnabledAccessibilityServiceList(AccessibilityServiceInfo.FEEDBACK_ALL_MASK)
            .forEach { found[it.id] = system(it) }

        val cr = context.contentResolver
        if (Settings.Secure.getInt(cr, Settings.Secure.ACCESSIBILITY_ENABLED, 0) != 0) {
            val installed = am.installedAccessibilityServiceList.associateBy(::component)
            Settings.Secure.getString(cr, Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES).orEmpty()
                .split(':').filter { it.isNotBlank() }
                .forEach { entry ->
                    val info = ComponentName.unflattenFromString(entry)?.let { installed[it] }
                    if (info == null) found[entry] = false else found[info.id] = system(info)
                }
        }
        return found.map { (name, system) -> service(name, system) }
    }
}
