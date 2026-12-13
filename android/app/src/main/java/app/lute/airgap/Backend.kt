package app.lute.airgap

import app.lute.airgap.mobile.HardwareKey
import app.lute.airgap.mobile.KeyDeriver
import app.lute.airgap.mobile.Mobile
import app.lute.airgap.mobile.QRDecoder
import app.lute.airgap.mobile.Signer
import org.json.JSONArray
import java.io.File

/**
 * Everything the app asks of the Go core. The UI only talks to this, so
 * its tests can use a fake; [GoBackend] is the real one. Calls may block
 * for seconds (Argon2id, Falcon): make them off the main thread. Failures
 * are exceptions whose message is written for the user.
 */
interface Backend {
    fun version(): String
    /** The dev build takes any passphrase; the app says so on every screen. */
    fun devBuild(): Boolean
    fun releaseKeys(): String
    /** Where the key binding the keystore to this phone is held, for the Device page. */
    fun keyProtection(): String
    fun hasKeystore(): Boolean
    fun passphraseProblem(passphrase: String): String
    fun setup(passphrase: String, facts: String)
    fun unlock(passphrase: String, facts: String)
    fun lock()
    /** Whether keys are open; does not count as activity. */
    fun unlocked(): Boolean
    /** Counts as activity; throws once the keys have locked. */
    fun touch()
    fun checkAirgap(facts: String)
    fun setAutoLock(seconds: Long)
    fun addTiming(nanos: Long)
    fun isLocked(e: Throwable): Boolean

    fun accounts(): List<Account>
    fun rename(addr: String, name: String)
    fun delete(addr: String, passphrase: String)
    /**
     * What the remove screen of [addr] adds to its warning, or "": for an HD
     * account, that its phrase stays on the phone in the others made from it.
     */
    fun removeNote(addr: String): String
    /** Throws unless [passphrase] is the current one. */
    fun checkPassphrase(passphrase: String)
    /**
     * An account's recovery words, once the passphrase is typed again. The
     * core checks the airgap on [facts] first, as for [newKey] and [restore].
     */
    fun recoveryPhrase(addr: String, passphrase: String, facts: String): List<String>
    fun changePassphrase(current: String, next: String)
    fun exportAccounts(): ByteArray

    fun newKey(type: String, facts: String): NewKey
    fun checkQuiz(answers: List<String>)
    fun saveNewKey(answers: List<String>, name: String): Account
    fun discardNewKey()
    /** The account a 25-word phrase gives, not saved; fails if it is on this phone. */
    fun restorePreview(type: String, words: List<String>): Account
    /**
     * Account number [account] of the HD phrase [words], for the account
     * picker: when it is on this phone, its name here, else an
     * empty name. Fails if the words are not a phrase.
     */
    fun restoreAddress(words: List<String>, account: Int): Account
    /** Saves account number [account] (0 but for "xhd") of the phrase [words]. */
    fun restore(type: String, words: List<String>, account: Int, name: String, facts: String): Account
    /** How many words a phrase of [type] has: 25, or 24 for "xhd". */
    fun phraseWords(type: String): Int
    /** The account number to offer next under the phrase of the "xhd" account [addr]. */
    fun nextAccount(addr: String): Int
    /**
     * Account number [account] of the phrase of the "xhd" account [addr],
     * for the account picker: when it is on this phone, its
     * name here, else an empty name.
     */
    fun deriveAddress(addr: String, account: Int): Account
    fun addDerived(addr: String, account: Int, name: String): Account

    fun review(request: ByteArray): Review
    fun discard(reviewId: String)
    /**
     * Signs the review [reviewId]. [acknowledged] is how many danger warnings
     * the user acknowledged: the core refuses unless it is all of them.
     */
    fun sign(reviewId: String, acknowledged: Int, facts: String): ByteArray

    fun policy(facts: String): Policy
    /**
     * Checks an update file (lute-airgap-android-update-<version>.tar): signed by a
     * built-in release key, for this app, and newer. Throws otherwise.
     */
    fun checkUpdate(data: ByteArray): UpdateInfo
    /** The user restrictions a locked-down phone must keep. */
    fun policyRestrictions(): List<String>
    fun suggest(prefix: String, max: Int): List<String>
    fun complete(text: String): String
    fun qrSource(payload: ByteArray): QrSource
    fun qrSink(): QrSink
}

/** The core's review was not in the shape this app reads: nothing is shown or signed. */
class UnreadableReview : Exception("The review could not be read")

/** An update whose signature checked out; install [apk] as it is. */
class UpdateInfo(val version: String, val keyId: String, val apk: ByteArray)

/** An endless loop of QR codes for one payload. */
interface QrSource {
    val blocks: Int
    fun next(): String
}

/** Rebuilds a payload from scanned QR codes. Use from one thread. */
interface QrSink {
    /** False for a code that is not Lute Airgap's. */
    fun add(text: String): Boolean
    val known: Int
    val blocks: Int
    val done: Boolean
    fun payload(): ByteArray
}

/**
 * The Go core, built into libs/signer.aar. Passphrases are checked through
 * [deriver] when given, else in this process, and then through [hardwareKey],
 * which binds the keystore to this phone.
 */
class GoBackend(dataDir: File, kdfMiB: Long, hardwareKey: HardwareKey, deriver: KeyDeriver? = null) : Backend {
    private val signer: Signer = Mobile.newSigner(dataDir.path, kdfMiB).also {
        it.setKeyDeriver(deriver)
        it.setHardwareKey(hardwareKey)
    }

    override fun version(): String = Mobile.version()
    override fun devBuild() = Mobile.devBuild()
    override fun releaseKeys(): String = Mobile.releaseKeys()
    override fun keyProtection(): String = signer.keyProtection()
    override fun hasKeystore() = signer.hasKeystore()
    override fun passphraseProblem(passphrase: String): String = Mobile.passphraseProblem(passphrase)
    override fun setup(passphrase: String, facts: String) = signer.setup(passphrase, facts)
    override fun unlock(passphrase: String, facts: String) = signer.unlock(passphrase, facts)
    override fun lock() = signer.lock()
    override fun unlocked() = signer.unlocked()
    override fun touch() = signer.touch()
    override fun checkAirgap(facts: String) = signer.checkAirgap(facts)
    override fun setAutoLock(seconds: Long) = signer.setAutoLock(seconds)
    override fun addTiming(nanos: Long) = signer.addTiming(nanos)
    override fun isLocked(e: Throwable) = e is Exception && Mobile.isLocked(e)

    override fun accounts() = Account.list(signer.accounts())
    override fun removeNote(addr: String): String = signer.removeNote(addr)
    override fun rename(addr: String, name: String) = signer.rename(addr, name)
    override fun delete(addr: String, passphrase: String) = signer.delete(addr, passphrase)
    override fun checkPassphrase(passphrase: String) = signer.checkPassphrase(passphrase)
    override fun recoveryPhrase(addr: String, passphrase: String, facts: String) =
        JSONArray(signer.recoveryPhrase(addr, passphrase, facts)).let { a -> (0 until a.length()).map { a.getString(it) } }
    override fun changePassphrase(current: String, next: String) = signer.changePassphrase(current, next)
    override fun exportAccounts(): ByteArray = signer.exportAccounts()

    override fun newKey(type: String, facts: String) = NewKey.parse(signer.newKey(type, facts))
    override fun checkQuiz(answers: List<String>) = signer.checkQuiz(answers.joinToString(" "))
    override fun saveNewKey(answers: List<String>, name: String) =
        Account.parse(org.json.JSONObject(signer.saveNewKey(answers.joinToString(" "), name)))
    override fun discardNewKey() = signer.discardNewKey()
    override fun restorePreview(type: String, words: List<String>) =
        Account.parse(org.json.JSONObject(signer.restorePreview(type, words.joinToString(" "))))
    override fun restoreAddress(words: List<String>, account: Int) =
        Account.parse(org.json.JSONObject(signer.restoreAddress(words.joinToString(" "), account.toLong())))
    override fun restore(type: String, words: List<String>, account: Int, name: String, facts: String) =
        Account.parse(org.json.JSONObject(signer.restore(type, words.joinToString(" "), account.toLong(), name, facts)))
    override fun phraseWords(type: String) = Mobile.phraseWords(type).toInt()
    override fun nextAccount(addr: String) = signer.nextAccount(addr).toInt()
    override fun deriveAddress(addr: String, account: Int) =
        Account.parse(org.json.JSONObject(signer.deriveAddress(addr, account.toLong())))
    override fun addDerived(addr: String, account: Int, name: String) =
        Account.parse(org.json.JSONObject(signer.addDerived(addr, account.toLong(), name)))

    override fun review(request: ByteArray): Review {
        val json = signer.review(request)
        return try {
            Review.parse(json)
        } catch (e: org.json.JSONException) {
            // Not the request's fault, and not for the user to decode. The
            // core holds one review at a time; the next replaces this one.
            throw UnreadableReview()
        }
    }
    override fun discard(reviewId: String) = signer.discard(reviewId)
    override fun sign(reviewId: String, acknowledged: Int, facts: String): ByteArray =
        signer.sign(reviewId, acknowledged.toLong(), facts)

    override fun policy(facts: String) = Policy.parse(Mobile.policy(facts))
    override fun checkUpdate(data: ByteArray) = Mobile.checkUpdate(data).let { UpdateInfo(it.version, it.keyID, it.apk) }
    override fun policyRestrictions() = JSONArray(Mobile.policyRestrictions()).let { a ->
        (0 until a.length()).map { a.getString(it) }
    }
    override fun suggest(prefix: String, max: Int) = JSONArray(Mobile.suggest(prefix, max.toLong())).let { a ->
        (0 until a.length()).map { a.getString(it) }
    }
    override fun complete(text: String): String = Mobile.complete(text)

    override fun qrSource(payload: ByteArray): QrSource {
        val e = Mobile.newQREncoder(payload, 0)
        return object : QrSource {
            override val blocks = e.blocks().toInt()
            override fun next(): String = e.next()
        }
    }

    override fun qrSink(): QrSink {
        val d: QRDecoder = Mobile.newQRDecoder()
        return object : QrSink {
            override fun add(text: String) = try {
                d.add(text)
                true
            } catch (e: Exception) {
                !Mobile.isNotOurs(e)
            }
            override val known get() = d.known().toInt()
            override val blocks get() = d.blocks().toInt()
            override val done get() = d.done()
            override fun payload(): ByteArray = d.payload()
        }
    }
}
