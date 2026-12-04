package app.lute.airgap

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.Uri
import android.os.Build
import android.os.UserManager
import java.io.IOException

/*
 * Self-update from a USB stick, in both tiers.
 *
 * The update is lute-airgap-android-update-<version>.tar: the APK and its minisign
 * signature, checked by the Go core (CheckUpdate) against the release keys
 * built in. Android then also requires the same APK signing key and a
 * higher version code.
 *
 * Tier 2 lifts restrictions only while they are needed and puts them
 * back straight after, and again at every start (Device.lockDown):
 * no_physical_media and no_usb_file_transfer while the file is read from
 * the stick (Android mounts no USB disk while either is set), and
 * no_install_apps, which binds the device owner too, while it installs.
 * The device owner installs without a prompt; tier 1 gets Android's.
 */

/** The largest update file read, as the core's MaxUpdateBytes. */
const val MAX_UPDATE_BYTES = 96 shl 20

/**
 * Reads at most [MAX_UPDATE_BYTES] from [uri]; a bigger file is refused
 * without being read to the end.
 */
fun readUpdate(context: Context, uri: Uri): ByteArray {
    val input = context.contentResolver.openInputStream(uri) ?: throw IOException("The file could not be opened")
    input.use {
        val out = java.io.ByteArrayOutputStream()
        val buf = ByteArray(1 shl 16)
        while (true) {
            val n = it.read(buf)
            if (n < 0) break
            out.write(buf, 0, n)
            if (out.size() > MAX_UPDATE_BYTES) throw IOException("That file is too big to be an update")
        }
        return out.toByteArray()
    }
}

/** Lifted for an install; Android checks them when the session is made. */
private val INSTALL = listOf(UserManager.DISALLOW_INSTALL_APPS, UserManager.DISALLOW_INSTALL_UNKNOWN_SOURCES)

/**
 * Installs [apk] over this app with a PackageInstaller session. In tier 2
 * the install restrictions are lifted first and put back if anything
 * fails here; otherwise when the installer answers (InstallReceiver), or in
 * the new version (UpdatedReceiver), or at the next start regardless.
 */
fun installUpdate(context: Context, apk: ByteArray, owner: Boolean, admin: android.content.ComponentName) {
    val dpm = context.getSystemService(android.app.admin.DevicePolicyManager::class.java)
    if (owner) for (r in INSTALL) dpm.clearUserRestriction(admin, r)
    try {
        val installer = context.packageManager.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
        params.setAppPackageName(context.packageName)
        val id = installer.createSession(params)
        installer.openSession(id).use { session ->
            session.openWrite("update.apk", 0, apk.size.toLong()).use { out ->
                out.write(apk)
                session.fsync(out)
            }
            val flags = if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0
            val status = PendingIntent.getBroadcast(
                context, id, Intent(context, InstallReceiver::class.java), flags or PendingIntent.FLAG_UPDATE_CURRENT,
            )
            session.commit(status.intentSender)
        }
    } catch (e: Exception) {
        restoreInstallRestriction(context)
        throw e
    }
}

/** Puts the install restrictions back, if this app is device owner. */
fun restoreInstallRestriction(context: Context) {
    val dpm = context.getSystemService(android.app.admin.DevicePolicyManager::class.java)
    if (dpm.isDeviceOwnerApp(context.packageName)) {
        val admin = android.content.ComponentName(context, AdminReceiver::class.java)
        for (r in INSTALL) dpm.addUserRestriction(admin, r)
    }
}

/** What became of an install, for the app's screen. */
object InstallEvents {
    /** Set by the app while it is running; called on the main thread. */
    @Volatile
    var listener: ((String) -> Unit)? = null
}

/** The installer's answer to a session commit. */
class InstallReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        when (intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                // Tier 1: Android asks the user to confirm.
                @Suppress("DEPRECATION")
                val confirm = intent.getParcelableExtra<Intent>(Intent.EXTRA_INTENT) ?: return
                context.startActivity(confirm.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            }
            PackageInstaller.STATUS_SUCCESS -> {
                // Usually not seen: the new version replaces this process.
                restoreInstallRestriction(context)
            }
            else -> {
                restoreInstallRestriction(context)
                val why = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE).orEmpty()
                InstallEvents.listener?.invoke("The update was not installed. $why".trim())
            }
        }
    }
}

/**
 * Runs in the new version once it has replaced the old: puts the
 * install restriction back and opens the app again.
 */
class UpdatedReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_MY_PACKAGE_REPLACED) return
        restoreInstallRestriction(context)
        context.startActivity(
            Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
    }
}
