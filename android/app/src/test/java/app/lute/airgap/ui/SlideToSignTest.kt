package app.lute.airgap.ui

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.compose.ui.test.junit4.ComposeContentTestRule
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(qualifiers = "w360dp-h640dp")
class SlideToSignTest {
    @get:Rule val rule = createComposeRule()

    private var signed = 0

    private fun show(enabled: Boolean) = rule.setContent {
        AirgapTheme { SlideToSign(enabled = enabled, label = "Slide to sign", onSigned = { signed++ }) }
    }

    @Test fun aTapNeverSigns() {
        show(enabled = true)
        rule.onNodeWithTag("slide-handle").performClick()
        rule.onNodeWithTag("slide-track").performClick()
        rule.waitForIdle()
        assertEquals(0, signed)
    }

    @Test fun aPartSlideLetGoSignsNothing() {
        show(enabled = true)
        rule.slide(0.5f)
        assertEquals(0, signed)
    }

    @Test fun aFullSlideSigns() {
        show(enabled = true)
        rule.slide(1.2f)
        assertEquals(1, signed)
    }

    @Test fun aDisabledSliderNeverSigns() {
        show(enabled = false)
        rule.slide(1.2f)
        assertEquals(0, signed)
    }
}

/** Drags the handle by [fraction] of the track's width, then lets go. */
fun ComposeContentTestRule.slide(fraction: Float) {
    val track = onNodeWithTag("slide-track", useUnmergedTree = true).fetchSemanticsNode().size.width.toFloat()
    onNodeWithTag("slide-handle", useUnmergedTree = true).performTouchInput {
        swipe(start = center, end = Offset(center.x + track * fraction, center.y), durationMillis = 400)
    }
    waitForIdle()
}
