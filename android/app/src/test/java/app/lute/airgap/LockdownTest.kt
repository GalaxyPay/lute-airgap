package app.lute.airgap

import android.app.Activity
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.pm.PackageManager
import android.os.UserManager
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf

@RunWith(RobolectricTestRunner::class)
class LockdownTest {
    private val required = listOf(UserManager.DISALLOW_INSTALL_APPS, UserManager.DISALLOW_MOUNT_PHYSICAL_MEDIA)
    private val activity = Robolectric.buildActivity(Activity::class.java).setup().get()
    private val dpm = activity.getSystemService(DevicePolicyManager::class.java)
    private val admin = ComponentName(activity, AdminReceiver::class.java)
    private val device = AndroidDevice(activity, required)
    private val home = ComponentName(activity.packageName, "app.lute.airgap.HomeAlias")
    private fun homeSetting() = activity.packageManager.getComponentEnabledSetting(home)

    // Read as the app reads them for the policy (Facts).
    private fun restricted(r: String) = r in AndroidDevice.restrictions(activity)

    @Test fun tierOneChangesNothing() {
        assertFalse(device.owner)
        device.lockDown()
        assertTrue(AndroidDevice.restrictions(activity).isEmpty())
        assertFalse(AndroidDevice.lockTask(activity))
        assertEquals("a plain install is no launcher", PackageManager.COMPONENT_ENABLED_STATE_DEFAULT, homeSetting())
    }

    /** The manifest's home alias: off as installed, and MainActivity's. */
    @Test fun theHomeAliasIsOffUntilLockdown() {
        val manifest = java.io.File("src/main/AndroidManifest.xml").readText()
        val alias = Regex("<activity-alias[^>]*>").find(manifest)!!.value
        assertTrue(alias, "android:name=\".HomeAlias\"" in alias)
        assertTrue(alias, "android:enabled=\"false\"" in alias)
        assertTrue(alias, "android:targetActivity=\".MainActivity\"" in alias)
    }

    @Test fun deviceOwnerLocksDownAndReleases() {
        shadowOf(dpm).setDeviceOwner(admin)
        assertTrue(device.owner)
        device.lockDown()
        required.forEach { assertTrue(it, restricted(it)) }
        assertFalse("factory reset must stay allowed", restricted(UserManager.DISALLOW_FACTORY_RESET))
        // It forbids airplane mode rather than holding it on.
        assertFalse("airplane mode must never be restricted", restricted(UserManager.DISALLOW_AIRPLANE_MODE))
        assertEquals(listOf(activity.packageName), dpm.getLockTaskPackages(admin).toList())
        assertEquals(emptyList<String>(), dpm.getPermittedAccessibilityServices(admin))
        assertEquals(emptyList<String>(), dpm.getPermittedInputMethods(admin))
        assertEquals("home screen after a restart", PackageManager.COMPONENT_ENABLED_STATE_ENABLED, homeSetting())
        // Screen capture is not simulated by Robolectric; the window's
        // FLAG_SECURE blocks it regardless.

        device.release()
        required.forEach { assertFalse(it, restricted(it)) }
        assertTrue(dpm.getLockTaskPackages(admin).isEmpty())
        assertEquals("the stock launcher is home again", PackageManager.COMPONENT_ENABLED_STATE_DEFAULT, homeSetting())
        // Robolectric does not simulate giving up device ownership; that is
        // checked on a phone.
    }
}
