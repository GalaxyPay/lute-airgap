package app.lute.airgap.ui

import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import app.lute.airgap.DataReview
import app.lute.airgap.Field
import app.lute.airgap.Group
import app.lute.airgap.Network
import app.lute.airgap.Review
import app.lute.airgap.Txn
import app.lute.airgap.TxnStatus
import app.lute.airgap.Warning
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

private const val ADDR = "RK7PKJMPXQ5ZQ6UUKHVEJ6XJ5D6X3W5PZ5Z6Y2B3C4D5E6F7G8H9JKLMNA"

/** [warnings] go on the last transaction; [fields] on every one. */
fun review(txns: Int, warnings: List<Warning> = emptyList(), fields: Int = 3) = Review(
    id = "r1", request = "k3m9x2pq7h",
    network = Network("Algorand TestNet", true, "ALGO"),
    toSign = txns, total = txns, fee = "0.001 ALGO",
    warnings = emptyList(), flagged = warnings.size, needsCare = warnings.any { it.danger }, canSign = true,
    txns = (1..txns).map { i ->
        Txn(
            kind = "Payment", headline = "Send $i ALGO", status = TxnStatus.Sign, signer = ADDR,
            group = Group(i, txns), warnings = if (i == txns) warnings else emptyList(),
            fields = listOf(Field("From", ADDR, true, "Savings"), Field("To", ADDR, true), Field("Amount", "$i ALGO", false)) +
                (4..fields).map { Field("Field $it", "value $it", false) },
            raw = "{\n  \"amt\": ${i}000000,\n  \"type\": \"pay\"\n}",
        )
    },
)

/** A sign-in with the standing cautions and [fields] fields. */
fun signIn(fields: Int = 6, canSign: Boolean = true) = Review(
    id = "d1", request = "signin0001",
    network = Network("", true, ""), toSign = if (canSign) 1 else 0, total = 1, fee = "",
    warnings = listOf(Warning("This device cannot see which site asked.", danger = false)),
    flagged = 1, needsCare = false, canSign = canSign, txns = emptyList(),
    data = DataReview(
        headline = "Sign in to example.com", status = if (canSign) TxnStatus.Sign else TxnStatus.NoKey, signer = ADDR,
        fields = listOf(Field("Domain", "example.com", false), Field("Account", ADDR, true, "Savings")) +
            (3..fields).map { Field("Field $it", "value $it", false) },
        raw = listOf("{", "  \"domain\": \"example.com\"", "}").joinToString("\n"),
    ),
)

private val danger = Warning("REKEY: hands ALL control of this account to another address.", danger = true)
private val caution = Warning("A smart contract call can move funds in ways this screen cannot show.", danger = false)

@RunWith(RobolectricTestRunner::class)
@Config(qualifiers = "w360dp-h640dp")
class ReviewContentTest {
    @get:Rule val rule = createComposeRule()

    private var signed = 0
    // The danger count the screen passed with the last signature.
    private var acknowledged = -1
    private var rejected = 0

    private fun show(r: Review) = rule.setContent {
        AirgapTheme { ReviewContent(r, onSign = { signed++; acknowledged = it }, onReject = { rejected++ }) }
    }

    /** Scrolls the page to its end, as reading it does. */
    private fun read() {
        rule.onNodeWithTag("page").performScrollToNode(hasTestTag("page-end"))
        rule.waitForIdle()
    }

    private fun next() {
        read()
        rule.onNodeWithTag("next").performClick()
        rule.waitForIdle()
    }

    @Test fun signingIsOnTheLastPage() {
        show(review(txns = 3))
        rule.onNodeWithTag("position").assertTextEquals("1 of 3")
        // Until every transaction has been shown, there is nothing to slide.
        rule.onNodeWithTag("slide-handle", useUnmergedTree = true).assertDoesNotExist()
        next()
        next()
        rule.onNodeWithTag("position").assertTextEquals("3 of 3")
        read()
        rule.slide(1.2f)
        assertEquals(1, signed)
    }

    @Test fun previousGoesBack() {
        show(review(txns = 2))
        next()
        rule.onNodeWithTag("position").assertTextEquals("2 of 2")
        rule.onNodeWithTag("previous").performClick()
        rule.waitForIdle()
        rule.onNodeWithTag("position").assertTextEquals("1 of 2")
        // A page once read stays read.
        rule.onNodeWithTag("next").assertIsEnabled()
    }

    @Test fun nextWaitsForTheEndOfThePage() {
        show(review(txns = 2, fields = 40))
        rule.onNodeWithTag("next").assertIsNotEnabled()
        rule.onNodeWithTag("page").performScrollToNode(hasTestTag("page-end"))
        rule.waitForIdle()
        rule.onNodeWithTag("next").assertIsEnabled()
    }

    @Test fun dangerWarningsMustBeAcknowledged() {
        show(review(txns = 2, warnings = listOf(danger)))
        next()
        rule.onNodeWithTag("page").performScrollToNode(hasTestTag("page-end"))
        rule.slide(1.2f)
        assertEquals("signed without acknowledging the warning", 0, signed)
        rule.onNodeWithTag("page").performScrollToNode(hasTestTag("acknowledge"))
        rule.onNodeWithTag("acknowledge").performClick()
        rule.waitForIdle()
        rule.slide(1.2f)
        assertEquals(1, signed)
        assertEquals(1, acknowledged)
    }

    @Test fun signingPassesEveryAcknowledgedDanger() {
        // One danger on the first page, two on the last: the core counts three.
        val r = review(txns = 2, warnings = listOf(danger, danger.copy(text = "Closes the account."), caution)).let {
            it.copy(txns = listOf(it.txns[0].copy(warnings = listOf(danger)), it.txns[1]))
        }
        show(r)
        rule.onNodeWithTag("page").performScrollToNode(hasTestTag("acknowledge"))
        rule.onNodeWithTag("acknowledge").performClick()
        rule.waitForIdle()
        next()
        rule.onNodeWithTag("page").performScrollToNode(hasTestTag("acknowledge"))
        rule.onNodeWithTag("acknowledge").performClick()
        rule.waitForIdle()
        read()
        rule.slide(1.2f)
        assertEquals(1, signed)
        assertEquals(3, acknowledged)
    }

    @Test fun aDangerWarningHoldsBackNext() {
        val r = review(txns = 2).let { it.copy(txns = listOf(it.txns[0].copy(warnings = listOf(danger)), it.txns[1])) }
        show(r)
        rule.onNodeWithTag("page").performScrollToNode(hasTestTag("page-end"))
        rule.onNodeWithTag("next").assertIsNotEnabled()
        rule.onNodeWithTag("page").performScrollToNode(hasTestTag("acknowledge"))
        rule.onNodeWithTag("acknowledge").performClick()
        rule.waitForIdle()
        rule.onNodeWithTag("next").assertIsEnabled()
    }

    @Test fun cautionsNeedNoAcknowledgement() {
        show(review(txns = 1, warnings = listOf(caution)))
        rule.onNodeWithTag("cautions").assertExists()
        rule.onNodeWithTag("acknowledge").assertDoesNotExist()
        rule.onNodeWithTag("page").performScrollToNode(hasTestTag("page-end"))
        rule.slide(1.2f)
        assertEquals(1, signed)
        assertEquals("a caution is not a danger", 0, acknowledged)
    }

    @Test fun rawShowsTheTransactionAndKeepsTheWarnings() {
        show(review(txns = 1, warnings = listOf(danger)))
        rule.onNodeWithTag("raw").assertDoesNotExist()
        rule.onNodeWithTag("raw-toggle").performClick()
        rule.waitForIdle()
        rule.onNodeWithTag("raw").assertExists()
        rule.onNodeWithText("\"type\": \"pay\"", substring = true).assertExists()
        rule.onNodeWithText("Amount").assertDoesNotExist()
        // The warning, and what it asks, stay in the raw view.
        rule.onNodeWithText(danger.text).assertExists()
        rule.onNodeWithTag("acknowledge").assertExists()
        rule.onNodeWithTag("raw-toggle").performClick()
        rule.waitForIdle()
        rule.onNodeWithText("Amount").assertExists()
    }

    @Test fun anOwnAccountIsNamedOnItsAddress() {
        show(review(txns = 1))
        rule.onNodeWithTag("own-name", useUnmergedTree = true).assertTextEquals(" · Savings")
    }

    @Test fun rejectAlwaysWorks() {
        show(review(txns = 12, warnings = listOf(danger)))
        // On the first page, without reading anything: rejecting needs nothing.
        rule.onNodeWithTag("reject").performClick()
        assertEquals(1, rejected)
        assertEquals(0, signed)
    }

    @Test fun aSignInIsOnePageWithTheSlide() {
        show(signIn())
        rule.onNodeWithText("Sign in to example.com").assertExists()
        rule.onNodeWithTag("position").assertDoesNotExist()
        rule.onNodeWithTag("cautions").assertExists()
        rule.onNodeWithTag("own-name", useUnmergedTree = true).assertTextEquals(" · Savings")
        read()
        rule.slide(1.2f)
        assertEquals(1, signed)
    }

    @Test fun aSignInWaitsForTheEndOfThePage() {
        show(signIn(fields = 40))
        rule.slide(1.2f)
        assertEquals("signed before reading", 0, signed)
        read()
        rule.slide(1.2f)
        assertEquals(1, signed)
    }

    @Test fun aSignInShowsItsMessageRaw() {
        show(signIn())
        rule.onNodeWithTag("raw-toggle").performClick()
        rule.waitForIdle()
        rule.onNodeWithText("\"domain\": \"example.com\"", substring = true).assertExists()
        rule.onNodeWithText("Account").assertDoesNotExist()
        rule.onNodeWithTag("reject").performClick()
        assertEquals(1, rejected)
    }
}
