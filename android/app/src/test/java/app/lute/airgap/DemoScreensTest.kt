package app.lute.airgap

import android.Manifest
import android.graphics.Bitmap
import android.graphics.Canvas
import androidx.activity.ComponentActivity
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTouchInput
import app.lute.airgap.ui.AirgapTheme
import app.lute.airgap.ui.AppRoot
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.io.File

/**
 * Draws the phone's screens for the documentation site's animated demo:
 * unlocking, scanning a request, reviewing it, sliding to sign, and the
 * signed codes. The answers the Go core would give (the review, the
 * accounts, the signed file and its QR codes, and the version) are read
 * from $DEMO_DIR,
 * which docs/demo/build.sh fills first, so the screens show the same
 * request as the stick and Lute do. Each screen is written to $DEMO_DIR as
 * a PNG, with where the camera view and the QR code sit in bounds.json.
 * Without $DEMO_DIR this test is skipped.
 *
 * The backend is a fake, so the dev build's banner is never shown.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(qualifiers = "w360dp-h760dp-xxhdpi")
class DemoScreensTest {
    @get:Rule val rule = createAndroidComposeRule<ComponentActivity>()

    private val dir = File(System.getenv("DEMO_DIR") ?: "")
    private val shots = JSONArray()
    private val bounds = JSONObject()

    private fun shot(name: String) {
        rule.mainClock.advanceTimeBy(500)
        rule.waitForIdle()
        // Drawn in software: captureToImage waits for a redraw that
        // Robolectric never reports.
        val view = rule.activity.window.decorView
        val bitmap = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
        rule.runOnUiThread { view.draw(Canvas(bitmap)) }
        File(dir, "$name.png").outputStream().use { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }
        shots.put(name)
    }

    /** Where the node tagged [tag] sits, in pixels of the screenshots. */
    private fun bound(name: String, tag: String) {
        val r = rule.onNodeWithTag(tag, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        bounds.put(name, JSONObject().put("x", r.left).put("y", r.top).put("w", r.width).put("h", r.height))
    }

    /**
     * Waits for the scanner's attempt to bind a camera, which fails:
     * Robolectric has none. CameraX starts on another thread and the bind
     * fails later on the main one, at a moment of its choosing, so this
     * waits for that failure here rather than meet it in a later step. The
     * view stays empty; the animation draws Lute's screen there.
     */
    private fun awaitCameraFailure() {
        repeat(100) {
            try {
                rule.waitForIdle()
            } catch (e: IllegalArgumentException) {
                if (e.message?.contains("camera") != true) throw e
                return
            }
            Thread.sleep(50)
        }
        throw AssertionError("the scanner never tried to bind a camera")
    }

    private fun type(text: String) {
        for (c in text) {
            rule.onNodeWithTag(if (c == ' ') "key-space" else "key-$c").performClick()
            rule.mainClock.advanceTimeBy(50)
        }
    }

    @Test fun drawTheDemo() {
        assumeTrue("only for docs/demo/build.sh", dir.path.isNotEmpty())
        val strings = { a: JSONArray -> (0 until a.length()).map { a.getString(it) } }
        val qr = JSONObject(File(dir, "qr.json").readText())
        val backend = FakeBackend().apply {
            accountList = Account.list(File(dir, "accounts.json").readText())
            nextReview = Review.parse(File(dir, "review.json").readText())
            signed = File(dir, "signed.json").readBytes()
            qrFrames = strings(qr.getJSONObject("response").getJSONArray("frames"))
            qrBlocks = qr.getJSONObject("response").getInt("blocks")
            versionName = File(dir, "VERSION").readText().trim()
        }
        val settings = object : App.Settings {
            override var autoLockSeconds = 300L
            override var theme = "dark"
        }
        val app = App(backend, { JSONObject().put("airplaneMode", true).toString() }, CoroutineScope(SupervisorJob() + Dispatchers.Unconfined), settings)
        shadowOf(RuntimeEnvironment.getApplication()).grantPermissions(Manifest.permission.CAMERA)
        rule.setContent { AirgapTheme("dark") { AppRoot(app) } }

        shot("unlock-0")
        val pass = "right passphrase"
        type(pass.take(5))
        shot("unlock-1")
        type(pass.drop(5))
        shot("unlock-2")
        rule.onNodeWithTag("key-done").performClick()
        shot("home")

        rule.onNodeWithTag("sign").performClick()
        awaitCameraFailure()
        shot("scan")
        bound("scanner", "scanner")

        app.reviewScanned(File(dir, "request.json").readBytes())
        val pages = backend.nextReview.txns.size
        for (i in 1..pages) {
            shot("review-$i")
            rule.onNodeWithTag("page").performScrollToNode(hasTestTag("page-end"))
            shot("review-$i-end")
            if (i < pages) rule.onNodeWithTag("next").performClick()
        }

        // The slide, held part-way, then let go at the end.
        val track = rule.onNodeWithTag("slide-track", useUnmergedTree = true).fetchSemanticsNode().size.width.toFloat()
        val handle = rule.onNodeWithTag("slide-handle", useUnmergedTree = true)
        handle.performTouchInput { down(center) }
        for (i in 1..2) {
            handle.performTouchInput { moveBy(Offset(track * 0.35f, 0f)) }
            shot("slide-$i")
        }
        handle.performTouchInput {
            moveBy(Offset(track, 0f))
            up()
        }
        shot("signed")
        bound("qr", "qr-loop")

        File(dir, "phone.json").writeText(
            JSONObject().put("shots", shots).put("bounds", bounds)
                .put("width", rule.onRoot().fetchSemanticsNode().size.width)
                .put("height", rule.onRoot().fetchSemanticsNode().size.height)
                .toString(1),
        )
    }
}
