package app.lute.airgap

import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyInfo
import android.security.keystore.KeyProperties
import android.security.keystore.StrongBoxUnavailableException
import app.lute.airgap.mobile.HardwareKey
import java.security.KeyStore
import javax.crypto.KeyGenerator
import javax.crypto.Mac
import javax.crypto.SecretKey
import javax.crypto.SecretKeyFactory

/*
 * The key that binds the keystore to this phone: an HMAC-SHA256 key in
 * Android Keystore, made in StrongBox where the phone has it and in the TEE
 * otherwise, which never leaves that hardware. Go runs the passphrase's
 * Argon2id output through it, and decides when the key is made and which
 * hardware is acceptable (signer/mobile/hardware.go); this file only holds
 * the key. Uninstalling the app deletes it, as it deletes the keystore.
 */

private const val ALIAS = "keystore-binding"
private const val PROVIDER = "AndroidKeyStore"

class AndroidHardwareKey : HardwareKey {
    private fun store(): KeyStore = KeyStore.getInstance(PROVIDER).apply { load(null) }

    private fun key(): SecretKey? = store().getKey(ALIAS, null) as SecretKey?

    override fun create() {
        store().let { if (it.containsAlias(ALIAS)) it.deleteEntry(ALIAS) }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            try {
                generate(strongBox = true)
                return
            } catch (_: StrongBoxUnavailableException) {
                // No StrongBox on this phone: the TEE, below.
            }
        }
        generate(strongBox = false)
    }

    private fun generate(strongBox: Boolean) {
        val spec = KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_SIGN).apply {
            if (strongBox && Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) setIsStrongBoxBacked(true)
        }.build()
        KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_HMAC_SHA256, PROVIDER).run {
            init(spec)
            generateKey()
        }
    }

    override fun mac(data: ByteArray): ByteArray {
        val key = key() ?: throw Exception("the key is missing")
        return Mac.getInstance("HmacSHA256").run {
            init(key)
            doFinal(data)
        }
    }

    override fun level(): String = try {
        val key = key()
        if (key == null) {
            ""
        } else {
            val info = SecretKeyFactory.getInstance(key.algorithm, PROVIDER).getKeySpec(key, KeyInfo::class.java) as KeyInfo
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                when (info.securityLevel) {
                    KeyProperties.SECURITY_LEVEL_STRONGBOX -> "strongbox"
                    KeyProperties.SECURITY_LEVEL_SOFTWARE -> "software"
                    // TRUSTED_ENVIRONMENT, or UNKNOWN_SECURE: secure
                    // hardware of a kind Android does not name.
                    else -> "tee"
                }
            } else {
                // Before Android 12 a StrongBox key reads as "tee" here.
                @Suppress("DEPRECATION")
                if (info.isInsideSecureHardware) "tee" else "software"
            }
        }
    } catch (_: Exception) {
        // Neither a level nor "no key": Go reads this as unreachable.
        "unavailable"
    }
}
