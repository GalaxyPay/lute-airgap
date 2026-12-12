package app.lute.airgap

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import app.lute.airgap.ui.AirgapTheme
import app.lute.airgap.ui.AppRoot
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.json.JSONObject
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

/**
 * The remove screen says what the core says about an HD account's phrase:
 * that it stays on the phone while other accounts made from it remain.
 */
@RunWith(RobolectricTestRunner::class)
class RemoveScreenTest {
    @get:Rule val rule = createAndroidComposeRule<ComponentActivity>()

    private val backend = FakeBackend()
    private val job = SupervisorJob()
    private val settings = object : App.Settings {
        override var autoLockSeconds = 300L
        override var theme = "system"
    }
    private val app = App(backend, { JSONObject().put("airplaneMode", true).toString() }, CoroutineScope(job + Dispatchers.Unconfined), settings)

    private fun open(account: Account) {
        app.unlock("right passphrase")
        runBlocking { withTimeout(5_000) { job.children.forEach { it.join() } } }
        app.go(Screen.Delete(account))
        rule.setContent { AirgapTheme { AppRoot(app) } }
        rule.waitForIdle()
    }

    @Test fun anHDAccountSaysItsPhraseStays() {
        backend.removeNote = "Its recovery phrase stays on this phone, in another account made from the same phrase: \"Savings\"."
        open(Account("CHILD", "xhd", "HD", "Spending", "m/44'/283'/1'/0/0"))
        rule.onNodeWithText("stays on this phone", substring = true).assertExists()
        rule.onNodeWithText("gone for good", substring = true).assertExists()
    }

    @Test fun otherAccountsSayNothingMore() {
        open(Account("A".repeat(58), "algo25", "Ed25519", "Spending"))
        rule.onNodeWithText("gone for good", substring = true).assertExists()
        rule.onNodeWithText("stays on this phone", substring = true).assertDoesNotExist()
    }
}
