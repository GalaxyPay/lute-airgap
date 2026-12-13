package app.lute.airgap

import android.app.Activity
import android.app.ActivityManager
import android.app.admin.DeviceAdminReceiver
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.os.Build
import android.os.UserManager
import android.provider.Settings
import android.content.Intent

/*
 * Tier 2: the app as device owner of a reset phone.
 *
 * Android grants device-owner status only on a phone with no accounts, by
 * `adb shell dpm set-device-owner app.lute.airgap/.AdminReceiver`. The same
 * APK runs as tier 1 everywhere else: AdminReceiver is inert until then.
 *
 * As device owner the app locks the phone down at every start: the user
 * restrictions the Go policy names, lock-task mode so only this app runs,
 * itself as the home screen so a restarted phone comes up in it,
 * no third-party accessibility services or keyboards, no screen capture,
 * and no Android lock screen, so the phone wakes into the app's own Unlock
 * screen. Factory reset stays allowed. "Release this phone" undoes all of
 * it and gives up device ownership, after which the app uninstalls normally.
 */

/** Device admin entry point; does nothing itself. */
class AdminReceiver : DeviceAdminReceiver()

/** What the app needs from the phone's device-owner side. */
interface Device {
    /** True when this app is device owner (tier 2). */
    val owner: Boolean

    /** Applies the lockdown; does nothing in tier 1. */
    fun lockDown()

    /** Undoes the lockdown and gives up device ownership. */
    fun release()

    /** Whether airplane mode is on. */
    val airplaneMode: Boolean

    /** Whether the phone is on any network. */
    val connected: Boolean

    /**
     * Opens Android's network settings, with airplane mode, Wi-Fi and
     * mobile data. Lock-task mode hides quick settings, so in tier 2 this
     * is the only way to change them.
     */
    fun openNetworkSettings()

    /**
     * Before [picker] opens to choose an update on a USB stick. In tier 2
     * this lets the stick mount and the picker run; endReadingStick takes
     * both back, and so does the next lockDown once reading is over.
     */
    fun beginReadingStick(picker: Intent) {}

    fun endReadingStick() {}

    /** True from beginReadingStick until endReadingStick: the picker may be open. */
    val readingStick: Boolean get() = false

    /** Installs a checked update over this app (Update.kt). */
    fun install(apk: ByteArray) {}
}

/** A phone where the app is not device owner, and cannot become one. */
object NoDevice : Device {
    override val owner = false
    override fun lockDown() {}
    override fun release() {}
    override val airplaneMode = true
    override val connected = false
    override fun openNetworkSettings() {}
}

/**
 * The real phone. [required] are the user restrictions the Go policy
 * requires (Backend.policyRestrictions).
 */
class AndroidDevice(private val activity: Activity, private val required: List<String>) : Device {
    private val dpm = activity.getSystemService(DevicePolicyManager::class.java)
    private val admin = ComponentName(activity, AdminReceiver::class.java)
    private val pkg = activity.packageName
    /** The manifest's home-screen alias of MainActivity, off in tier 1. */
    private val home = ComponentName(pkg, "app.lute.airgap.HomeAlias")

    override val airplaneMode
        get() = Settings.Global.getInt(activity.contentResolver, Settings.Global.AIRPLANE_MODE_ON, 0) != 0

    override val connected
        get() = activity.getSystemService(android.net.ConnectivityManager::class.java)?.activeNetwork != null

    override fun openNetworkSettings() {
        val intent = Intent(Settings.ACTION_AIRPLANE_MODE_SETTINGS)
        // In tier 2, Settings may run in lock-task mode until the app is
        // back in front, when lockDown takes it out again.
        if (owner) {
            val settings = intent.resolveActivity(activity.packageManager)?.packageName ?: return
            dpm.setLockTaskPackages(admin, arrayOf(pkg, settings))
        }
        activity.startActivity(intent)
    }

    override val owner get() = dpm.isDeviceOwnerApp(pkg)

    /** Set while an update is read from a stick; see beginReadingStick. */
    @Volatile private var picker: String? = null

    override val readingStick get() = picker != null

    override fun lockDown() {
        if (!owner) return
        val reading = picker
        for (r in required) {
            if (reading != null && r in STICK) continue
            dpm.addUserRestriction(admin, r)
        }
        // Never DISALLOW_AIRPLANE_MODE: it forbids airplane mode, and
        // switches it off. Cleared in case an earlier build set it.
        if (Build.VERSION.SDK_INT >= 28) dpm.clearUserRestriction(admin, UserManager.DISALLOW_AIRPLANE_MODE)
        // Only Android's own accessibility services and keyboards.
        dpm.setPermittedAccessibilityServices(admin, emptyList())
        dpm.setPermittedInputMethods(admin, emptyList())
        dpm.setScreenCaptureDisabled(admin, true)
        // No Android lock screen, and with it none of the notifications
        // shown there, which lock-task mode cannot dismiss: the phone wakes
        // into this app, whose keys lock whenever the screen goes off.
        // Android refuses this while a PIN, pattern or password is set,
        // and then its own lock screen stays.
        dpm.setKeyguardDisabled(admin, true)
        // Also takes back Settings, if openNetworkSettings let it in.
        dpm.setLockTaskPackages(admin, listOfNotNull(pkg, reading).toTypedArray())
        if (Build.VERSION.SDK_INT >= 28) {
            // The power menu, to switch off, and the phone's own screen
            // lock, where it has one (see setKeyguardDisabled above).
            // Quick settings stay hidden in lock-task mode whatever is
            // allowed here (tried on a phone), hence openNetworkSettings.
            dpm.setLockTaskFeatures(
                admin,
                DevicePolicyManager.LOCK_TASK_FEATURE_GLOBAL_ACTIONS or DevicePolicyManager.LOCK_TASK_FEATURE_KEYGUARD,
            )
        }
        makeHome()
        if (!lockTask(activity)) activity.startLockTask()
    }

    /**
     * Makes this app the home screen, for good: lock-task mode starts only
     * once the app is in front, and after a restart that would otherwise
     * be the stock launcher, with every preinstalled app a tap away.
     */
    private fun makeHome() {
        val pm = activity.packageManager
        if (pm.getComponentEnabledSetting(home) == PackageManager.COMPONENT_ENABLED_STATE_ENABLED) return
        pm.setComponentEnabledSetting(home, PackageManager.COMPONENT_ENABLED_STATE_ENABLED, PackageManager.DONT_KILL_APP)
        val filter = IntentFilter(Intent.ACTION_MAIN).apply {
            addCategory(Intent.CATEGORY_HOME)
            addCategory(Intent.CATEGORY_DEFAULT)
        }
        dpm.clearPackagePersistentPreferredActivities(admin, pkg)
        dpm.addPersistentPreferredActivity(admin, filter, home)
    }

    override fun beginReadingStick(picker: Intent) {
        if (!owner) return
        val app = picker.resolveActivity(activity.packageManager)?.packageName ?: return
        this.picker = app
        dpm.setLockTaskPackages(admin, arrayOf(pkg, app))
        for (r in STICK) dpm.clearUserRestriction(admin, r)
    }

    override fun endReadingStick() {
        if (picker == null) return
        picker = null
        if (!owner) return
        for (r in STICK) dpm.addUserRestriction(admin, r)
        dpm.setLockTaskPackages(admin, arrayOf(pkg))
    }

    override fun install(apk: ByteArray) = installUpdate(activity, apk, owner, admin)

    override fun release() {
        if (!owner) return
        if (lockTask(activity)) activity.stopLockTask()
        dpm.setLockTaskPackages(admin, emptyArray())
        for (r in required) dpm.clearUserRestriction(admin, r)
        // Cleared even if never set: an older version may have set it.
        dpm.clearUserRestriction(admin, UserManager.DISALLOW_DEBUGGING_FEATURES)
        if (Build.VERSION.SDK_INT >= 28) dpm.clearUserRestriction(admin, UserManager.DISALLOW_AIRPLANE_MODE)
        dpm.setPermittedAccessibilityServices(admin, null)
        dpm.setPermittedInputMethods(admin, null)
        dpm.setScreenCaptureDisabled(admin, false)
        dpm.setKeyguardDisabled(admin, false)
        // The stock launcher is the home screen again.
        dpm.clearPackagePersistentPreferredActivities(admin, pkg)
        activity.packageManager.setComponentEnabledSetting(
            home, PackageManager.COMPONENT_ENABLED_STATE_DEFAULT, PackageManager.DONT_KILL_APP,
        )
        dpm.clearDeviceOwnerApp(pkg)
    }

    companion object {
        /**
         * Lifted while an update is read from a stick. Android will not
         * mount a USB disk while either is set (StorageManagerService
         * isMountDisallowed; seen on a phone as "Ignoring mount due to
         * policy").
         */
        private val STICK = setOf(UserManager.DISALLOW_MOUNT_PHYSICAL_MEDIA, UserManager.DISALLOW_USB_FILE_TRANSFER)

        /** Whether the app is pinned in lock-task mode. */
        fun lockTask(context: Context): Boolean =
            context.getSystemService(ActivityManager::class.java).lockTaskModeState != ActivityManager.LOCK_TASK_MODE_NONE

        /** The user restrictions in force, by Android's name. */
        fun restrictions(context: Context): List<String> {
            val b = context.getSystemService(UserManager::class.java).userRestrictions
            return b.keySet().filter { b.getBoolean(it) }.sorted()
        }
    }
}
