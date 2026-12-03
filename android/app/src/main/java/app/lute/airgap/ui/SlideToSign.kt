package app.lute.airgap.ui

import androidx.compose.animation.core.Animatable
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

/**
 * Signing takes a deliberate slide of the handle across the whole track,
 * so a stray tap can never sign. A tap anywhere does nothing; letting go
 * before the end snaps the handle back and signs nothing.
 */
@Composable
fun SlideToSign(enabled: Boolean, label: String, onSigned: () -> Unit, modifier: Modifier = Modifier) {
    val handle = 56.dp
    val handlePx = with(LocalDensity.current) { handle.toPx() }
    var track by remember { mutableFloatStateOf(0f) }
    val max = (track - handlePx).coerceAtLeast(0f)
    val offset = remember { Animatable(0f) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(enabled) { if (!enabled) offset.snapTo(0f) }
    val colors = MaterialTheme.colorScheme
    Box(
        modifier
            .fillMaxWidth()
            .height(handle)
            .clip(RoundedCornerShape(handle / 2))
            .background(if (enabled) colors.primaryContainer else colors.surfaceVariant)
            .onSizeChanged { track = it.width.toFloat() }
            .testTag("slide-track")
            .semantics { if (!enabled) disabled() },
        contentAlignment = Alignment.CenterStart,
    ) {
        Text(
            label,
            modifier = Modifier.align(Alignment.Center),
            color = if (enabled) colors.onPrimaryContainer else colors.onSurfaceVariant,
            fontWeight = FontWeight.Medium,
        )
        Box(
            Modifier
                .offset { IntOffset(offset.value.roundToInt(), 0) }
                .size(handle)
                .clip(CircleShape)
                .background(if (enabled) colors.primary else colors.outline)
                .testTag("slide-handle")
                .draggable(
                    enabled = enabled,
                    orientation = Orientation.Horizontal,
                    state = rememberDraggableState { delta ->
                        scope.launch { offset.snapTo((offset.value + delta).coerceIn(0f, max)) }
                    },
                    onDragStopped = {
                        if (max > 0f && offset.value >= max * 0.95f) {
                            offset.snapTo(max)
                            onSigned()
                        } else {
                            offset.animateTo(0f)
                        }
                    },
                ),
            contentAlignment = Alignment.Center,
        ) {
            Icon(AppIcons.ArrowRight, contentDescription = null, tint = colors.onPrimary, modifier = Modifier.size(30.dp))
        }
    }
}
