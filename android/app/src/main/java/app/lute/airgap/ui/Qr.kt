package app.lute.airgap.ui

import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.pm.PackageManager
import android.os.Handler
import android.os.Looper
import android.util.Size
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.core.resolutionselector.ResolutionSelector
import androidx.camera.core.resolutionselector.ResolutionStrategy
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size as GeoSize
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import app.lute.airgap.QrSink
import app.lute.airgap.QrSource
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.EncodeHintType
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.common.BitMatrix
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import com.google.zxing.qrcode.QRCodeWriter
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import java.util.concurrent.Executors

/** Codes per second. Slower suits poor light and older webcams. */
private val SPEEDS = listOf(2, 4, 6, 8, 12)
private const val SPEED_KEY = "qrSpeed"

/** Keeps the screen on, at full brightness, while shown. */
@Composable
private fun BrightAndAwake(full: Boolean) {
    val activity = LocalContext.current as? Activity ?: return
    DisposableEffect(full) {
        val window = activity.window
        val before = window.attributes.screenBrightness
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        if (full) window.attributes = window.attributes.also { it.screenBrightness = 1f }
        onDispose {
            window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            if (full) window.attributes = window.attributes.also { it.screenBrightness = before }
        }
    }
}

private fun encode(text: String): BitMatrix = QRCodeWriter().encode(
    text, BarcodeFormat.QR_CODE, 0, 0,
    mapOf(EncodeHintType.ERROR_CORRECTION to ErrorCorrectionLevel.L, EncodeHintType.MARGIN to 2),
)

/** Shows [source] as an endless loop of QR codes, for Lute's camera. */
@Composable
fun QrLoop(source: QrSource, modifier: Modifier = Modifier) {
    // The last speed chosen is remembered; it is not sensitive.
    val prefs = LocalContext.current.getSharedPreferences("settings", Context.MODE_PRIVATE)
    var speed by remember {
        mutableIntStateOf(SPEEDS.indexOf(prefs.getInt(SPEED_KEY, 0)).takeIf { it >= 0 } ?: (SPEEDS.size - 1))
    }
    fun setSpeed(i: Int) {
        speed = i
        prefs.edit().putInt(SPEED_KEY, SPEEDS[i]).apply()
    }
    var matrix by remember { mutableStateOf<BitMatrix?>(null) }
    BrightAndAwake(full = true)
    LaunchedEffect(source, speed) {
        while (true) {
            val text = source.next()
            matrix = withContext(Dispatchers.Default) { encode(text) }
            delay(1000L / SPEEDS[speed])
        }
    }
    Column(modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
        Canvas(
            Modifier
                .testTag("qr-loop")
                .fillMaxWidth()
                .aspectRatio(1f)
                .clip(RoundedCornerShape(8.dp))
                .background(Color.White),
        ) {
            val m = matrix ?: return@Canvas
            val cell = size.width / m.width
            for (y in 0 until m.height) for (x in 0 until m.width) {
                // Each module drawn a little larger than its cell, so no
                // hairline gaps show between neighbors.
                if (m[x, y]) drawRect(Color.Black, Offset(x * cell, y * cell), GeoSize(cell + 0.5f, cell + 0.5f))
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            TextButton(onClick = { setSpeed(speed - 1) }, enabled = speed > 0) { Text("Slower") }
            Text("${source.blocks} codes · ${SPEEDS[speed]}/s", style = MaterialTheme.typography.bodySmall)
            TextButton(onClick = { setSpeed(speed + 1) }, enabled = speed < SPEEDS.size - 1) { Text("Faster") }
        }
    }
}

/**
 * Reads an animated QR loop from the camera into [sink], then hands the
 * payload to [onPayload] on the main thread. What it carries is checked by
 * the core, as a file would be.
 */
@Composable
fun QrScanner(sink: QrSink, onPayload: (ByteArray) -> Unit) {
    val context = LocalContext.current
    var granted by remember {
        mutableStateOf(ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED)
    }
    var refused by remember { mutableStateOf(false) }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        granted = it
        refused = !it
    }
    LaunchedEffect(Unit) { if (!granted) ask.launch(Manifest.permission.CAMERA) }
    if (!granted) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(
                if (refused) "Camera access was refused. The camera is how this phone reads requests from Lute; allow it to sign."
                else "Lute Airgap needs the camera to read the request from Lute's screen.",
            )
            Button(onClick = { ask.launch(Manifest.permission.CAMERA) }) { Text("Allow camera") }
        }
        return
    }

    var known by remember { mutableIntStateOf(0) }
    var blocks by remember { mutableIntStateOf(0) }
    var foreign by remember { mutableStateOf(false) }
    val activity = context as ComponentActivity
    val preview = remember { PreviewView(context) }
    BrightAndAwake(full = false)

    DisposableEffect(sink) {
        val main = Handler(Looper.getMainLooper())
        val worker = Executors.newSingleThreadExecutor()
        val reader = QRCodeReader()
        var finished = false
        val analysis = ImageAnalysis.Builder()
            .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
            .setResolutionSelector(
                ResolutionSelector.Builder()
                    .setResolutionStrategy(
                        ResolutionStrategy(Size(1280, 720), ResolutionStrategy.FALLBACK_RULE_CLOSEST_HIGHER_THEN_LOWER),
                    ).build(),
            ).build()
        analysis.setAnalyzer(worker) { image ->
            try {
                if (finished) return@setAnalyzer
                val text = decode(reader, image) ?: return@setAnalyzer
                val ours = sink.add(text)
                val k = sink.known
                val b = sink.blocks
                val done = sink.done
                val payload = if (done) sink.payload() else null
                if (done) finished = true
                main.post {
                    foreign = !ours
                    known = k
                    blocks = b
                    if (payload != null) onPayload(payload)
                }
            } finally {
                image.close()
            }
        }
        val future = ProcessCameraProvider.getInstance(context)
        future.addListener({
            val provider = future.get()
            val camera = Preview.Builder().build().also { it.setSurfaceProvider(preview.surfaceProvider) }
            provider.unbindAll()
            provider.bindToLifecycle(activity, CameraSelector.DEFAULT_BACK_CAMERA, camera, analysis)
        }, ContextCompat.getMainExecutor(context))
        onDispose {
            finished = true
            runCatching { future.get().unbindAll() }
            worker.shutdown()
        }
    }

    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        AndroidView({ preview }, Modifier.testTag("scanner").fillMaxWidth().aspectRatio(3f / 4f).clip(RoundedCornerShape(8.dp)))
        if (blocks > 0) {
            LinearProgressIndicator(progress = { known.toFloat() / blocks }, modifier = Modifier.fillMaxWidth())
            Text("$known of $blocks read. Hold steady.", style = MaterialTheme.typography.bodySmall)
        } else {
            LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
            Text(
                if (foreign) "That QR code is not from Lute." else "Point the camera at the code on Lute's screen.",
                style = MaterialTheme.typography.bodySmall,
            )
        }
    }
}

/** The text of a QR code in the frame's luminance plane, if there is one. */
private fun decode(reader: QRCodeReader, image: ImageProxy): String? {
    val plane = image.planes[0]
    val buffer = plane.buffer
    val data = ByteArray(buffer.remaining()).also { buffer.get(it) }
    val source = PlanarYUVLuminanceSource(
        data, plane.rowStride, image.height, 0, 0, image.width, image.height, false,
    )
    return try {
        reader.decode(BinaryBitmap(HybridBinarizer(source))).text
    } catch (e: Exception) {
        // No code in this frame (ReaderException), or one zxing choked on:
        // a code made to break the reader must not stop the app.
        null
    } finally {
        reader.reset()
    }
}
