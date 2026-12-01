package app.lute.airgap.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily

val Mono = FontFamily.Monospace

/** Red for warnings, in either theme. */
val WarningRed = Color(0xFFD32F2F)

/** Amber for cautions, in either theme. */
val CautionAmber = Color(0xFFB26A00)

@Composable
fun AirgapTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = if (isSystemInDarkTheme()) darkColorScheme() else lightColorScheme(), content = content)
}
