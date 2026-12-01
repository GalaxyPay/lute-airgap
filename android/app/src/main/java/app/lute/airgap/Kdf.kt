package app.lute.airgap

import android.app.Service
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.os.Binder
import android.os.DeadObjectException
import android.os.IBinder
import android.os.Parcel
import android.os.Process
import app.lute.airgap.mobile.KeyDeriver
import app.lute.airgap.mobile.Mobile
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

/*
 * Argon2id in its own short-lived process.
 *
 * The memory Argon2id takes (512 MiB) is not returned to Android until the
 * process that used it ends: Go on Android frees it lazily. Kept in the app
 * process, an unlock leaves a small phone near the point where Android
 * starts killing apps. So each derivation binds [KdfService], which runs in
 * the ":kdf" process (see the manifest), and that process ends as soon as
 * the app unbinds. The derived key comes back over Binder and is never
 * written to disk. If Android kills the KDF process for memory, the app
 * survives and says so.
 */

private const val DERIVE = IBinder.FIRST_CALL_TRANSACTION
private const val OK = 0
private const val FAILED = 1

/** Runs in the ":kdf" process. Derives one key per bind, then exits. */
class KdfService : Service() {
    private val binder = object : Binder() {
        override fun onTransact(code: Int, data: Parcel, reply: Parcel?, flags: Int): Boolean {
            if (code != DERIVE) return super.onTransact(code, data, reply, flags)
            // Only this app; the service is not exported, but be sure.
            if (Binder.getCallingUid() != Process.myUid()) return false
            val passphrase = data.readString() ?: ""
            val kdf = data.readString() ?: ""
            try {
                val key = Mobile.deriveKey(passphrase, kdf)
                reply?.writeInt(OK)
                reply?.writeByteArray(key)
                key.fill(0)
            } catch (e: Exception) {
                reply?.writeInt(FAILED)
                reply?.writeString(e.message ?: "The key could not be derived")
            }
            return true
        }
    }

    override fun onBind(intent: Intent): IBinder = binder

    override fun onUnbind(intent: Intent): Boolean {
        // Ending the process is what returns Argon2id's memory.
        Process.killProcess(Process.myPid())
        return false
    }
}

/**
 * The Go Signer's [KeyDeriver]: each call binds [KdfService], derives, and
 * unbinds. Blocks; call off the main thread, as Backend calls are.
 */
class RemoteKeyDeriver(private val context: Context) : KeyDeriver {
    override fun deriveKey(passphrase: String, kdf: String): ByteArray = try {
        once(passphrase, kdf)
    } catch (e: DeadObjectException) {
        // Most likely the last call's KDF process, ending just as this
        // one bound to it. A second death is Android killing it for memory.
        try {
            once(passphrase, kdf)
        } catch (e: DeadObjectException) {
            throw Exception("The phone ran out of memory while checking the passphrase. Close other apps and try again")
        }
    }

    private fun once(passphrase: String, kdf: String): ByteArray {
        val connected = CountDownLatch(1)
        var service: IBinder? = null
        val connection = object : ServiceConnection {
            override fun onServiceConnected(name: ComponentName, binder: IBinder) {
                service = binder
                connected.countDown()
            }
            override fun onServiceDisconnected(name: ComponentName) {}
            override fun onNullBinding(name: ComponentName) = connected.countDown()
            override fun onBindingDied(name: ComponentName) = connected.countDown()
        }
        val intent = Intent(context, KdfService::class.java)
        if (!context.bindService(intent, connection, Context.BIND_AUTO_CREATE)) {
            throw Exception("The passphrase could not be checked: the key service did not start")
        }
        val data = Parcel.obtain()
        val reply = Parcel.obtain()
        try {
            if (!connected.await(30, TimeUnit.SECONDS)) {
                throw Exception("The passphrase could not be checked: the key service did not start")
            }
            val binder = service ?: throw DeadObjectException()
            data.writeString(passphrase)
            data.writeString(kdf)
            binder.transact(DERIVE, data, reply, 0)
            return when (reply.readInt()) {
                OK -> reply.createByteArray() ?: throw Exception("The key service gave no key")
                else -> throw Exception(reply.readString() ?: "The key could not be derived")
            }
        } finally {
            data.recycle()
            reply.recycle()
            context.unbindService(connection)
        }
    }
}
