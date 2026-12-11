package app.lute.airgap

import app.lute.airgap.ui.review as sampleReview
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

private class LockedException : Exception("locked")

/** A Backend without Go: enough state to drive App's flows. */
private class FakeBackend : Backend {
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

    override fun version() = "test"
    override fun devBuild() = false
    override fun releaseKeys() = ""
    override fun keyProtection() = "Keys bound to this phone's secure hardware (TEE)"
    override fun hasKeystore() = keystore
    override fun passphraseProblem(passphrase: String) = if (passphrase.length < 10) "too short" else ""
    override fun setup(passphrase: String, facts: String) { keystore = true; open = true }
    override fun unlock(passphrase: String, facts: String) {
        if (!airgapOk) throw Exception("Airplane mode is off. Turn it on to use your keys.")
        if (passphrase != "right passphrase") throw Exception("Wrong passphrase")
        open = true
        expired = false
    }
    override fun lock() { open = false }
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
    override fun accounts(): List<Account> { live(); return listOf(Account("A".repeat(58), "algo25", "Ed25519", "Spending")) }
    override fun rename(addr: String, name: String) = live()
    override fun delete(addr: String, passphrase: String) = live()
    override fun changePassphrase(current: String, next: String) {
        duringChange?.invoke()
        live()
    }
    override fun exportAccounts(): ByteArray { live(); return ByteArray(1) }
    override fun newKey(type: String): NewKey { live(); return NewKey(List(25) { "word$it" }, "ADDR", "Ed25519", listOf(3, 11, 20)) }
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
    override fun restore(type: String, words: List<String>, account: Int, name: String): Account {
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
    override fun sign(reviewId: String, facts: String): ByteArray { live(); return "signed".toByteArray() }
    override fun policy(facts: String) = Policy(true, false, emptyList())
    override fun policyRestrictions() = listOf("no_install_apps")
    override fun checkUpdate(data: ByteArray): UpdateInfo {
        if (String(data) != "signed update") throw Exception("This update is not signed by a Lute Airgap release key.")
        return UpdateInfo("9.9.9", "ABCD", byteArrayOf(1, 2, 3))
    }
    override fun recoveryPhrase(addr: String, passphrase: String): List<String> {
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
    override fun qrSource(payload: ByteArray) = object : QrSource {
        override val blocks = 1
        override fun next() = "LA1:"
    }
    override fun qrSink() = throw UnsupportedOperationException()
}

@RunWith(RobolectricTestRunner::class)
class AppTest {
    private val backend = FakeBackend()
    private val settings = object : App.Settings {
        override var autoLockSeconds = 300L
        override var theme = "system"
    }
    private val job = SupervisorJob()
    private val app = App(backend, { JSONObject().put("airplaneMode", backend.airgapOk).toString() }, CoroutineScope(job + Dispatchers.Unconfined), settings)

    /** Waits for every call App.run started, result handling included. */
    private fun settle() = runBlocking {
        withTimeout(5_000) { job.children.forEach { it.join() } }
    }

    private fun unlocked() {
        app.unlock("right passphrase")
        settle()
        assertEquals(Screen.Home, app.screen)
    }

    @Test fun startsAtUnlockOrWelcome() {
        assertTrue(app.screen is Screen.Unlock)
        backend.keystore = false
        val fresh = App(backend, { "{}" }, CoroutineScope(Dispatchers.Unconfined), settings)
        assertEquals(Screen.Welcome, fresh.screen)
    }

    @Test fun aWrongPassphraseStaysOnUnlock() {
        app.unlock("wrong")
        settle()
        assertEquals("Wrong passphrase.", (app.screen as Screen.Unlock).note)
    }

    @Test fun theAirgapPolicyKeepsKeysLocked() {
        backend.airgapOk = false
        app.unlock("right passphrase")
        settle()
        assertTrue((app.screen as Screen.Unlock).note!!.contains("Airplane mode"))
    }

    @Test fun lockingFromAnyScreenGoesToUnlock() {
        unlocked()
        app.go(Screen.Settings)
        app.lock()
        assertEquals(null, (app.screen as Screen.Unlock).note)
        assertTrue(app.accounts.isEmpty())
    }

    @Test fun theAutoLockIsNoticed() {
        unlocked()
        backend.expired = true
        app.poll()
        assertTrue(app.screen is Screen.Unlock)
    }

    @Test fun releasingThePhoneNeedsThePassphraseButNotOpenKeys() {
        var released = 0
        val device = object : Device {
            override val owner = true
            override fun lockDown() {}
            override fun release() { released++ }
            override val airplaneMode = true
            override val connected = false
            override fun openNetworkSettings() {}
        }
        val owned = App(backend, { "{}" }, CoroutineScope(job + Dispatchers.Unconfined), settings, device)
        // From Unlock's help, keys locked: a lockdown gone wrong must not trap the phone.
        assertTrue(owned.screen is Screen.Unlock)
        owned.go(Screen.LockHelp)
        owned.go(Screen.Release)
        owned.releasePhone("wrong passphrase")
        settle()
        assertEquals(0, released)
        assertEquals(Screen.Release, owned.screen)
        owned.releasePhone("right passphrase")
        settle()
        assertEquals(1, released)
        assertTrue(owned.screen is Screen.Unlock)
    }

    private class StickDevice : Device {
        var reading = 0
        val installed = mutableListOf<ByteArray>()
        override val owner = true
        override fun lockDown() {}
        override fun release() {}
        override val airplaneMode = true
        override val connected = false
        override fun openNetworkSettings() {}
        override fun endReadingStick() { reading-- }
        override fun install(apk: ByteArray) { installed += apk }
    }

    @Test fun aSignedUpdateIsShownThenInstalled() {
        val device = StickDevice()
        val owned = App(backend, { "{}" }, CoroutineScope(job + Dispatchers.Unconfined), settings, device)
        backend.open = true
        owned.go(Screen.Update)
        owned.checkUpdate { "signed update".toByteArray() }
        settle()
        val ready = owned.screen as Screen.UpdateReady
        assertEquals("9.9.9", ready.update.version)
        assertEquals("the stick is given back once read", -1, device.reading)
        owned.installUpdate(ready.update)
        settle()
        assertEquals(1, device.installed.size)
        assertEquals(Screen.Installing("9.9.9"), owned.screen)
        owned.installUpdate(ready.update)
        settle()
        assertEquals("a second tap installs nothing more", 1, device.installed.size)
        owned.installFailed("The update was not installed.")
        assertEquals(Screen.Status, owned.screen)
        assertEquals("The update was not installed.", owned.message)
    }

    @Test fun aBadUpdateIsRefusedAndTheStickGivenBack() {
        val device = StickDevice()
        val owned = App(backend, { "{}" }, CoroutineScope(job + Dispatchers.Unconfined), settings, device)
        backend.open = true
        owned.go(Screen.Update)
        owned.checkUpdate { "tampered".toByteArray() }
        settle()
        assertEquals(Screen.Update, owned.screen)
        assertTrue(owned.message!!.contains("not signed"))
        owned.checkUpdate { throw java.io.IOException("unplugged") }
        settle()
        assertEquals(-2, device.reading)
        assertTrue(device.installed.isEmpty())
    }

    @Test fun theScreenGoingOffLeavesTheUpdateScreens() {
        val device = StickDevice()
        val owned = App(backend, { "{}" }, CoroutineScope(job + Dispatchers.Unconfined), settings, device)
        backend.open = true
        owned.go(Screen.Update)
        // Opening the picker leaves the app, which keeps Update.
        owned.lock()
        assertEquals(Screen.Update, owned.screen)
        owned.screenOff()
        assertTrue(owned.screen is Screen.Unlock)
        assertEquals("the stick is given back", -1, device.reading)
        owned.go(Screen.Release)
        owned.screenOff()
        assertTrue(owned.screen is Screen.Unlock)
        owned.go(Screen.Installing("9.9.9"))
        owned.screenOff()
        assertEquals("nothing to do but wait", Screen.Installing("9.9.9"), owned.screen)
    }

    @Test fun theRecoveryPhraseNeedsThePassphraseAgain() {
        unlocked()
        val account = app.accounts.firstOrNull() ?: Account("ADDR", "algo25", "Ed25519", "Savings")
        app.go(Screen.PhrasePassphrase(account))
        app.showPhrase(account, "wrong passphrase")
        settle()
        assertTrue(app.screen is Screen.PhrasePassphrase)
        app.showPhrase(account, "right passphrase")
        settle()
        assertEquals(25, (app.screen as Screen.Phrase).words.size)
    }

    @Test fun anAutoLockNoLongerOfferedCountsAsTheDefault() {
        settings.autoLockSeconds = 0
        assertEquals(DEFAULT_AUTO_LOCK, app.autoLockSeconds())
        settings.autoLockSeconds = 120
        assertEquals(120L, app.autoLockSeconds())
    }

    @Test fun theThemeIsRemembered() {
        assertEquals("system", app.theme)
        app.chooseTheme("dark")
        assertEquals("dark", app.theme)
        assertEquals("dark", settings.theme)
    }

    @Test fun leavingDuringACallDoesNotBlameInactivity() {
        unlocked()
        backend.duringChange = { app.lock() }
        app.changePassphrase("right passphrase", "another passphrase")
        settle()
        assertEquals(null, (app.screen as Screen.Unlock).note)
    }

    @Test fun aCallFindingKeysLockedGoesToUnlock() {
        unlocked()
        backend.expired = true
        app.newKey("algo25")
        settle()
        assertTrue(app.screen is Screen.Unlock)
    }

    @Test fun theAirgapFailingLocks() {
        unlocked()
        backend.airgapOk = false
        app.airgapChanged()
        settle()
        assertTrue(app.screen is Screen.Unlock)
    }

    @Test fun theQuizIsCheckedBeforeTheNameIsAsked() {
        unlocked()
        app.newKey("algo25")
        settle()
        val key = (app.screen as Screen.ShowWords).key
        app.checkQuiz(key, listOf("word2", "nope", "word19"))
        settle()
        assertTrue(app.screen is Screen.ShowWords)
        assertEquals("That is not word 3; check your paper against the screen. Nothing was saved yet.", app.message)
        app.checkQuiz(key, listOf("word2", "word10", "word19"))
        settle()
        assertTrue(app.screen is Screen.NameNewKey)
        app.saveNewKey(key, listOf("word2", "word10", "word19"), "Savings")
        settle()
        assertEquals(Screen.Home, app.screen)
    }

    @Test fun anotherAccountOfAnHDPhrase() {
        unlocked()
        val parent = Account("PARENT", "xhd", "HD", "HD", "m/44'/283'/0'/0/0")
        app.startDerive(parent)
        settle()
        assertEquals(Screen.DeriveNumbers(parent, 1), app.screen)
        assertEquals("HD", runBlocking { app.deriveAddress(parent, 0) }!!.name)
        assertEquals("", runBlocking { app.deriveAddress(parent, 1) }!!.name)
        // Saved straight from the picker: no question first.
        app.addDerived(parent, 1, "")
        settle()
        assertEquals(Screen.Home, app.screen)
        assertEquals(listOf(1), backend.derived)
        assertEquals("Account \"Account 2\" added. To use it in Lute, send your accounts to Lute.", app.message)
    }

    @Test fun anHDPhraseGoesToTheAccountPicker() {
        unlocked()
        val words = (1..24).map { "word$it" }
        app.restorePreview("xhd", words.take(23))
        settle()
        assertEquals("Type all 24 words.", app.message)
        app.restorePreview("xhd", words)
        settle()
        assertEquals(Screen.RestorePath(words), app.screen)
        assertEquals("m/44'/283'/3'/0/0", runBlocking { app.restoreAddress(words, 3) }!!.path)
        app.restore("xhd", words, "", 3)
        settle()
        assertEquals(Screen.Home, app.screen)
        assertEquals(listOf(3), backend.restored)
    }

    @Test fun aClassicPhraseIsConfirmed() {
        unlocked()
        app.restorePreview("algo25", (1..25).map { "word$it" })
        settle()
        assertTrue(app.screen is Screen.RestoreConfirm)
    }

    @Test fun aRefusedPassphraseClearsTheEntry() {
        val before = app.rejections
        app.unlock("wrong")
        settle()
        assertEquals(before + 1, app.rejections)
        assertEquals("Wrong passphrase.", (app.screen as Screen.Unlock).note)
    }

    @Test fun coreErrorsReadAsSentences() {
        assertEquals("That is not word 3.", Exception("that is not word 3").text())
        assertEquals("Wrong passphrase.", Exception("Wrong passphrase").text())
        assertEquals("Already a sentence!", Exception("already a sentence!").text())
    }

    @Test fun signingFlow() {
        unlocked()
        app.reviewScanned("request".toByteArray())
        settle()
        val r = (app.screen as Screen.Reviewing).review
        app.sign(r)
        settle()
        assertEquals(2, (app.screen as Screen.Signed).count)
    }

    @Test fun aRequestWithNothingToSignIsDiscarded() {
        unlocked()
        backend.nextReview = sampleReview(txns = 1).copy(canSign = false, toSign = 0)
        app.reviewScanned("request".toByteArray())
        settle()
        assertEquals(Screen.Home, app.screen)
        assertEquals(listOf("r1"), backend.discarded)
    }

    @Test fun rejectingDiscards() {
        unlocked()
        app.reviewScanned("request".toByteArray())
        settle()
        app.reject((app.screen as Screen.Reviewing).review)
        assertEquals(listOf("r1"), backend.discarded)
        assertEquals(Screen.Home, app.screen)
    }
}

/** The review JSON as signer/mobile writes it, parsed. */
@RunWith(RobolectricTestRunner::class)
class ModelsTest {
    @Test fun parsesAReview() {
        val json = """
            {"id":"abc","request":"k3m9x2pq7h","network":{"name":"Algorand TestNet","known":true,"unit":"ALGO"},
             "toSign":1,"total":2,"fee":"0.001 ALGO","warnings":[{"text":"MIXED NETWORKS","danger":true}],"flagged":2,"dangers":2,"needsCare":true,"canSign":true,
             "txns":[{"kind":"Payment","headline":"Send 1 ALGO","status":"sign","signer":"S","group":{"position":1,"size":2},
                      "warnings":[{"text":"REKEY","danger":true},{"text":"App call","danger":false}],
                      "fields":[{"label":"To","value":"T","address":true}],"raw":"{\n  \"type\": \"pay\"\n}"},
                     {"kind":"Payment","headline":"Receive","status":"context","signer":"","group":null,"warnings":[],"fields":[]}]}
        """.trimIndent()
        val r = Review.parse(json)
        assertEquals(TxnStatus.Sign, r.txns[0].status)
        assertEquals(TxnStatus.Context, r.txns[1].status)
        assertEquals(Group(1, 2), r.txns[0].group)
        assertEquals(null, r.txns[1].group)
        assertTrue(r.needsCare)
        assertTrue(r.txns[0].fields[0].address)
        assertEquals(listOf(Warning("MIXED NETWORKS", true)), r.warnings)
        assertEquals(listOf(Warning("REKEY", true), Warning("App call", false)), r.txns[0].warnings)
        assertEquals("{\n  \"type\": \"pay\"\n}", r.txns[0].raw)
        assertEquals("", r.txns[1].raw)
    }

    @Test fun parsesASignIn() {
        val json = """
            {"id":"d1","kind":"data","request":"signin0001","network":{"name":"","known":false,"unit":""},"toSign":1,"total":1,"fee":"",
             "warnings":[{"text":"This device cannot see which site asked.","danger":false}],"flagged":1,"dangers":0,"needsCare":false,"canSign":true,
             "txns":[],"data":{"headline":"Sign in to example.com","status":"sign","signer":"S",
             "fields":[{"label":"Account","value":"A","address":true,"name":"Savings"}],"raw":"{}"}}
        """.trimIndent()
        val r = Review.parse(json)
        val d = r.data!!
        assertEquals("Sign in to example.com", d.headline)
        assertEquals(TxnStatus.Sign, d.status)
        assertEquals("Savings", d.fields[0].name)
        assertEquals("{}", d.raw)
        assertTrue(r.txns.isEmpty())
        assertEquals(null, Review.parse(json.replace("\"kind\":\"data\"", "\"kind\":\"txns\"")).data)
    }

    @Test fun parsesAPolicy() {
        val p = Policy.parse("""{"ok":false,"lockedDown":false,"findings":[{"level":"block","text":"Airplane mode is off."},{"level":"warn","text":"x"}]}""")
        assertEquals(listOf(Level.Block, Level.Warn), p.findings.map { it.level })
    }
}
