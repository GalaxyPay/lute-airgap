package app.lute.airgap

import app.lute.airgap.ui.review as sampleReview

internal class LockedException : Exception("locked")

/**
 * A Backend without Go: enough state to drive App's flows. The demo's
 * screens (DemoScreensTest) fill in real answers from the Go core.
 */
internal class FakeBackend : Backend {
    var keystore = true
    var open = false
    var expired = false
    var airgapOk = true
    val reviewed = mutableListOf<String>()
    val discarded = mutableListOf<String>()
    var nextReview = sampleReview(txns = 2)
    /** Runs inside changePassphrase, as if during its key derivation. */
    var duringChange: (() -> Unit)? = null

    private fun live() {
        if (!open || expired) {
            open = false
            throw LockedException()
        }
    }

    var versionName = "test"
    override fun version() = versionName
    override fun devBuild() = false
    override fun releaseKeys() = ""
    override fun keyProtection() = "Keys bound to this phone's secure hardware (TEE)"
    override fun hasKeystore() = keystore
    override fun passphraseProblem(passphrase: String) = if (passphrase.length < 10) "too short" else ""
    override fun setup(passphrase: String, facts: String) { keystore = true; open = true }
    /** Why the policy keeps the keys locked, whatever the passphrase. */
    var blocked: String? = null
    override fun unlock(passphrase: String, facts: String) {
        blocked?.let { throw Exception(it) }
        if (!airgapOk) throw Exception("Airplane mode is off. Turn it on to use your keys.")
        if (passphrase != "right passphrase") throw Exception("Wrong passphrase")
        open = true
        expired = false
    }
    var lockCalls = 0
    override fun lock() { open = false; lockCalls++ }
    override fun unlocked(): Boolean {
        if (expired) open = false
        return open
    }
    override fun touch() = live()
    override fun checkAirgap(facts: String) {
        if (!airgapOk) {
            open = false
            throw Exception("Airplane mode is off.")
        }
    }
    override fun setAutoLock(seconds: Long) {}
    override fun addTiming(nanos: Long) {}
    override fun isLocked(e: Throwable) = e is LockedException
    var accountList = listOf(Account("A".repeat(58), "algo25", "Ed25519", "Spending"))
    override fun accounts(): List<Account> { live(); return accountList }
    override fun rename(addr: String, name: String) = live()
    override fun delete(addr: String, passphrase: String) = live()
    override fun changePassphrase(current: String, next: String) {
        duringChange?.invoke()
        live()
    }
    override fun exportAccounts(): ByteArray { live(); return ByteArray(1) }
    override fun newKey(type: String, facts: String): NewKey { live(); return NewKey(List(25) { "word$it" }, "ADDR", "Ed25519", listOf(3, 11, 20)) }
    override fun checkQuiz(answers: List<String>) {
        live()
        if (answers != listOf("word2", "word10", "word19")) throw Exception("that is not word 3; check your paper against the screen")
    }
    override fun saveNewKey(answers: List<String>, name: String): Account {
        live()
        if (answers != listOf("word2", "word10", "word19")) throw Exception("that is not word 3; check your paper against the screen")
        return Account("ADDR", "algo25", "Ed25519", name.ifEmpty { "Account 2" })
    }
    override fun discardNewKey() {}
    override fun restorePreview(type: String, words: List<String>): Account { live(); return Account("ADDR", type, type, "") }
    val restored = mutableListOf<Int>()
    override fun restoreAddress(words: List<String>, account: Int): Account {
        live()
        if (words.size != 24) throw Exception("type all 24 words")
        return Account("HD$account", "xhd", "HD", "", "m/44'/283'/$account'/0/0")
    }
    override fun restore(type: String, words: List<String>, account: Int, name: String, facts: String): Account {
        live()
        restored += account
        return Account("ADDR", type, type, name)
    }
    override fun phraseWords(type: String) = if (type == "xhd") 24 else 25
    override fun nextAccount(addr: String): Int { live(); return 1 }
    val derived = mutableListOf<Int>()
    override fun deriveAddress(addr: String, account: Int): Account {
        live()
        val held = account == 0
        return Account(if (held) "ADDR" else "CHILD$account", "xhd", "HD", if (held) "HD" else "", "m/44'/283'/$account'/0/0")
    }
    override fun addDerived(addr: String, account: Int, name: String): Account {
        live()
        if (account == 0) throw Exception("that account is already on this device, named \"HD\"")
        derived += account
        return Account("CHILD", "xhd", "HD", name.ifEmpty { "Account 2" }, "m/44'/283'/$account'/0/0")
    }
    override fun review(request: ByteArray): Review { live(); reviewed += request.decodeToString(); return nextReview }
    override fun discard(reviewId: String) { discarded += reviewId }
    var signed = "signed".toByteArray()
    var removeNote = ""
    override fun removeNote(addr: String) = removeNote
    var acknowledged = -1
    override fun sign(reviewId: String, acknowledged: Int, facts: String): ByteArray {
        live(); this.acknowledged = acknowledged; return signed
    }
    override fun policy(facts: String) = Policy(true, false, emptyList())
    override fun policyRestrictions() = listOf("no_install_apps")
    override fun checkUpdate(data: ByteArray): UpdateInfo {
        if (String(data) != "signed update") throw Exception("This update is not signed by a Lute Airgap release key.")
        return UpdateInfo("9.9.9", "ABCD", byteArrayOf(1, 2, 3))
    }
    override fun recoveryPhrase(addr: String, passphrase: String, facts: String): List<String> {
        live()
        if (passphrase != "right passphrase") throw Exception("Wrong passphrase")
        return List(25) { "word$it" }
    }

    // Works with the keys locked, as the core's does.
    override fun checkPassphrase(passphrase: String) {
        if (passphrase != "right passphrase") throw Exception("Wrong passphrase")
    }
    override fun suggest(prefix: String, max: Int) = emptyList<String>()
    override fun complete(text: String) = ""
    /** What qrSource shows, in a loop. */
    var qrFrames = listOf("LA1:")
    var qrBlocks = 1
    override fun qrSource(payload: ByteArray) = object : QrSource {
        override val blocks = qrBlocks
        private var at = 0
        override fun next() = qrFrames[at++ % qrFrames.size]
    }
    /** A sink that has read nothing yet: the scanner as it opens. */
    override fun qrSink() = object : QrSink {
        override fun add(text: String) = true
        override val known = 0
        override val blocks = 0
        override val done = false
        override fun payload() = ByteArray(0)
    }
}
