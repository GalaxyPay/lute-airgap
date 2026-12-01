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

/** Theme choices for Settings: the stored value, and its label. */
val THEMES = listOf("system" to "Same as the phone", "light" to "Light", "dark" to "Dark")

@Composable
fun AirgapTheme(theme: String = "system", content: @Composable () -> Unit) {
    val dark = when (theme) {
        "light" -> false
        "dark" -> true
        else -> isSystemInDarkTheme()
    }
    MaterialTheme(colorScheme = if (dark) darkColorScheme() else lightColorScheme(), content = content)
}
