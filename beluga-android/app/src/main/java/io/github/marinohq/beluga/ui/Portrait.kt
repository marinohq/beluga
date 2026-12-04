package io.github.marinohq.beluga.ui

import android.content.Context
import android.graphics.Bitmap
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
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

/** Profile pictures by hash (Beluga.picture); the app provides it, previews and tests get none. */
val LocalPictures = staticCompositionLocalOf<suspend (String) -> Bitmap?> { { null } }

/** The poses and colours a user may choose for their own picture. */
fun portraitChoices(context: Context): Portraits = portraits(context)

/**
 * Someone's own picture, else the Balu they chose, else the one from their ID; offline is paler, with a hollow dot
 * ([dot] false: no dot). Decoration: the words beside it say the same.
 */
@Composable
fun Presence(short: String, size: Dp, online: Boolean, portrait: String = "", picture: String = "", dot: Boolean = true) {
    val r = LocalRoles.current
    val context = LocalContext.current
    val load = LocalPictures.current
    val pick = remember(short, portrait) { portraits(context).face(short, portrait) }
    val painter = rememberVectorPainter(remember(pick.pose) { vector(context, pick.pose) })
    val photo by produceState<ImageBitmap?>(null, picture) { value = if (picture.isEmpty()) null else load(picture)?.asImageBitmap() }
    val tint = hex(pick.tint)
    Box(Modifier.size(size)) {
        val round = Modifier.size(size).clip(CircleShape)
        val shown = photo
        if (shown != null) {
            Image(shown, contentDescription = null, contentScale = ContentScale.Crop, alpha = if (online) 1f else 0.6f, modifier = round)
        } else {
            Image(painter, contentDescription = null, modifier = round.background(if (online) tint else lerp(r.panel, tint, 0.45f)))
        }
        if (dot) {
            val d = Modifier.align(Alignment.BottomEnd).size(size / 3).background(r.panel, CircleShape).padding(2.dp)
            Box(if (online) d.background(r.ok, CircleShape) else d.border(2.dp, r.muted, CircleShape))
        }
    }
}
