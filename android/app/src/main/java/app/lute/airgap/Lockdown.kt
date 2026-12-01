package app.lute.airgap

import android.app.Activity
import android.app.ActivityManager
import android.app.admin.DeviceAdminReceiver
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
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
 * no third-party accessibility services or keyboards, and no screen
 * capture. Factory reset stays allowed. "Release this phone" undoes all of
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

    /**
     * Opens Android's airplane mode settings. Lock-task mode hides quick
     * settings, so in tier 2 this is the only way to turn it on.
     */
    fun openAirplaneSettings()
}

/** A phone where the app is not device owner, and cannot become one. */
object NoDevice : Device {
    override val owner = false
    override fun lockDown() {}
    override fun release() {}
    override val airplaneMode = true
    override fun openAirplaneSettings() {}
}

/**
 * The real phone. [required] are the user restrictions the Go policy
 * requires (Backend.policyRestrictions).
 */
class AndroidDevice(private val activity: Activity, private val required: List<String>) : Device {
    private val dpm = activity.getSystemService(DevicePolicyManager::class.java)
    private val admin = ComponentName(activity, AdminReceiver::class.java)
    private val pkg = activity.packageName

    override val airplaneMode
        get() = Settings.Global.getInt(activity.contentResolver, Settings.Global.AIRPLANE_MODE_ON, 0) != 0

    override fun openAirplaneSettings() {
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

    override fun lockDown() {
        if (!owner) return
        for (r in required) dpm.addUserRestriction(admin, r)
        // Never DISALLOW_AIRPLANE_MODE: it forbids airplane mode, and
        // switches it off. Cleared in case an earlier build set it.
        if (Build.VERSION.SDK_INT >= 28) dpm.clearUserRestriction(admin, UserManager.DISALLOW_AIRPLANE_MODE)
        // Only Android's own accessibility services and keyboards.
        dpm.setPermittedAccessibilityServices(admin, emptyList())
        dpm.setPermittedInputMethods(admin, emptyList())
        dpm.setScreenCaptureDisabled(admin, true)
        // Also takes back Settings, if openAirplaneSettings let it in.
        dpm.setLockTaskPackages(admin, arrayOf(pkg))
        if (Build.VERSION.SDK_INT >= 28) {
            // The power menu, to switch off, and the phone's own screen lock.
            // Quick settings stay hidden in lock-task mode whatever is
            // allowed here (tried on a phone), hence openAirplaneSettings.
            dpm.setLockTaskFeatures(
                admin,
                DevicePolicyManager.LOCK_TASK_FEATURE_GLOBAL_ACTIONS or DevicePolicyManager.LOCK_TASK_FEATURE_KEYGUARD,
            )
        }
        if (!lockTask(activity)) activity.startLockTask()
    }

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
        dpm.clearDeviceOwnerApp(pkg)
    }

    companion object {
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
