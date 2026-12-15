package app.fullcontrol.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Shapes
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.fullcontrol.R

/**
 * System-style hues, the same family SmartWallet and Orbit use. They differ between dark and light, so they are
 * read inside composables. FullControl's accent is indigo (SmartWallet is green, Orbit is blue).
 */
/** Whether the app is drawn dark. Normally follows the phone; screenshot tests force it. */
val LocalDark = compositionLocalOf { false }

object Hue {
    val accent: Color @Composable get() = if (LocalDark.current) Color(0xFF5E5CE6) else Color(0xFF5856D6)
    val green: Color @Composable get() = if (LocalDark.current) Color(0xFF30D158) else Color(0xFF2AAE4A)
    val red: Color @Composable get() = if (LocalDark.current) Color(0xFFFF453A) else Color(0xFFFF3B30)
    val orange: Color @Composable get() = if (LocalDark.current) Color(0xFFFF9F0A) else Color(0xFFFF9500)
    val blue: Color @Composable get() = if (LocalDark.current) Color(0xFF0A84FF) else Color(0xFF007AFF)
    val teal: Color @Composable get() = if (LocalDark.current) Color(0xFF40C8E0) else Color(0xFF30B0C7)
    val pink: Color @Composable get() = if (LocalDark.current) Color(0xFFFF375F) else Color(0xFFFF2D55)
    val purple: Color @Composable get() = if (LocalDark.current) Color(0xFFBF5AF2) else Color(0xFFAF52DE)
    val gray: Color get() = Color(0xFF8E8E93)
}

private val DarkScheme = darkColorScheme(
    primary = Color(0xFF5E5CE6), onPrimary = Color.White,
    primaryContainer = Color(0xFF26265C), onPrimaryContainer = Color(0xFFB9B8FF),
    secondaryContainer = Color(0xFF2C2C2E), onSecondaryContainer = Color.White,
    background = Color(0xFF000000), onBackground = Color.White,
    surface = Color(0xFF000000), onSurface = Color.White,
    surfaceVariant = Color(0xFF2C2C2E), onSurfaceVariant = Color(0xFF98989F),
    surfaceContainerLowest = Color(0xFF1C1C1E), surfaceContainerLow = Color(0xFF1C1C1E), surfaceContainer = Color(0xFF1C1C1E),
    surfaceContainerHigh = Color(0xFF2C2C2E), surfaceContainerHighest = Color(0xFF3A3A3C),
    outline = Color(0xFF636366), outlineVariant = Color(0xFF38383A),
    error = Color(0xFFFF453A), onError = Color.White,
)

private val LightScheme = lightColorScheme(
    primary = Color(0xFF5856D6), onPrimary = Color.White,
    primaryContainer = Color(0xFFE5E4FA), onPrimaryContainer = Color(0xFF2E2D80),
    secondaryContainer = Color(0xFFE5E5EA), onSecondaryContainer = Color.Black,
    background = Color(0xFFF2F2F7), onBackground = Color.Black,
    surface = Color(0xFFF2F2F7), onSurface = Color.Black,
    surfaceVariant = Color(0xFFE5E5EA), onSurfaceVariant = Color(0xFF6C6C70),
    surfaceContainerLowest = Color.White, surfaceContainerLow = Color.White, surfaceContainer = Color.White,
    surfaceContainerHigh = Color(0xFFE5E5EA), surfaceContainerHighest = Color(0xFFD1D1D6),
    outline = Color(0xFFAEAEB2), outlineVariant = Color(0xFFD1D1D6),
    error = Color(0xFFFF3B30), onError = Color.White,
)

// Inter is an open font made for screens (OFL licence in docs/licenses). Bundled, so it needs no internet.
private val Inter = FontFamily(
    Font(R.font.inter_regular, FontWeight.Normal),
    Font(R.font.inter_medium, FontWeight.Medium),
    Font(R.font.inter_semibold, FontWeight.SemiBold),
    Font(R.font.inter_bold, FontWeight.Bold),
)

private fun style(size: Int, weight: FontWeight, spacing: Double = 0.0, lineHeight: Int = (size * 1.25).toInt()) =
    TextStyle(fontFamily = Inter, fontWeight = weight, fontSize = size.sp, letterSpacing = spacing.sp, lineHeight = lineHeight.sp)

// Large Title 34, Title 2 22, Headline 17, Body 17, Subheadline 15, Footnote 13, Caption 12.
private val Type = Typography(
    displayLarge = style(57, FontWeight.Bold, -0.5), displayMedium = style(34, FontWeight.Bold, -0.4), displaySmall = style(44, FontWeight.Bold, -0.6),
    headlineLarge = style(32, FontWeight.Bold), headlineMedium = style(28, FontWeight.Bold, -0.3), headlineSmall = style(24, FontWeight.SemiBold),
    titleLarge = style(22, FontWeight.Bold, -0.2), titleMedium = style(17, FontWeight.SemiBold, -0.2), titleSmall = style(15, FontWeight.SemiBold),
    bodyLarge = style(17, FontWeight.Normal, -0.2), bodyMedium = style(15, FontWeight.Normal, -0.1), bodySmall = style(13, FontWeight.Normal),
    labelLarge = style(15, FontWeight.Medium), labelMedium = style(12, FontWeight.Medium), labelSmall = style(12, FontWeight.Normal, 0.4),
)

@Composable
fun FullControlTheme(forceDark: Boolean? = null, content: @Composable () -> Unit) {
    val dark = forceDark ?: isSystemInDarkTheme()
    CompositionLocalProvider(LocalDark provides dark) { Themed(dark, content) }
}

@Composable
private fun Themed(dark: Boolean, content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = if (dark) DarkScheme else LightScheme,
        typography = Type,
        shapes = Shapes(
            extraSmall = RoundedCornerShape(6.dp), small = RoundedCornerShape(10.dp),
            medium = RoundedCornerShape(16.dp), large = RoundedCornerShape(22.dp), extraLarge = RoundedCornerShape(28.dp),
        ),
        content = content,
    )
}
