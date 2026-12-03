package app.lute.airgap.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily

val Mono = FontFamily.Monospace

// Lute's colors, from src/plugins/vuetify.ts in the Lute repository, so the
// phone looks like the wallet it signs for.

/** What Material's color scheme has no place for. */
@Immutable
data class Brand(
    /** Filled buttons and the slide: Lute's primary fill. */
    val fill: Color,
    val onFill: Color,
    /** Text and icons in Lute purple. */
    val accent: Color,
    /** A purple tint behind chips and the selected tab. */
    val accentSoft: Color,
    /** Secondary text. */
    val muted: Color,
    val border: Color,
    /** Danger warnings: they must be acknowledged before signing. */
    val danger: Color,
    val dangerSoft: Color,
    val onDangerSoft: Color,
    /** Cautions: shown, and need nothing more. */
    val caution: Color,
    val cautionSoft: Color,
    val onCautionSoft: Color,
    val success: Color,
)

private val LightBrand = Brand(
    fill = Color(0xFFA840C5), onFill = Color.White,
    accent = Color(0xFFA840C5), accentSoft = Color(0xFFF4E8F8),
    muted = Color(0xFF666369), border = Color(0xFFE7E6E7),
    danger = Color(0xFFC2003C), dangerSoft = Color(0xFFFBE8ED), onDangerSoft = Color(0xFF7A0026),
    caution = Color(0xFF8D5417), cautionSoft = Color(0xFFF8EFE4), onCautionSoft = Color(0xFF5C360E),
    success = Color(0xFF1D775C),
)

private val DarkBrand = Brand(
    fill = Color(0xFF813897), onFill = Color(0xFFFFFDFF),
    accent = Color(0xFFDEA5F0), accentSoft = Color(0xFF2B1D31),
    muted = Color(0xFF8E8B90), border = Color(0xFF242325),
    danger = Color(0xFFFA7F91), dangerSoft = Color(0xFF2E151A), onDangerSoft = Color(0xFFFFCCD4),
    caution = Color(0xFFE6B37B), cautionSoft = Color(0xFF2B2219), onCautionSoft = Color(0xFFF3D6B3),
    success = Color(0xFF71C1A3),
)

private val LightColors = lightColorScheme(
    primary = Color(0xFFA840C5), onPrimary = Color.White,
    primaryContainer = Color(0xFFF4E8F8), onPrimaryContainer = Color(0xFF4A1559),
    secondary = Color(0xFF8A429F), onSecondary = Color.White,
    secondaryContainer = Color(0xFFF4E8F8), onSecondaryContainer = Color(0xFF4A1559),
    background = Color(0xFFF7F7F8), onBackground = Color(0xFF1A171D),
    surface = Color(0xFFF7F7F8), onSurface = Color(0xFF1A171D),
    surfaceVariant = Color(0xFFEDECED), onSurfaceVariant = Color(0xFF545157),
    surfaceContainerLowest = Color.White, surfaceContainerLow = Color.White,
    surfaceContainer = Color(0xFFF1F0F1), surfaceContainerHigh = Color(0xFFEDECED),
    surfaceContainerHighest = Color(0xFFE3E2E3),
    outline = Color(0xFF8F8F90), outlineVariant = Color(0xFFE7E6E7),
    error = Color(0xFFC2003C), onError = Color.White,
)

private val DarkColors = darkColorScheme(
    primary = Color(0xFFDEA5F0), onPrimary = Color(0xFF2A0D33),
    primaryContainer = Color(0xFF813897), onPrimaryContainer = Color(0xFFFFFDFF),
    secondary = Color(0xFFD6A9F1), onSecondary = Color(0xFF0C0B0D),
    secondaryContainer = Color(0xFF2B1D31), onSecondaryContainer = Color(0xFFEDECEE),
    background = Color(0xFF0C0B0D), onBackground = Color(0xFFEDECEE),
    surface = Color(0xFF0C0B0D), onSurface = Color(0xFFEDECEE),
    surfaceVariant = Color(0xFF19181A), onSurfaceVariant = Color(0xFFC6C3C9),
    surfaceContainerLowest = Color(0xFF0C0B0D), surfaceContainerLow = Color(0xFF121113),
    surfaceContainer = Color(0xFF161517), surfaceContainerHigh = Color(0xFF19181A),
    surfaceContainerHighest = Color(0xFF201F21),
    outline = Color(0xFF646266), outlineVariant = Color(0xFF242325),
    error = Color(0xFFFA7F91), onError = Color(0xFF0C0B0D),
)

val LocalBrand = staticCompositionLocalOf { LightBrand }

/** Red for danger warnings, in the current theme. */
val WarningRed: Color
    @Composable @ReadOnlyComposable get() = LocalBrand.current.danger

/** Amber for cautions, in the current theme. */
val CautionAmber: Color
    @Composable @ReadOnlyComposable get() = LocalBrand.current.caution

/** Theme choices for Settings: the stored value, and its label. */
val THEMES = listOf("system" to "Same as the phone", "light" to "Light", "dark" to "Dark")

@Composable
fun AirgapTheme(theme: String = "system", content: @Composable () -> Unit) {
    val dark = when (theme) {
        "light" -> false
        "dark" -> true
        else -> isSystemInDarkTheme()
    }
    CompositionLocalProvider(LocalBrand provides if (dark) DarkBrand else LightBrand) {
        MaterialTheme(colorScheme = if (dark) DarkColors else LightColors, content = content)
    }
}

/** A button's label led by a left chevron drawn at the text's size: Back, Previous. */
@Composable
fun RowScope.ChevronLabel(text: String, fontWeight: FontWeight? = null) {
    Icon(AppIcons.ChevronLeft, contentDescription = null, modifier = Modifier.size(22.dp))
    Spacer(Modifier.width(4.dp))
    Text(text, fontWeight = fontWeight)
}

/** The main action of a screen, filled with Lute purple as in the wallet. */
@Composable
fun PrimaryButton(onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true, content: @Composable RowScope.() -> Unit) {
    val brand = LocalBrand.current
    Button(
        onClick = onClick,
        modifier = modifier,
        enabled = enabled,
        colors = ButtonDefaults.buttonColors(containerColor = brand.fill, contentColor = brand.onFill),
        content = content,
    )
}
