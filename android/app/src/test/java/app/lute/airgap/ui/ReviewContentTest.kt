package app.lute.airgap.ui

import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.hasTestTag
import app.lute.airgap.Field
import app.lute.airgap.Group
import app.lute.airgap.Network
import app.lute.airgap.Review
import app.lute.airgap.Txn
import app.lute.airgap.TxnStatus
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

private const val ADDR = "RK7PKJMPXQ5ZQ6UUKHVEJ6XJ5D6X3W5PZ5Z6Y2B3C4D5E6F7G8H9JKLMNA"

fun review(txns: Int, warnings: List<String> = emptyList()) = Review(
    id = "r1", request = "k3m9x2pq7h",
    network = Network("Algorand TestNet", true, "ALGO"),
    toSign = txns, total = txns, fee = "0.001 ALGO",
    warnings = emptyList(), flagged = warnings.size, needsCare = warnings.isNotEmpty(), canSign = true,
    txns = (1..txns).map { i ->
        Txn(
            kind = "Payment", headline = "Send $i ALGO", status = TxnStatus.Sign, signer = ADDR,
            group = Group(i, txns), warnings = if (i == txns) warnings else emptyList(),
            fields = listOf(Field("From", ADDR, true), Field("To", ADDR, true), Field("Amount", "$i ALGO", false)),
        )
    },
)

@RunWith(RobolectricTestRunner::class)
@Config(qualifiers = "w360dp-h640dp")
class ReviewContentTest {
    @get:Rule val rule = createComposeRule()

    private var signed = 0
    private var rejected = 0

    private fun show(r: Review) = rule.setContent {
        AirgapTheme { ReviewContent(r, onSign = { signed++ }, onReject = { rejected++ }) }
    }

    private fun scrollToEnd() {
        rule.onNodeWithTag("review-list").performScrollToNode(hasTestTag("reject"))
        rule.waitForIdle()
    }

    @Test fun signingWaitsUntilEveryTransactionWasSeen() {
        show(review(txns = 12))
        // The slider comes after every card: until the list has been
        // scrolled past them all, there is nothing to slide.
        rule.onNodeWithTag("slide-handle", useUnmergedTree = true).assertDoesNotExist()
        scrollToEnd()
        rule.slide(1.2f)
        assertEquals(1, signed)
    }

    @Test fun warningsMustBeAcknowledged() {
        show(review(txns = 2, warnings = listOf("REKEY: control of this account moves to another address.")))
        scrollToEnd()
        rule.slide(1.2f)
        assertEquals("signed without acknowledging the warnings", 0, signed)
        rule.onNodeWithTag("acknowledge").performScrollTo().performClick()
        rule.onNodeWithTag("reject").performScrollTo()
        rule.slide(1.2f)
        assertEquals(1, signed)
    }

    @Test fun rejectAlwaysWorks() {
        show(review(txns = 12, warnings = listOf("a warning")))
        // Without acknowledging the warning: rejecting needs nothing.
        scrollToEnd()
        rule.onNodeWithTag("reject").performClick()
        assertEquals(1, rejected)
        assertEquals(0, signed)
    }

    @Test fun groupsAddresses() {
        assertEquals("ABCD EFGH IJ", grouped("ABCDEFGHIJ"))
    }
}
