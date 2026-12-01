package app.lute.airgap

import androidx.compose.runtime.getValue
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
    data class Rename(val account: Account) : Screen
    data class Delete(val account: Account) : Screen
    data object Export : Screen
    data object Scan : Screen
    data class Reviewing(val review: Review) : Screen
    data class Signed(val bytes: ByteArray, val count: Int) : Screen
    data object Settings : Screen
    data object ChangePassphrase : Screen
    data object Status : Screen
}

/** Choices for the auto-lock, in seconds; 0 never locks by time. */
val AUTO_LOCKS = listOf(300L to "5 minutes", 600L to "10 minutes", 1800L to "30 minutes", 0L to "Off")

/**
 * The app's state, and every call into the core. Calls run off the main
 * thread behind [busy]; one that finds the keys locked goes to Unlock.
 */
class App(
    val backend: Backend,
    private val facts: () -> String,
    private val scope: CoroutineScope,
    private val settings: Settings,
) {
    interface Settings {
        var autoLockSeconds: Long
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
                    backend.isLocked(e) -> lockedOut("Locked after a period of inactivity.")
                    onError != null -> onError(e)
                    else -> message = e.message ?: e.toString()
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
        onError = { e -> screen = Screen.Unlock(e.message) },
    ) { opened() }

    private fun opened() {
        backend.setAutoLock(settings.autoLockSeconds)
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
    fun airgapChanged() {
        if (!screen.needsKeys) return
        scope.launch {
            val error = withContext(Dispatchers.Default) { runCatching { backend.checkAirgap(facts()) }.exceptionOrNull() }
            if (error != null) lockedOut(error.message)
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

    /** The core checks the answers; a wrong one goes back to the words. */
    fun saveNewKey(key: NewKey, answers: List<String>, name: String) = run(
        "Encrypting and saving the key",
        { backend.saveNewKey(answers, name) },
        onError = { e ->
            screen = Screen.ShowWords(key)
            message = "${e.message}. Nothing was saved yet."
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

    fun rename(account: Account, name: String) = run("Renaming", { backend.rename(account.addr, name) }) {
        accounts = backend.accounts()
        screen = Screen.AccountDetail(accounts.firstOrNull { it.addr == account.addr } ?: account)
    }

    fun delete(account: Account, passphrase: String) =
        run("Deleting the key", { backend.delete(account.addr, passphrase) }) {
            refreshed("The key for \"${account.name}\" was deleted from this phone.")
        }

    fun changePassphrase(current: String, next: String) =
        run("Re-encrypting the key storage", { backend.changePassphrase(current, next) }) {
            screen = Screen.Settings
            message = "Passphrase changed. Use the new one from now on."
        }

    fun autoLockSeconds() = settings.autoLockSeconds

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
            message = "That code did not hold a signing request: ${e.message}"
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
