package io.github.marinohq.beluga.ui

import android.app.Activity
import android.provider.Settings
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.view.WindowCompat
import androidx.lifecycle.compose.LifecycleResumeEffect
import io.github.marinohq.beluga.R

// The design system (assets/brand/system.json, roles in design-system.md) in Compose terms: 1 rem = 16 sp/dp.

val BeluHand = FontFamily(Font(R.font.belu_hand))

object Space {
    val s1 = 4.dp; val s2 = 8.dp; val s3 = 12.dp; val s4 = 16.dp; val s5 = 24.dp; val s6 = 32.dp; val s7 = 48.dp
}

object Radius {
    val sm = 6.dp; val md = 10.dp; val lg = 14.dp; val pill = 999.dp
}

/** assets/brand/system.json motion_ms and ease. Opacity and transforms only (design-system.md "Motion"). */
object Motion {
    const val FAST = 120
    const val BASE = 180
    const val SLOW = 240
    val EaseOut = CubicBezierEasing(0.2f, 0f, 0f, 1f)
    val EaseIn = CubicBezierEasing(0.3f, 0f, 1f, 1f)
}

val LocalRoles = staticCompositionLocalOf { BelugaLight.roles }

/** True when the phone's "remove animations" or Settings > Appearance > Reduce motion is on. */
val LocalReduceMotion = staticCompositionLocalOf { false }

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
    val context = LocalContext.current
    Look.load(context)
    val look = Look.current
    val dark = when (look.mode) {
        "light" -> false
        "dark" -> true
        else -> isSystemInDarkTheme()
    }
    val theme = remember(look.lightTheme, look.darkTheme, dark) { Themes.find(context, if (dark) look.darkTheme else look.lightTheme, dark) }
    val r = theme.roles
    val scheme = (if (dark) darkColorScheme() else lightColorScheme()).copy(
        primary = r.accent, onPrimary = r.onAccent, background = r.bg, onBackground = r.text, surface = r.panel, onSurface = r.text,
        onSurfaceVariant = r.muted, outline = r.line, outlineVariant = r.line, error = r.danger, onError = r.bg,
        surfaceContainerLowest = r.panel, surfaceContainerLow = r.panel, surfaceContainer = r.panel, surfaceContainerHigh = r.panel, surfaceContainerHighest = r.panel,
        secondaryContainer = r.inBubble, onSecondaryContainer = r.text, surfaceTint = r.panel,
    )
    val typography = Typography(bodyLarge = Type.body, bodyMedium = Type.body, labelLarge = Type.label, titleLarge = Type.name)

    // Read on every resume: the user may have changed it in the system settings meanwhile.
    var systemReduced by remember { mutableStateOf(false) }
    LifecycleResumeEffect(Unit) {
        systemReduced = Settings.Global.getFloat(context.contentResolver, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f
        onPauseOrDispose {}
    }
    val reduced = systemReduced || look.reduceMotion

    // Dark status and navigation icons on a light theme and the other way round, whatever the system theme is.
    val view = LocalView.current
    SideEffect {
        (view.context as? Activity)?.window?.let { w ->
            WindowCompat.getInsetsController(w, view).apply {
                isAppearanceLightStatusBars = !dark
                isAppearanceLightNavigationBars = !dark
            }
        }
    }

    CompositionLocalProvider(LocalRoles provides r, LocalReduceMotion provides reduced) {
        MaterialTheme(colorScheme = scheme, typography = typography) {
            Box {
                content()
                ThemeFade(theme, reduced)
            }
        }
    }
}

/** A change of theme fades in from the new background in 120 ms: one layer's opacity, nothing recomposes per frame. */
@Composable
private fun ThemeFade(theme: AppTheme, reduced: Boolean) {
    val cover = remember { Animatable(0f) }
    var shown by remember { mutableStateOf(theme.id) }
    LaunchedEffect(theme.id) {
        if (theme.id == shown) return@LaunchedEffect
        shown = theme.id
        if (reduced) return@LaunchedEffect
        cover.snapTo(0.7f)
        cover.animateTo(0f, tween(Motion.FAST, easing = LinearEasing))
    }
    Box(Modifier.fillMaxSize().graphicsLayer { alpha = cover.value }.background(theme.roles.bg))
}
