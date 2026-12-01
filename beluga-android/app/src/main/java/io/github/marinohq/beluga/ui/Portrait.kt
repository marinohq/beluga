package io.github.marinohq.beluga.ui

import android.content.Context
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathFillType
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.marinohq.beluga.core.Portraits

private var loaded: Portraits? = null
private val vectors = HashMap<String, ImageVector>()

private fun read(context: Context, file: String) = context.assets.open("portraits/$file").bufferedReader().use { it.readText() }

private fun portraits(context: Context) = loaded ?: Portraits.parse(read(context, "portraits.json")).also { loaded = it }

private fun hex(s: String) = Color(0xFF000000 or s.drop(1).toLong(16))

private fun vector(context: Context, pose: String): ImageVector = vectors.getOrPut(pose) {
    ImageVector.Builder(pose, 100.dp, 100.dp, 100f, 100f).apply {
        Portraits.shapes(read(context, "$pose.svg")).forEach { s ->
            addPath(
                addPathNodes(s.d),
                pathFillType = if (s.evenOdd) PathFillType.EvenOdd else PathFillType.NonZero,
                fill = s.fill?.let { SolidColor(hex(it)) }, stroke = s.stroke?.let { SolidColor(hex(it)) }, strokeLineWidth = s.width,
                strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round,
            )
        }
    }.build()
}

/** The contact's own Balu; offline is paler, with a hollow dot. Decoration: the words beside it say the same. */
@Composable
fun Presence(short: String, size: Dp, online: Boolean) {
    val r = LocalRoles.current
    val context = LocalContext.current
    val pick = remember(short) { portraits(context).of(short) }
    val painter = rememberVectorPainter(remember(pick.pose) { vector(context, pick.pose) })
    val tint = hex(pick.tint)
    Box(Modifier.size(size)) {
        Image(painter, contentDescription = null, modifier = Modifier.size(size).clip(CircleShape).background(if (online) tint else lerp(r.panel, tint, 0.45f)))
        val dot = Modifier.align(Alignment.BottomEnd).size(size / 3).background(r.panel, CircleShape).padding(2.dp)
        Box(if (online) dot.background(r.ok, CircleShape) else dot.border(2.dp, r.muted, CircleShape))
    }
}
