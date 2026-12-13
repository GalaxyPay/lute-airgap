package app.lute.airgap

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Where the app is. Screens past [Screen.needsKeys] are open only while unlocked. */
sealed interface Screen {
    val needsKeys: Boolean get() = true

    data object Welcome : Screen { override val needsKeys = false }
    data object NewPassphrase : Screen { override val needsKeys = false }
    /**
     * [note] says why the keys did not open: a wrong passphrase, the airgap.
     * Never why they locked: leaving the app or the auto-lock needs no
     * explaining.
     */
    data class Unlock(val note: String? = null) : Screen { override val needsKeys = false }

    data object Home : Screen
    data class ChooseType(val restoring: Boolean) : Screen
    data class ShowWords(val key: NewKey) : Screen
    data class Quiz(val key: NewKey) : Screen
    data class NameNewKey(val key: NewKey, val answers: List<String>) : Screen
    data class RestoreWords(val type: String) : Screen
    /** A 25-word phrase's account, to save or not. */
    data class RestoreConfirm(val type: String, val words: List<String>, val preview: Account) : Screen
    /** An HD phrase just typed: which of its accounts to save. */
    data class RestorePath(val words: List<String>) : Screen
    data class AccountDetail(val account: Account) : Screen
    /** Which other account of [parent]'s phrase to add; [next] is the account number Lute would make next. */
    data class DeriveNumbers(val parent: Account, val next: Int) : Screen
    data class Rename(val account: Account) : Screen
    data class Delete(val account: Account) : Screen
    data class PhrasePassphrase(val account: Account) : Screen
    class Phrase(val account: Account, val words: List<String>) : Screen
    data object Export : Screen
    data object Scan : Screen
    data class Reviewing(val review: Review) : Screen
    /** [signIn] is true for a sign-in, false for [count] transactions. */
    data class Signed(val bytes: ByteArray, val count: Int, val signIn: Boolean = false) : Screen
    data object Settings : Screen
    data object ChangePassphrase : Screen
    data object Status : Screen
    /**
     * Reached from LockHelp too, so it works with the keys locked: a
     * lockdown that keeps them locked must not trap the phone.
     */
    data object Release : Screen { override val needsKeys = false }
    /** Why the phone is locked down; reached from Unlock's help icon. */
    data object LockHelp : Screen { override val needsKeys = false }
    // Updating uses no keys, and the picker takes the app to the
    // background, which locks them. The screen going off still goes to
    // Unlock (App.screenOff).
    data object Update : Screen { override val needsKeys = false }
    class UpdateReady(val update: UpdateInfo) : Screen { override val needsKeys = false }
    /** Handed to Android; the new version replaces the app when it is done. */
    data class Installing(val version: String) : Screen { override val needsKeys = false }
}

/**
 * Choices for the auto-lock, in seconds. Shorter than the stick's, and
 * never off: a phone is carried about, and its screen stays on while the
 * keys are open.
 */
val AUTO_LOCKS = listOf(120L to "2 minutes", 300L to "5 minutes", 600L to "10 minutes")

/** The auto-lock until another is chosen, and for one no longer offered. */
const val DEFAULT_AUTO_LOCK = 300L

/**
 * The app's state, and every call into the core. Calls run off the main
 * thread behind [busy]; one that finds the keys locked goes to Unlock.
 */
class App(
    val backend: Backend,
    private val facts: () -> String,
    private val scope: CoroutineScope,
    private val settings: Settings,
    /** The device-owner side of the phone (tier 2). */
    val device: Device = NoDevice,
) {
    interface Settings {
        var autoLockSeconds: Long
        /** "system", "light" or "dark". */
        var theme: String
    }

    var screen by mutableStateOf<Screen>(if (backend.hasKeystore()) Screen.Unlock() else Screen.Welcome)
        private set
    var accounts by mutableStateOf<List<Account>>(emptyList())
        private set
    /** What the app is doing, while a call runs. */
    var busy by mutableStateOf<String?>(null)
        private set
    /** A message for the user, shown until dismissed. */
    var message by mutableStateOf<String?>(null)
    /**
     * Counts passphrases the core refused. Passphrase screens clear what
     * was typed when it changes; a passphrase that is merely too short
     * stays, to be added to.
     */
    var rejections by mutableIntStateOf(0)
        private set
    /**
     * Counts locks: leaving the app, the screen going off. Passphrase
     * screens clear what was typed, and hide it again, when it changes, so
     * a passphrase typed and not sent is not left for whoever wakes the
     * phone.
     */
    var locks by mutableIntStateOf(0)
        private set

    fun go(to: Screen) {
        screen = to
    }

    /** Runs [call] off the main thread, then [then] with its result. */
    fun <T> run(label: String, call: () -> T, onError: ((Throwable) -> Unit)? = null, then: (T) -> Unit) {
        if (busy != null) return
        busy = label
        scope.launch {
            val result = withContext(Dispatchers.Default) { runCatching(call) }
            busy = null
            result.fold(then) { e ->
                when {
                    // Already at Unlock (the app was left, say), a note
                    // there about a failed unlock stands.
                    backend.isLocked(e) -> if (screen !is Screen.Unlock) lockedOut()
                    onError != null -> onError(e)
                    else -> message = e.text()
                }
            }
        }
    }

    // ----- lock and unlock -------------------------------------------------

    fun setup(passphrase: String) = run("Creating the encrypted key storage", { backend.setup(passphrase, facts()) }) {
        opened()
        message = "Key storage created. Next, create your first account or restore one from its recovery phrase."
    }

    fun unlock(passphrase: String) = run(
        "Checking the passphrase",
        { backend.unlock(passphrase, facts()) },
        onError = { e ->
            rejections++
            screen = Screen.Unlock(e.text())
        },
    ) { opened() }

    private fun opened() {
        backend.setAutoLock(autoLockSeconds())
        accounts = backend.accounts()
        screen = Screen.Home
        // The facts were read before the passphrase was checked, which
        // takes seconds; check them again now the keys are open.
        airgapChanged()
    }

    fun lock() {
        locks++
        backend.lock()
        if (screen.needsKeys || screen is Screen.Unlock) lockedOut()
    }

    /**
     * The screen went off. The keys lock, as when the app is left, and
     * every screen but Installing goes back to Unlock: the update screens
     * and Release too, which [lock] keeps because the file picker leaves
     * the app. A stick being read for an update is given back.
     */
    fun screenOff() {
        device.endReadingStick()
        locks++
        backend.lock()
        if (screen !is Screen.Installing && backend.hasKeystore()) lockedOut()
    }

    /** To Unlock, with no note: why the keys locked needs no explaining. */
    private fun lockedOut() {
        accounts = emptyList()
        screen = if (backend.hasKeystore()) Screen.Unlock() else Screen.Welcome
    }

    /** Any touch on the screen keeps the keys open. */
    fun interaction() {
        if (!screen.needsKeys || busy != null) return
        try {
            backend.touch()
        } catch (e: Exception) {
            if (backend.isLocked(e)) lockedOut()
        }
    }

    /**
     * Called every few seconds. It notices the auto-lock without counting
     * as activity, and has the core check the phone again while the keys
     * are open: Android announces airplane mode and networks changing, but
     * not debugging or an accessibility service being switched on.
     */
    fun poll() {
        if (!screen.needsKeys || busy != null) return
        if (!backend.unlocked()) lockedOut() else airgapChanged()
    }

    /** Whether airplane mode is on, as of the last airgapChanged. */
    var airplaneOn by mutableStateOf(device.airplaneMode)
        private set

    /** Whether the phone is on a network, as of the last airgapChanged. */
    var connected by mutableStateOf(device.connected)
        private set

    /** Called when the airplane mode or a network changes, and by [poll]. */
    fun airgapChanged() {
        airplaneOn = device.airplaneMode
        connected = device.connected
        if (!screen.needsKeys) return
        scope.launch {
            val error = withContext(Dispatchers.Default) {
                runCatching { backend.checkAirgap(facts()) }
                    // The core locks when the facts fail. If they could not
                    // even be gathered, it was never asked: lock here.
                    .onFailure { backend.lock() }
                    .exceptionOrNull()
            }
            // Unlocking again fails, and says why, until the airgap is back.
            // A note already on Unlock stands.
            if (error != null && screen !is Screen.Unlock) lockedOut()
        }
    }

    fun policy(then: (Policy) -> Unit) = run("Checking this phone", { backend.policy(facts()) }, then = then)

    // ----- accounts ----------------------------------------------------------

    private fun refreshed(note: String? = null) {
        accounts = backend.accounts()
        screen = Screen.Home
        message = note
    }

    fun newKey(type: String) = run("Generating the key", { backend.newKey(type, facts()) }) { screen = Screen.ShowWords(it) }

    fun discardNewKey() {
        backend.discardNewKey()
        screen = Screen.Home
        message = "Account not created. Those words will never control an account: destroy any copy you made."
    }

    /**
     * The core checks the words typed back before the name is asked; a
     * wrong one goes back to the words.
     */
    fun checkQuiz(key: NewKey, answers: List<String>) = run(
        "Checking the words",
        { backend.checkQuiz(answers) },
        onError = { e ->
            screen = Screen.ShowWords(key)
            message = e.text() + " Nothing was saved yet."
        },
    ) { screen = Screen.NameNewKey(key, answers) }

    /** The core checks the answers again before it saves. */
    fun saveNewKey(key: NewKey, answers: List<String>, name: String) = run(
        "Encrypting and saving the key",
        { backend.saveNewKey(answers, name) },
        onError = { e ->
            screen = Screen.ShowWords(key)
            message = e.text() + " Nothing was saved yet."
        },
    ) {
        refreshed("Account \"${it.name}\" is ready. To use it in Lute, send your accounts to Lute.")
    }

    /**
     * The words just typed: a 25-word phrase's account to confirm, or an HD
     * phrase's account picker. No yes-or-no question for an HD phrase: someone
     * after another of its accounts would answer no and lose the words.
     */
    fun restorePreview(type: String, words: List<String>) =
        if (type == "xhd") {
            run("Checking the phrase", { backend.restoreAddress(words, 0) }) { screen = Screen.RestorePath(words) }
        } else {
            run("Deriving the account", { backend.restorePreview(type, words) }) {
                screen = Screen.RestoreConfirm(type, words, it)
            }
        }

    /** For the account picker of an HD phrase just typed: as [deriveAddress]. */
    suspend fun restoreAddress(words: List<String>, account: Int): Account? =
        withContext(Dispatchers.Default) { runCatching { backend.restoreAddress(words, account) }.getOrNull() }

    fun restore(type: String, words: List<String>, name: String, account: Int = 0) =
        run("Encrypting and saving the key", { backend.restore(type, words, account, name, facts()) }) {
            refreshed("Account \"${it.name}\" restored.")
        }

    /** Another account of an HD account's phrase: first, its numbers. */
    fun startDerive(parent: Account) = run("Reading the accounts", { backend.nextAccount(parent.addr) }) {
        screen = Screen.DeriveNumbers(parent, it)
    }

    /**
     * Account number [account] of [parent]'s phrase, for the account
     * picker to show as the number changes; null if it cannot be
     * worked out (the keys locked, say: [poll] notices that). Not a busy
     * call, so the screen does not flash at every press.
     */
    suspend fun deriveAddress(parent: Account, account: Int): Account? =
        withContext(Dispatchers.Default) { runCatching { backend.deriveAddress(parent.addr, account) }.getOrNull() }

    fun addDerived(parent: Account, account: Int, name: String) =
        run("Encrypting and saving the key", { backend.addDerived(parent.addr, account, name) }) {
            refreshed("Account \"${it.name}\" added. To use it in Lute, send your accounts to Lute.")
        }

    fun rename(account: Account, name: String) = run("Renaming", { backend.rename(account.addr, name) }) {
        accounts = backend.accounts()
        screen = Screen.AccountDetail(accounts.firstOrNull { it.addr == account.addr } ?: account)
    }

    fun delete(account: Account, passphrase: String) = run(
        "Deleting the key",
        { backend.delete(account.addr, passphrase) },
        onError = { e -> refused(e) },
    ) { refreshed("The key for \"${account.name}\" was removed from this phone.") }

    /**
     * Releases a locked-down phone, once the passphrase is typed: lifts
     * every restriction and gives up device ownership. The keys stay.
     */
    fun releasePhone(passphrase: String) = run(
        "Releasing this phone",
        { backend.checkPassphrase(passphrase) },
        onError = { e -> refused(e) },
    ) {
        device.release()
        backToStatus()
        message = "This phone is released: other apps, settings and adb work again, and Lute Airgap can be uninstalled like any app. Your keys are still here."
    }

    /**
     * Checks the update [read] gets from the stick. The stick is given back
     * (tier 2: unmounted) as soon as the file is read, whatever the result.
     */
    fun checkUpdate(read: () -> ByteArray) = run(
        "Checking the update",
        {
            val data = try {
                read()
            } finally {
                device.endReadingStick()
            }
            backend.checkUpdate(data)
        },
    ) {
        // Not if the screen went off while the file was read.
        if (screen is Screen.Update) screen = Screen.UpdateReady(it)
    }

    /** The picker closed without a file. */
    fun noUpdateChosen() = device.endReadingStick()

    /**
     * Installs a checked update, once: the app then waits on Installing,
     * with nothing to tap, until the new version replaces it and opens
     * again, or Android says the install failed (installFailed).
     */
    fun installUpdate(update: UpdateInfo) {
        if (screen !is Screen.UpdateReady) return
        run("Starting the install", { device.install(update.apk) }) { screen = Screen.Installing(update.version) }
    }

    /** Android's answer to an install that did not happen. */
    fun installFailed(text: String) {
        if (screen is Screen.Installing) backToStatus()
        message = text
    }

    /** Back from Release or Update: to Status if the keys are open, else Unlock. */
    fun backToStatus() {
        if (backend.unlocked()) screen = Screen.Status else lockedOut()
    }

    fun changePassphrase(current: String, next: String) = run(
        "Re-encrypting the key storage",
        { backend.changePassphrase(current, next) },
        onError = { e -> refused(e) },
    ) {
        screen = Screen.Settings
        message = "Passphrase changed. Use the new one from now on."
    }

    /** A passphrase the core refused: say why, and clear the entry. */
    private fun refused(e: Throwable) {
        rejections++
        message = e.text()
    }

    /** The chosen auto-lock; a choice no longer offered counts as the default. */
    fun autoLockSeconds() = settings.autoLockSeconds.takeIf { s -> AUTO_LOCKS.any { it.first == s } } ?: DEFAULT_AUTO_LOCK

    /** "system", "light" or "dark"; the app's colors follow it. */
    var theme by mutableStateOf(settings.theme)
        private set

    fun chooseTheme(value: String) {
        settings.theme = value
        theme = value
    }

    /** Shows an account's recovery phrase, once the passphrase is typed again. */
    fun showPhrase(account: Account, passphrase: String) = run(
        "Checking the passphrase",
        { backend.recoveryPhrase(account.addr, passphrase, facts()) },
        onError = { e -> refused(e) },
    ) { screen = Screen.Phrase(account, it) }

    fun setAutoLock(seconds: Long) {
        settings.autoLockSeconds = seconds
        runCatching { backend.setAutoLock(seconds) }
    }

    // ----- signing -----------------------------------------------------------

    fun reviewScanned(bytes: ByteArray) = run(
        "Reading the request",
        { backend.review(bytes) },
        onError = { e ->
            screen = Screen.Home
            message = if (e is UnreadableReview) {
                "The review could not be read, so nothing was shown or signed. Update Lute Airgap, then scan the request again."
            } else {
                "That code did not hold a signing request. " + e.text()
            }
        },
    ) { review ->
        if (review.canSign) {
            screen = Screen.Reviewing(review)
        } else {
            backend.discard(review.id)
            screen = Screen.Home
            message = if (review.data != null) {
                "This sign-in cannot be signed here: the key it asks for is not on this phone."
            } else {
                "Nothing in this request can be signed here: none of its accounts is on this phone."
            }
        }
    }

    fun reject(review: Review) {
        backend.discard(review.id)
        screen = Screen.Home
        message = "Request rejected. Nothing was signed."
    }

    fun sign(review: Review, acknowledged: Int) = run("Signing", { backend.sign(review.id, acknowledged, facts()) }) {
        screen = Screen.Signed(it, review.toSign, signIn = review.data != null)
    }
}

/**
 * An error from the core as a sentence for the user. Go writes errors
 * starting in lower case and without a final period.
 */
fun Throwable.text(): String {
    val s = (message ?: toString()).trim().replaceFirstChar { it.uppercaseChar() }
    return if (s.endsWith(".") || s.endsWith("!") || s.endsWith("?")) s else "$s."
}
