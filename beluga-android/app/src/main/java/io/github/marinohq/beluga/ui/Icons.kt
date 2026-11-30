package io.github.marinohq.beluga.ui

import android.content.Context
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.painter.Painter
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.marinohq.beluga.R

// Our own line drawings (assets/brand/ui-icons, the same files the desktop uses): nothing but <path d="…"/>.

private val pathRe = Regex("<path d=\"([^\"]+)\"/>")

/** The path data of one drawing in the APK's assets; empty when it isn't there. */
fun drawing(context: Context, file: String): List<String> =
    runCatching { context.assets.open(file).bufferedReader().use { it.readText() } }.getOrDefault("")
        .let { svg -> pathRe.findAll(svg).map { it.groupValues[1] }.toList() }

private val icons = HashMap<String, ImageVector>()

private fun icon(context: Context, name: String): ImageVector = icons.getOrPut(name) {
    ImageVector.Builder(name, 24.dp, 24.dp, 24f, 24f).apply {
        drawing(context, "ui-icons/$name.svg").forEach { d ->
            addPath(addPathNodes(d), stroke = SolidColor(Color.Black), strokeLineWidth = 2.3f, strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round)
        }
    }.build()
}

@Composable
private fun painter(name: String): Painter {
    if (name == "more") return painterResource(R.drawable.icon_more) // the brand sheet's own
    val context = LocalContext.current
    return rememberVectorPainter(remember(name) { icon(context, name) })
}

/** An icon button with the 48 dp touch target and a spoken name. */
@Composable
fun IconBtn(name: String, label: String, onClick: () -> Unit, modifier: Modifier = Modifier, tint: Color = LocalRoles.current.muted, enabled: Boolean = true) {
    IconButton(onClick = onClick, modifier = modifier.size(48.dp), enabled = enabled) { Glyph(name, label, tint) }
}

@Composable
fun Glyph(name: String, label: String?, tint: Color, size: Dp = 24.dp) = Icon(painter(name), contentDescription = label, tint = tint, modifier = Modifier.size(size))
