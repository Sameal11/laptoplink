package dev.you.laptoplink.ui

import android.content.Context
import android.graphics.Typeface
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.ui.platform.LocalContext
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.CornerSize
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/*
 * Design: "Tether".
 * The app is a line between a phone and a laptop, so colour and shape follow the state of that line:
 *   moss   = connected      signal = working / needs attention      brick = broken or dangerous
 * Cobalt is the one action colour. Panels are flat tonal fills with one signature shape
 * (two square corners, two long ones), not shadowed cards. Display text is condensed sans, body is the system sans.
 */

object Tether {
    val Fog = Color(0xFFEEF1F4)
    val Ink = Color(0xFF0F1A24)
    val Cobalt = Color(0xFF2B46E8)
    val Slate = Color(0xFF5B6B7A)

    val Night = Color(0xFF0B1117)
    val NightPanel = Color(0xFF16202A)
    val CobaltLift = Color(0xFF8DA0FF)
    val Mist = Color(0xFF9AA9B8)
}

/** Status colours that stay readable in light and dark. */
data class StatusColors(val ok: Color, val working: Color, val broken: Color)

private val LightStatus = StatusColors(ok = Color(0xFF1D7A57), working = Color(0xFFB8860B), broken = Color(0xFFBF3B3B))
private val DarkStatus = StatusColors(ok = Color(0xFF4FC79A), working = Color(0xFFF5B700), broken = Color(0xFFFF7A7A))

/** True when the dark palette is showing, whether the phone or the person chose it. */
val LocalDark = compositionLocalOf { false }

@Composable
fun statusColors(): StatusColors = if (LocalDark.current) DarkStatus else LightStatus

enum class ThemeMode(val label: String) { System("Match phone"), Light("Light"), Dark("Dark") }

/** The person's theme choice, saved on the phone. */
object ThemePrefs {
    private val _mode = MutableStateFlow(ThemeMode.System)
    val mode: StateFlow<ThemeMode> = _mode.asStateFlow()
    private var loaded = false

    private fun prefs(context: Context) = context.applicationContext.getSharedPreferences("laptoplink_ui", Context.MODE_PRIVATE)

    fun ensureLoaded(context: Context) {
        if (loaded) return
        loaded = true
        _mode.value = runCatching { ThemeMode.valueOf(prefs(context).getString("theme", null) ?: "System") }.getOrDefault(ThemeMode.System)
    }

    fun set(context: Context, mode: ThemeMode) {
        _mode.value = mode
        prefs(context).edit().putString("theme", mode.name).apply()
    }
}

private val Light: ColorScheme = lightColorScheme(
    primary = Tether.Cobalt,
    onPrimary = Color.White,
    primaryContainer = Color(0xFFDCE2FF),
    onPrimaryContainer = Color(0xFF0B1E8A),
    secondary = Tether.Ink,
    onSecondary = Color.White,
    secondaryContainer = Color(0xFFDCE2FF),
    onSecondaryContainer = Tether.Ink,
    background = Tether.Fog,
    onBackground = Tether.Ink,
    surface = Tether.Fog,
    onSurface = Tether.Ink,
    onSurfaceVariant = Tether.Slate,
    surfaceVariant = Color(0xFFE1E7ED),
    surfaceContainer = Color(0xFFE1E7ED),
    surfaceContainerHigh = Color(0xFFD6DEE6),
    outline = Color(0xFF8795A3),
    outlineVariant = Color(0xFFC6CFD8),
    error = Color(0xFFBF3B3B),
    onError = Color.White,
)

private val Dark: ColorScheme = darkColorScheme(
    primary = Tether.CobaltLift,
    onPrimary = Color(0xFF0B1E8A),
    primaryContainer = Color(0xFF26336F),
    onPrimaryContainer = Color(0xFFDCE2FF),
    secondary = Color(0xFFE6ECF2),
    onSecondary = Tether.Ink,
    secondaryContainer = Color(0xFF26336F),
    onSecondaryContainer = Color(0xFFE6ECF2),
    background = Tether.Night,
    onBackground = Color(0xFFE6ECF2),
    surface = Tether.Night,
    onSurface = Color(0xFFE6ECF2),
    onSurfaceVariant = Tether.Mist,
    surfaceVariant = Tether.NightPanel,
    surfaceContainer = Tether.NightPanel,
    surfaceContainerHigh = Color(0xFF1F2B37),
    outline = Color(0xFF6C7B8A),
    outlineVariant = Color(0xFF2A3744),
    error = Color(0xFFFF7A7A),
    onError = Color(0xFF3A0A0A),
)

private val Condensed = FontFamily(Typeface.create("sans-serif-condensed", Typeface.NORMAL))

private fun display(size: Int, line: Int) = TextStyle(
    fontFamily = Condensed, fontWeight = FontWeight.Bold, fontSize = size.sp, lineHeight = line.sp, letterSpacing = (-0.5).sp,
)

private val AppTypography = Typography(
    displayLarge = display(56, 56),
    displayMedium = display(44, 46),
    displaySmall = display(34, 38),
    headlineLarge = display(30, 34),
    headlineMedium = display(26, 30),
    headlineSmall = display(22, 26),
    titleLarge = display(20, 24),
    titleMedium = TextStyle(fontWeight = FontWeight.SemiBold, fontSize = 17.sp, lineHeight = 22.sp),
    titleSmall = TextStyle(fontWeight = FontWeight.SemiBold, fontSize = 15.sp, lineHeight = 20.sp),
    bodyLarge = TextStyle(fontSize = 16.sp, lineHeight = 24.sp),
    bodyMedium = TextStyle(fontSize = 15.sp, lineHeight = 22.sp),
    bodySmall = TextStyle(fontSize = 13.sp, lineHeight = 18.sp),
    labelLarge = TextStyle(fontWeight = FontWeight.SemiBold, fontSize = 15.sp, lineHeight = 20.sp),
    labelMedium = TextStyle(fontWeight = FontWeight.Medium, fontSize = 13.sp, lineHeight = 16.sp),
    labelSmall = TextStyle(fontWeight = FontWeight.Medium, fontSize = 12.sp, lineHeight = 16.sp),
)

/** Two square corners, two long ones. Used by panels and the big action buttons. */
val PanelShape = RoundedCornerShape(topStart = CornerSize(6.dp), topEnd = CornerSize(28.dp), bottomEnd = CornerSize(6.dp), bottomStart = CornerSize(28.dp))

private val AppShapes = Shapes(
    extraSmall = RoundedCornerShape(10.dp),
    small = RoundedCornerShape(14.dp),
    medium = PanelShape,
    large = PanelShape,
    extraLarge = PanelShape,
)

/** Fixed palette (no wallpaper colours) so the app keeps its own identity. Light, dark, or follow the phone. */
@Composable
fun LaptopLinkTheme(content: @Composable () -> Unit) {
    val context = LocalContext.current
    ThemePrefs.ensureLoaded(context)
    val mode by ThemePrefs.mode.collectAsState()
    val dark = when (mode) {
        ThemeMode.System -> isSystemInDarkTheme()
        ThemeMode.Light -> false
        ThemeMode.Dark -> true
    }
    CompositionLocalProvider(LocalDark provides dark) {
        MaterialTheme(
            colorScheme = if (dark) Dark else Light,
            typography = AppTypography,
            shapes = AppShapes,
            content = content,
        )
    }
}
