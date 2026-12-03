package app.lute.airgap

import android.app.Activity
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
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

    // Read as the app reads them for the policy (Facts).
    private fun restricted(r: String) = r in AndroidDevice.restrictions(activity)

    @Test fun tierOneChangesNothing() {
        assertFalse(device.owner)
        device.lockDown()
        assertTrue(AndroidDevice.restrictions(activity).isEmpty())
        assertFalse(AndroidDevice.lockTask(activity))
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
        // Screen capture is not simulated by Robolectric; the window's
        // FLAG_SECURE blocks it regardless.

        device.release()
        required.forEach { assertFalse(it, restricted(it)) }
        assertTrue(dpm.getLockTaskPackages(admin).isEmpty())
        // Robolectric does not simulate giving up device ownership; that is
        // checked on a phone.
    }
}
