package io.github.marinohq.beluga.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.marinohq.beluga.R

// The design system (assets/brand/system.json, roles in design-system.md) in Compose terms: 1 rem = 16 sp/dp.

val BeluHand = FontFamily(Font(R.font.belu_hand))

object Space {
    val s1 = 4.dp; val s2 = 8.dp; val s3 = 12.dp; val s4 = 16.dp; val s5 = 24.dp; val s6 = 32.dp; val s7 = 48.dp
}

object Radius {
    val sm = 6.dp; val md = 10.dp; val lg = 14.dp
}

/** App colour roles on top of the palette (assets/brand/tokens.json); every text pair meets WCAG AA. */
@Immutable
data class Roles(
    val bg: Color, val panel: Color, val text: Color, val muted: Color, val line: Color,
    val accent: Color, val onAccent: Color, val inBubble: Color, val ok: Color, val warn: Color, val warnBg: Color,
)

private val abyss = Color(0xFF1F2A3C)
private val sky = Color(0xFF7ED3FC)
private val white = Color(0xFFEFFFFF)

val LightRoles = Roles(
    bg = Color(0xFFF6F8FB), panel = Color.White, text = abyss, muted = Color(0xFF5B6678), line = Color(0xFFDDE3EC),
    accent = Color(0xFF2B64BD), onAccent = white, inBubble = Color(0xFFE8F6FE), ok = Color(0xFF1D7A46),
    warn = Color(0xFFB45309), warnBg = Color(0xFFFFF4E5),
)
val DarkRoles = Roles(
    bg = Color(0xFF141B27), panel = abyss, text = Color(0xFFE6EEF7), muted = Color(0xFFA3ADBD), line = Color(0xFF2F3B50),
    accent = sky, onAccent = abyss, inBubble = Color(0xFF2A3850), ok = Color(0xFF4ADE80),
    warn = Color(0xFFFBBF24), warnBg = Color(0xFF3A2A10),
)

val LocalRoles = staticCompositionLocalOf { LightRoles }

/** Type roles: Belu Hand for text the app writes, the system sans for anything a person typed. */
object Type {
    // Line heights and letter spacing in sp, not em: Material animates text-field labels between styles, and it can't
    // mix the two units. display leading 1.15, body 1.45 (system.json), rounded to whole sp.
    private fun display(size: Int) = TextStyle(
        fontFamily = BeluHand, fontWeight = FontWeight.Normal, fontSize = size.sp,
        lineHeight = (size * 1.15f).sp, letterSpacing = (size * 0.01f).sp,
    )
    val displayL = display(48)
    val title1 = display(36)
    val title2 = display(28)
    val title3 = display(22)
    val name = TextStyle(fontFamily = FontFamily.Default, fontWeight = FontWeight.SemiBold, fontSize = 22.sp, lineHeight = 26.sp)
    val heading = TextStyle(fontFamily = FontFamily.Default, fontWeight = FontWeight.SemiBold, fontSize = 16.sp, lineHeight = 23.sp)
    val body = TextStyle(fontFamily = FontFamily.Default, fontSize = 16.sp, lineHeight = 23.sp)
    val label = TextStyle(fontFamily = FontFamily.Default, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, lineHeight = 20.sp)
    val caption = TextStyle(fontFamily = FontFamily.Default, fontSize = 14.sp, lineHeight = 20.sp)
    val small = TextStyle(fontFamily = FontFamily.Default, fontSize = 12.sp, lineHeight = 16.sp)
    val code = TextStyle(fontFamily = FontFamily.Monospace, fontSize = 18.sp, lineHeight = 25.sp, letterSpacing = 0.9.sp)
}

@Composable
fun BelugaTheme(content: @Composable () -> Unit) {
    val dark = isSystemInDarkTheme()
    val r = if (dark) DarkRoles else LightRoles
    val scheme = if (dark) {
        darkColorScheme(primary = r.accent, onPrimary = r.onAccent, background = r.bg, surface = r.panel, onSurface = r.text, onBackground = r.text, outline = r.line)
    } else {
        lightColorScheme(primary = r.accent, onPrimary = r.onAccent, background = r.bg, surface = r.panel, onSurface = r.text, onBackground = r.text, outline = r.line)
    }
    val typography = Typography(bodyLarge = Type.body, bodyMedium = Type.body, labelLarge = Type.label, titleLarge = Type.name)
    androidx.compose.runtime.CompositionLocalProvider(LocalRoles provides r) {
        MaterialTheme(colorScheme = scheme, typography = typography, content = content)
    }
}
