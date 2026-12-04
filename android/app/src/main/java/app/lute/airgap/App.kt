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
    data class Unlock(val note: String? = null) : Screen { override val needsKeys = false }

    data object Home : Screen
    data class ChooseType(val restoring: Boolean) : Screen
    data class ShowWords(val key: NewKey) : Screen
    data class Quiz(val key: NewKey) : Screen
    data class NameNewKey(val key: NewKey, val answers: List<String>) : Screen
    data class RestoreWords(val type: String) : Screen
    data class RestoreConfirm(val type: String, val words: List<String>, val preview: Account) : Screen
    data class AccountDetail(val account: Account) : Screen
    /** The numbers of another account of [parent]'s phrase, starting at [next]. */
    /** [next] is the account number Lute would make next; [account] and [index] are where the buttons start. */
    data class DeriveNumbers(val parent: Account, val next: Int, val account: Int = next, val index: Int = 0) : Screen
    data class DeriveConfirm(val parent: Account, val account: Int, val index: Int, val preview: Account, val next: Int = account) : Screen
    data class Rename(val account: Account) : Screen
    data class Delete(val account: Account) : Screen
    data class PhrasePassphrase(val account: Account) : Screen
    class Phrase(val account: Account, val words: List<String>) : Screen
    data object Export : Screen
    data object Scan : Screen
    data class Reviewing(val review: Review) : Screen
    data class Signed(val bytes: ByteArray, val count: Int) : Screen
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
    // background, which locks them.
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
                    // Already at Unlock, the reason given there stands
                    // (the app was left, say).
                    backend.isLocked(e) -> if (screen !is Screen.Unlock) lockedOut("Locked after a period of inactivity.")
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
    }

    fun lock(note: String? = null) {
        backend.lock()
        if (screen.needsKeys || screen is Screen.Unlock) lockedOut(note)
    }

    private fun lockedOut(note: String?) {
        accounts = emptyList()
        screen = if (backend.hasKeystore()) Screen.Unlock(note) else Screen.Welcome
    }

    /** Any touch on the screen keeps the keys open. */
    fun interaction() {
        if (!screen.needsKeys || busy != null) return
        try {
            backend.touch()
        } catch (e: Exception) {
            if (backend.isLocked(e)) lockedOut("Locked after a period of inactivity.")
        }
    }

    /** Called now and then: notices the auto-lock without counting as activity. */
    fun poll() {
        if (screen.needsKeys && busy == null && !backend.unlocked()) lockedOut("Locked after a period of inactivity.")
    }

    /** Called when the airplane mode or radios change. */
    /** Whether airplane mode is on, as of the last airgapChanged. */
    var airplaneOn by mutableStateOf(device.airplaneMode)
        private set

    /** Whether the phone is on a network, as of the last airgapChanged. */
    var connected by mutableStateOf(device.connected)
        private set

    fun airgapChanged() {
        airplaneOn = device.airplaneMode
        connected = device.connected
        if (!screen.needsKeys) return
        scope.launch {
            val error = withContext(Dispatchers.Default) { runCatching { backend.checkAirgap(facts()) }.exceptionOrNull() }
            if (error != null) lockedOut(error.text())
        }
    }

    fun policy(then: (Policy) -> Unit) = run("Checking this phone", { backend.policy(facts()) }, then = then)

    // ----- accounts ----------------------------------------------------------

    private fun refreshed(note: String? = null) {
        accounts = backend.accounts()
        screen = Screen.Home
        message = note
    }

    fun newKey(type: String) = run("Generating the key", { backend.newKey(type) }) { screen = Screen.ShowWords(it) }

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

    fun restorePreview(type: String, words: List<String>) =
        run("Deriving the account", { backend.restorePreview(type, words) }) {
            screen = Screen.RestoreConfirm(type, words, it)
        }

    fun restore(type: String, words: List<String>, name: String) =
        run("Encrypting and saving the key", { backend.restore(type, words, name) }) {
            refreshed("Account \"${it.name}\" restored.")
        }

    /** Another account of an HD account's phrase: first, its numbers. */
    fun startDerive(parent: Account) = run("Reading the accounts", { backend.nextAccount(parent.addr) }) {
        screen = Screen.DeriveNumbers(parent, it)
    }

    fun derivePreview(parent: Account, account: Int, index: Int, next: Int = account) =
        run("Deriving the account", { backend.derivePreview(parent.addr, account, index) }) {
            screen = Screen.DeriveConfirm(parent, account, index, it, next)
        }

    fun addDerived(parent: Account, account: Int, index: Int, name: String) =
        run("Encrypting and saving the key", { backend.addDerived(parent.addr, account, index, name) }) {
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
    ) { refreshed("The key for \"${account.name}\" was deleted from this phone.") }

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
    ) { screen = Screen.UpdateReady(it) }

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
        if (backend.unlocked()) screen = Screen.Status else lockedOut(null)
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
        { backend.recoveryPhrase(account.addr, passphrase) },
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
            message = "That code did not hold a signing request. " + e.text()
        },
    ) { review ->
        if (review.canSign) {
            screen = Screen.Reviewing(review)
        } else {
            backend.discard(review.id)
            screen = Screen.Home
            message = "Nothing in this request can be signed here: none of its accounts is on this phone."
        }
    }

    fun reject(review: Review) {
        backend.discard(review.id)
        screen = Screen.Home
        message = "Request rejected. Nothing was signed."
    }

    fun sign(review: Review) = run("Signing", { backend.sign(review.id, facts()) }) {
        screen = Screen.Signed(it, review.toSign)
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
