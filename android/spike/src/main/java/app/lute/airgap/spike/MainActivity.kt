package app.lute.airgap.spike

import android.app.Activity
import android.app.ActivityManager
import android.app.PendingIntent
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Intent
import android.content.pm.PackageInstaller
import android.graphics.Typeface
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.provider.Settings
import android.util.Log
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import app.lute.airgap.mobile.Mobile
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.net.InetSocketAddress
import java.net.Socket

/**
 * Spike 0 on a real phone: Argon2id cost, Falcon signing on arm64, and the
 * device-owner path for a self-update from a USB stick. Every line of the
 * log also goes to logcat, tag LASpike.
 */
class MainActivity : Activity() {
    private lateinit var out: TextView
    private val main = Handler(Looper.getMainLooper())
    private val dpm by lazy { getSystemService(DevicePolicyManager::class.java) }
    private val admin by lazy { ComponentName(this, AdminReceiver::class.java) }
    private val prefs by lazy { getSharedPreferences("spike", MODE_PRIVATE) }
    private var checkedApk: ByteArray? = null

    companion object {
        const val TAG = "LASpike"
        private const val PICK_UPDATE = 1
        private const val PASS = "spike passphrase one"
        private const val MAX_UPDATE = 96L * 1024 * 1024

        /** The recovery phrase of the interop test's seed, bytes 1 to 32. */
        private const val INTEROP_WORDS =
            "dizzy army link gate asthma dragon expect arch pave deal always baby category " +
                "age post bid actual good minimum script demand shy abstract ability move"

        /** Restrictions the spike applies: the app's, but adb stays usable. */
        private fun spikeRestrictions(): List<String> {
            val all = JSONArray(Mobile.policyRestrictions())
            return (0 until all.length()).map { all.getString(it) }.filter { it != "no_debugging_features" }
        }

        @Volatile var current: MainActivity? = null

        fun report(msg: String) {
            current?.log(msg) ?: Log.i(TAG, msg)
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        current = this
        val column = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(24, 24, 24, 24) }
        fun button(text: String, action: () -> Unit) =
            column.addView(Button(this).apply { this.text = text; isAllCaps = false; setOnClickListener { action() } })
        button("Phone info") { bg("Phone info") { info() } }
        button("Argon2id 128 MiB") { bg("Argon2id 128 MiB") { kdf(128) } }
        button("Argon2id 256 MiB") { bg("Argon2id 256 MiB") { kdf(256) } }
        button("Argon2id 512 MiB") { bg("Argon2id 512 MiB") { kdf(512) } }
        button("Falcon interop check") { bg("Falcon interop check") { falcon() } }
        button("Device owner: apply restrictions") { applyRestrictions() }
        button("Read update from USB stick") { pickUpdate() }
        button("Install checked update") { bg("Install") { install() } }
        button("Release device owner") { release() }
        out = TextView(this).apply { typeface = Typeface.MONOSPACE; textSize = 12f; setTextIsSelectable(true) }
        column.addView(out)
        setContentView(ScrollView(this).apply { addView(column) })

        val version = packageManager.getPackageInfo(packageName, 0).versionName
        log("Lute Airgap spike $version, Go core ${Mobile.getVersion()}, release keys ${Mobile.releaseKeys()}")
        // Shows that app data survives a self-update.
        val first = File(filesDir, "first-version")
        if (!first.exists()) first.writeText(version ?: "?")
        log("First version installed on this phone: ${first.readText()}")
        prefs.getString("updated", null)?.let { log("Restarted by the system after an update ($it)") }
        prefs.edit().remove("updated").apply()
        if (isOwner() && prefs.getBoolean("locked", false)) {
            // Puts back anything an update lifted, as the real app will.
            spikeRestrictions().forEach { dpm.addUserRestriction(admin, it) }
            log("Device owner: restrictions applied again at start")
        }
        script(intent)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        script(intent)
    }

    /**
     * Runs tests named in the "run" extra, in order, without taps, so they
     * can be driven over adb even while the phone is locked:
     * adb shell am start -n app.lute.airgap.spike/.MainActivity --es run info,falcon,kdf128
     */
    private fun script(intent: Intent?) {
        val names = intent?.getStringExtra("run")?.split(',')?.map { it.trim() }?.filter { it.isNotEmpty() } ?: return
        intent.removeExtra("run")
        val tests = mapOf<String, () -> Unit>(
            "info" to ::info, "falcon" to ::falcon,
            "kdf128" to { kdf(128) }, "kdf256" to { kdf(256) }, "kdf512" to { kdf(512) },
        )
        Thread {
            for (name in names) {
                val test = tests[name] ?: run { log("Unknown test $name"); null } ?: continue
                log("> $name (scripted)")
                try {
                    test()
                } catch (e: Throwable) {
                    log("FAILED $name: ${e.javaClass.simpleName}: ${e.message}")
                }
            }
            log("Script done")
        }.start()
    }

    override fun onDestroy() {
        if (current === this) current = null
        super.onDestroy()
    }

    fun log(msg: String) {
        Log.i(TAG, msg)
        main.post { out.append(msg + "\n") }
    }

    private fun bg(label: String, f: () -> Unit) {
        log("> $label")
        Thread {
            try {
                f()
            } catch (e: Throwable) {
                log("FAILED $label: ${e.javaClass.simpleName}: ${e.message}")
            }
        }.start()
    }

    private fun isOwner() = dpm.isDeviceOwnerApp(packageName)

    private fun airplane() = Settings.Global.getInt(contentResolver, Settings.Global.AIRPLANE_MODE_ON, 0) == 1

    private fun facts() = JSONObject().put("airplaneMode", airplane()).put("deviceOwner", isOwner()).toString()

    private fun status(key: String) =
        File("/proc/self/status").readLines().firstOrNull { it.startsWith("$key:") }?.substringAfter(":")?.trim() ?: "?"

    private fun mib(bytes: Long) = "${bytes / (1024 * 1024)} MiB"

    // ----- phone info ----------------------------------------------------

    private fun info() {
        val am = getSystemService(ActivityManager::class.java)
        val mem = ActivityManager.MemoryInfo().also { am.getMemoryInfo(it) }
        log("Model ${Build.MANUFACTURER} ${Build.MODEL}, Android ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT})")
        log("ABIs ${Build.SUPPORTED_ABIS.joinToString()}")
        log("RAM ${mib(mem.totalMem)}, free ${mib(mem.availMem)}, low-memory threshold ${mib(mem.threshold)}, app heap class ${am.memoryClass}/${am.largeMemoryClass} MiB")
        log("Airplane mode ${if (airplane()) "on" else "OFF"}; device owner ${isOwner()}")
        try {
            Socket().use { it.connect(InetSocketAddress("192.0.2.1", 443), 1000) }
            log("Socket: CONNECTED, which should be impossible")
        } catch (e: Exception) {
            log("Socket refused as expected: ${e.javaClass.simpleName}: ${e.message}")
        }
        log("Policy: ${Mobile.policy(facts())}")
    }

    // ----- 0b: Argon2id ----------------------------------------------------

    private fun kdf(mib: Int) {
        val dir = File(filesDir, "kdf-$mib").apply { deleteRecursively(); mkdirs() }
        // Anonymous memory is what Argon2id allocates; file-backed pages
        // are the app's code and libraries.
        fun anon() = status("RssAnon")
        val before = anon()
        // Resets the peak-memory counter, where the kernel allows it.
        val reset = runCatching { File("/proc/self/clear_refs").writeText("5") }.isSuccess
        val signer = Mobile.newSigner(dir.path, mib.toLong())
        val t0 = SystemClock.elapsedRealtime()
        signer.setup(PASS, facts())
        val t1 = SystemClock.elapsedRealtime()
        val afterCreate = anon()
        signer.lock()
        val t2 = SystemClock.elapsedRealtime()
        signer.unlock(PASS, facts())
        val t3 = SystemClock.elapsedRealtime()
        val afterUnlock = anon()
        signer.lock()
        val am = getSystemService(ActivityManager::class.java)
        val mem = ActivityManager.MemoryInfo().also { am.getMemoryInfo(it) }
        log(
            "Argon2id $mib MiB: create ${t1 - t0} ms, unlock ${t3 - t2} ms; " +
                "anon RSS before $before, after create $afterCreate, after unlock $afterUnlock; " +
                "peak RSS ${status("VmHWM")}${if (reset) "" else " (since app start)"}; system free ${mib(mem.availMem)}"
        )
    }

    // ----- 0a on the device: Falcon --------------------------------------

    private fun falcon() {
        val dir = File(filesDir, "falcon").apply { deleteRecursively(); mkdirs() }
        val signer = Mobile.newSigner(dir.path, 16)
        signer.setup(PASS, facts())
        signer.restore("falcon25", INTEROP_WORDS, "Interop falcon25")
        signer.restore("algo25", INTEROP_WORDS, "Interop algo25")
        val request = assets.open("request.unsigned.json").use { it.readBytes() }
        val golden = assets.open("request.signed.json").use { it.readBytes() }
        val review = JSONObject(signer.review(request))
        log("Review: ${review.getInt("toSign")} of ${review.getInt("total")} to sign on ${review.getJSONObject("network").getString("name")}")
        val t0 = SystemClock.elapsedRealtime()
        val signed = signer.sign(review.getString("id"), facts())
        val t1 = SystemClock.elapsedRealtime()
        signer.lock()
        if (signed.contentEquals(golden)) {
            log("PASS: signed in ${t1 - t0} ms, byte-identical to the Go golden file (${signed.size} bytes)")
        } else {
            log("FAIL: signed file differs from the Go golden file (${signed.size} vs ${golden.size} bytes)")
        }
    }

    // ----- 0c: device owner ----------------------------------------------

    private fun applyRestrictions() {
        if (!isOwner()) {
            log("Not the device owner. Set it with: adb shell dpm set-device-owner $packageName/.AdminReceiver")
            return
        }
        spikeRestrictions().forEach { dpm.addUserRestriction(admin, it) }
        prefs.edit().putBoolean("locked", true).apply()
        log("Restrictions in force: ${dpm.getUserRestrictions(admin).keySet().sorted().joinToString()}")
    }

    private fun pickUpdate() {
        if (isOwner() && prefs.getBoolean("locked", false)) {
            dpm.clearUserRestriction(admin, "no_physical_media")
            log("USB storage allowed for now. Plug the stick in, or unplug and replug it, then pick the .tar.")
        }
        @Suppress("DEPRECATION")
        startActivityForResult(
            Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*"),
            PICK_UPDATE,
        )
    }

    @Deprecated("Activity result API is enough for a spike")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        @Suppress("DEPRECATION")
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != PICK_UPDATE) return
        val uri = data?.data
        bg("Check update") {
            try {
                if (resultCode != RESULT_OK || uri == null) {
                    log("No file picked")
                    return@bg
                }
                val bytes = contentResolver.openInputStream(uri)!!.use { input ->
                    val buf = input.readNBytesCompat(MAX_UPDATE + 1)
                    require(buf.size <= MAX_UPDATE) { "too large to be an update" }
                    buf
                }
                log("Read ${bytes.size} bytes")
                try {
                    val update = Mobile.checkUpdate(bytes)
                    checkedApk = update.apk
                    log("Update checks out: version ${update.version}, release key ${update.keyID}, APK ${update.apk.size} bytes")
                } catch (e: Exception) {
                    log("Update refused: ${e.message}${if (Mobile.isTampered(e)) " (may be tampered with)" else ""}")
                }
            } finally {
                if (isOwner() && prefs.getBoolean("locked", false)) {
                    dpm.addUserRestriction(admin, "no_physical_media")
                    log("USB storage blocked again")
                }
            }
        }
    }

    private fun install() {
        val apk = checkedApk ?: run {
            log("Read and check an update first")
            return
        }
        if (isOwner()) {
            // Binds the device owner too, so it is lifted for the install;
            // onCreate puts it back when the new version starts.
            dpm.clearUserRestriction(admin, "no_install_apps")
        }
        val installer = packageManager.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
        params.setAppPackageName(packageName)
        if (Build.VERSION.SDK_INT >= 31) {
            params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
        }
        val id = installer.createSession(params)
        installer.openSession(id).use { session ->
            session.openWrite("update.apk", 0, apk.size.toLong()).use { stream ->
                stream.write(apk)
                session.fsync(stream)
            }
            val flags = PendingIntent.FLAG_UPDATE_CURRENT or (if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0)
            val done = PendingIntent.getBroadcast(this, id, Intent(this, InstallReceiver::class.java), flags)
            session.commit(done.intentSender)
        }
        log("Installing. ${if (isOwner()) "As device owner there is no prompt: the" else "Confirm the prompt; then the"} app closes and should reopen as the new version.")
    }

    private fun release() {
        if (!isOwner()) {
            log("Not the device owner")
            return
        }
        (spikeRestrictions() + "no_debugging_features").forEach { dpm.clearUserRestriction(admin, it) }
        prefs.edit().putBoolean("locked", false).apply()
        dpm.clearDeviceOwnerApp(packageName)
        log("Released: no longer the device owner, all restrictions cleared. The app can now be uninstalled normally.")
    }
}

/** InputStream.readNBytes is API 33; this reads up to max bytes on any API. */
private fun java.io.InputStream.readNBytesCompat(max: Long): ByteArray {
    val out = java.io.ByteArrayOutputStream()
    val buf = ByteArray(64 * 1024)
    var total = 0L
    while (total < max) {
        val n = read(buf, 0, minOf(buf.size.toLong(), max - total).toInt())
        if (n < 0) break
        out.write(buf, 0, n)
        total += n
    }
    return out.toByteArray()
}
