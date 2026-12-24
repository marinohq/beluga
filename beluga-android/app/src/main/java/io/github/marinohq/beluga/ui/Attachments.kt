package io.github.marinohq.beluga.ui

import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.ui.semantics.Role
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.rememberTransformableState
import androidx.compose.foundation.gestures.transformable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.content.FileProvider
import io.github.marinohq.beluga.core.FileItem
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.foundation.shape.CircleShape
import io.github.marinohq.beluga.core.Media
import io.github.marinohq.beluga.core.Message
import io.github.marinohq.beluga.core.Progress
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File

// File items in the conversation: pictures inline, other files as a
// compact bubble, progress inside the bubble, Retry on a failed send.

/** A picture being decoded off the main thread: [done] once tried, [bitmap] null if it can't be shown. */
private data class Picture(val done: Boolean, val bitmap: Bitmap?)

@Composable
private fun rememberPicture(path: String, edge: Int): Picture {
    val p by produceState(Picture(false, null), path, edge) {
        value = Picture(true, withContext(Dispatchers.IO) { runCatching { Media.decode(path, edge) }.getOrNull() })
    }
    return p
}

@Composable
fun FileBubbleContent(m: Message, f: FileItem, progress: Progress?, onView: () -> Unit, onOpen: () -> Unit) {
    val r = LocalRoles.current
    val out = m.outgoing
    val shape = bubbleShape(out)
    val loading = if (Media.canPreview(f)) rememberPicture(f.path, Media.THUMB_EDGE) else Picture(true, null)
    val picture = loading.bitmap
    val video by produceState(false, f.path, f.mime) { value = withContext(Dispatchers.IO) { Media.canPlay(f) } }
    Column(horizontalAlignment = if (out) Alignment.End else Alignment.Start) {
        if (video && picture == null && m.state != "sending") {
            InlineVideo(f, shape, if (m.state == "failed") r.warn else r.line)
        } else if (!loading.done) {
            // Decoding: hold the space a picture takes, so nothing jumps when it appears.
            Box(Modifier.width(240.dp).aspectRatio(4f / 3f).background(r.inBubble, shape))
        } else if (picture != null) {
            Image(
                picture.asImageBitmap(), contentDescription = "Picture ${f.name}. Open.", contentScale = ContentScale.Crop,
                modifier = Modifier.widthIn(max = 280.dp).heightIn(min = 96.dp, max = 320.dp).aspectRatio(Media.aspect(picture))
                    .clip(shape).border(1.dp, if (m.state == "failed") r.warn else r.line, shape).clickable(role = Role.Button, onClick = onView),
            )
        } else {
            val opens = m.state != "sending" && m.state != "failed"
            val shareOnly = f.name.endsWith(".apk", ignoreCase = true) || f.mime == "application/vnd.android.package-archive"
            Row(
                Modifier.width(260.dp).background(if (out) r.outBubble else r.inBubble, shape)
                    .then(if (m.state == "failed") Modifier.border(1.dp, r.warn, shape) else Modifier)
                    .clickable(enabled = opens, role = Role.Button, onClick = onOpen)
                    .padding(Space.s3)
                    .semantics(mergeDescendants = true) { contentDescription = "${f.name}, ${size(f.size)}." + if (!opens) "" else if (shareOnly) " Share." else " Open." },
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.s3),
            ) {
                Box(Modifier.size(40.dp).background(if (out) r.onOutBubble else r.panel, RoundedCornerShape(Radius.md)), contentAlignment = Alignment.Center) {
                    Text(ext(f.name), style = Type.small.copy(fontWeight = FontWeight.SemiBold), color = if (out) r.outBubble else r.accent)
                }
                Column(Modifier.weight(1f)) {
                    Text(f.name, style = Type.label, color = if (out) r.onOutBubble else r.text, maxLines = 1, overflow = TextOverflow.MiddleEllipsis)
                    Text(size(f.size), style = Type.small, color = if (out) r.onOutBubble else r.muted)
                }
            }
        }
        if (progress != null) {
            LinearProgressIndicator(
                progress = { progress.percent / 100f }, color = r.accent, trackColor = r.line,
                modifier = Modifier.width(if (picture != null) 200.dp else 260.dp).padding(top = Space.s1).semantics { contentDescription = "${progress.percent}%" },
            )
        }
    }
}

/**
 * A video in the conversation: a tile with its name and size until the user taps play, then the system player in its
 * place, with its controls. Nothing is read or decoded before the tap.
 */
@Composable
private fun InlineVideo(f: FileItem, shape: androidx.compose.ui.graphics.Shape, edge: androidx.compose.ui.graphics.Color) {
    val r = LocalRoles.current
    var playing by remember(f.path) { mutableStateOf(false) }
    val box = Modifier.width(280.dp).aspectRatio(16f / 9f).clip(shape).border(1.dp, edge, shape).background(androidx.compose.ui.graphics.Color.Black)
    if (playing) {
        AndroidView(
            modifier = box,
            factory = { ctx ->
                android.widget.VideoView(ctx).apply {
                    val controls = android.widget.MediaController(ctx)
                    controls.setAnchorView(this)
                    setMediaController(controls)
                    setOnErrorListener { _, _, _ -> playing = false; true }
                    setVideoPath(f.path)
                    start()
                }
            },
            onRelease = { it.stopPlayback() },
        )
    } else {
        Box(
            box.clickable(role = Role.Button) { playing = true }.semantics(mergeDescendants = true) { contentDescription = "Video ${f.name}, ${size(f.size)}. Play." },
            contentAlignment = Alignment.Center,
        ) {
            Box(Modifier.size(56.dp).background(r.panel.copy(alpha = 0.85f), CircleShape), contentAlignment = Alignment.Center) {
                Text("▶", style = Type.title3, color = r.text)
            }
            Text(
                "${f.name} · ${size(f.size)}", style = Type.small, color = androidx.compose.ui.graphics.Color.White, maxLines = 1,
                overflow = TextOverflow.MiddleEllipsis, modifier = Modifier.align(Alignment.BottomStart).padding(Space.s2),
            )
        }
    }
}

private fun ext(name: String): String {
    val e = name.substringAfterLast('.', "")
    return if (e.length in 1..4) e.uppercase() else "FILE"
}

/** Opens a file with another app (the user picks one); the file stays in Beluga's storage. */
fun openFile(context: Context, f: FileItem): String? {
    val file = File(f.path)
    if (!file.isFile) return "That file is no longer on this phone."
    // Never offer to install an app a contact sent; sharing it on is the user's own step.
    if (f.name.endsWith(".apk", ignoreCase = true) || f.mime == "application/vnd.android.package-archive") return shareFile(context, f)
    return try {
        val uri = FileProvider.getUriForFile(context, context.packageName + ".files", file)
        val view = Intent(Intent.ACTION_VIEW).setDataAndType(uri, f.mime.ifEmpty { "application/octet-stream" })
            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        context.startActivity(Intent.createChooser(view, f.name))
        null
    } catch (e: IllegalArgumentException) {
        "That file can't be opened from here."
    } catch (e: ActivityNotFoundException) {
        "No app on this phone opens that kind of file."
    }
}

/** Sends a file to another app (share sheet). */
fun shareFile(context: Context, f: FileItem): String? {
    val file = File(f.path)
    if (!file.isFile) return "That file is no longer on this phone."
    val uri = runCatching { FileProvider.getUriForFile(context, context.packageName + ".files", file) }.getOrNull()
        ?: return "That file can't be shared from here."
    val send = Intent(Intent.ACTION_SEND).setType(f.mime.ifEmpty { "application/octet-stream" })
        .putExtra(Intent.EXTRA_STREAM, uri).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    context.startActivity(Intent.createChooser(send, f.name))
    return null
}

/**
 * Full-screen picture: pinch to zoom (1×–5×) and pan, double-tap toggles 2.5×, Back or Close shuts it. A solid
 * backdrop, no blur. The picture is decoded at up to [Media.VIEW_EDGE] pixels.
 */
@Composable
fun ImageViewer(f: FileItem, caption: String, onClose: () -> Unit) {
    val context = LocalContext.current
    val loading = rememberPicture(f.path, Media.VIEW_EDGE)
    val picture = loading.bitmap
    var scale by remember { mutableFloatStateOf(1f) }
    var offset by remember { mutableStateOf(Offset.Zero) }
    var error by remember { mutableStateOf<String?>(null) }
    val zoom = rememberTransformableState { z, pan, _ ->
        scale = (scale * z).coerceIn(1f, 5f)
        offset = if (scale == 1f) Offset.Zero else offset + pan
    }
    // Fade and scale in from 0.96; instant under reduced motion.
    val reduced = LocalReduceMotion.current
    val shown = remember { Animatable(if (reduced) 1f else 0f) }
    LaunchedEffect(Unit) { if (!reduced) shown.animateTo(1f, tween(Motion.BASE, easing = Motion.EaseOut)) }
    Dialog(onDismissRequest = onClose, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        Box(Modifier.fillMaxSize().graphicsLayer { alpha = shown.value }.background(Color(0xEB000000))) {
            picture?.let {
                Image(
                    it.asImageBitmap(), contentDescription = f.name, contentScale = ContentScale.Fit,
                    modifier = Modifier.fillMaxSize()
                        .pointerInput(Unit) {
                            detectTapGestures(onDoubleTap = {
                                if (scale > 1f) { scale = 1f; offset = Offset.Zero } else scale = 2.5f
                            })
                        }
                        .transformable(zoom)
                        .graphicsLayer { val s = scale * (0.96f + 0.04f * shown.value); scaleX = s; scaleY = s; translationX = offset.x; translationY = offset.y },
                )
            } ?: Text(if (loading.done) "This picture can't be shown." else "Opening…", style = Type.body, color = Color.White, modifier = Modifier.align(Alignment.Center))
            Row(
                Modifier.fillMaxWidth().background(Color(0x99000000))
                    .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Top)).padding(horizontal = Space.s2, vertical = Space.s1),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconBtn("close", "Close", onClose, tint = Color.White)
                Column(Modifier.weight(1f)) {
                    Text(f.name, style = Type.label, color = Color.White, maxLines = 1, overflow = TextOverflow.MiddleEllipsis)
                    Text(error ?: caption, style = Type.small, color = Color.White)
                }
                TextButton(onClick = { error = shareFile(context, f) }) { Text("Share", style = Type.label, color = Color.White) }
            }
        }
    }
}
