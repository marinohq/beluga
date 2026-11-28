package io.github.marinohq.beluga.ui

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Canvas
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.ImageShader
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.TileMode
import androidx.compose.ui.graphics.drawscope.CanvasDrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.graphics.vector.toPath
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import kotlin.math.roundToInt

// Chat wallpapers (assets/brand/wallpapers, rules in its README): our own seamless tiles, drawn once into a small bitmap
// in the theme's tint and repeated by a shader.

/** Names of the drawings; "none" is no wallpaper. */
val Wallpapers = listOf(
    "none" to "None", "bubbles" to "Bubbles", "carved" to "Block print", "chart" to "Drafting paper",
    "depths" to "Depths", "signals" to "Signals", "waves" to "Waves",
)

/** The accent mixed into the background until it just shows: 1.16:1 on light themes, 1.22:1 on dark ones. */
fun wallpaperTint(r: Roles): Color {
    val want = if (r.bg.luminance() < 0.18f) 1.22f else 1.16f
    var lo = 0f
    var hi = 1f
    repeat(12) {
        val mid = (lo + hi) / 2
        if (contrast(lerp(r.bg, r.accent, mid), r.bg) < want) lo = mid else hi = mid
    }
    return lerp(r.bg, r.accent, hi)
}

private val attr = { name: String -> Regex(" $name=\"([0-9.]+)\"") }

private fun tile(context: Context, name: String, tint: Color, density: Density, dir: LayoutDirection): ImageBitmap? {
    val svg = runCatching { context.assets.open("wallpapers/$name.svg").bufferedReader().use { it.readText() } }.getOrNull() ?: return null
    val w = attr("width").find(svg)?.groupValues?.get(1)?.toFloatOrNull() ?: return null
    val h = attr("height").find(svg)?.groupValues?.get(1)?.toFloatOrNull() ?: return null
    val stroke = attr("stroke-width").find(svg)?.groupValues?.get(1)?.toFloatOrNull() ?: return null
    // At most 1200 px wide (a few MB): very dense screens get a slightly softer line.
    val zoom = minOf(density.density, 1200f / maxOf(w, h))
    val bitmap = ImageBitmap((w * zoom).roundToInt().coerceAtLeast(1), (h * zoom).roundToInt().coerceAtLeast(1))
    val paths = drawing(context, "wallpapers/$name.svg").map { addPathNodes(it).toPath() }
    CanvasDrawScope().draw(density, dir, Canvas(bitmap), Size(bitmap.width.toFloat(), bitmap.height.toFloat())) {
        scale(bitmap.width / w, bitmap.height / h, pivot = androidx.compose.ui.geometry.Offset.Zero) {
            paths.forEach { drawPath(it, tint, style = Stroke(stroke, cap = StrokeCap.Round, join = StrokeJoin.Round)) }
        }
    }
    return bitmap
}

/** The repeating brush for a wallpaper on these colours, or null for none. Drawn once per wallpaper and theme. */
@Composable
fun rememberWallpaper(name: String, r: Roles = LocalRoles.current): ShaderBrush? {
    val context = LocalContext.current
    val density = LocalDensity.current
    val dir = LocalLayoutDirection.current
    return remember(name, r, density) {
        if (Wallpapers.none { it.first == name } || name == "none") return@remember null
        tile(context, name, wallpaperTint(r), density, dir)?.let { ShaderBrush(ImageShader(it, TileMode.Repeated, TileMode.Repeated)) }
    }
}
