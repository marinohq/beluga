package io.github.marinohq.beluga.ui

import androidx.compose.foundation.layout.FlowRow
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import io.github.marinohq.beluga.core.AppState
import io.github.marinohq.beluga.core.Beluga
import kotlinx.coroutines.launch

/**
 * Your picture (Settings): one of the drawn Balus in a colour, or a photo of yours. Contacts see it the next time
 * they're connected. A photo is made into a small square on this phone first, without its location or camera data.
 */
@Composable
fun FacePicker(st: AppState, beluga: Beluga) {
    val r = LocalRoles.current
    val context = LocalContext.current
    val choices = remember { portraitChoices(context) }
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var note by remember { mutableStateOf<String?>(null) }
    val current = choices.chosen(st.portrait)
    val tint = current?.let { choices.tints.indexOf(it.tint) } ?: 0

    fun run(done: String?, f: suspend () -> Unit) {
        if (busy) return
        busy = true
        note = null
        scope.launch {
            note = try {
                f()
                done
            } catch (e: Exception) {
                e.message ?: "That didn't work."
            } finally {
                busy = false
            }
        }
    }
    val choose = { pose: String, t: Int -> run("Saved. Your contacts will see it.") { beluga.setPortrait("$pose-$t") } }
    // The system photo picker: no permission, and only the one photo the user picks reaches the app.
    val photo = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri: Uri? ->
        if (uri != null) run("Saved. Your contacts will see it.") { beluga.setPhoto(uri) }
    }

    Column(verticalArrangement = Arrangement.spacedBy(Space.s2)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.s3)) {
            Presence(st.short, 64.dp, online = true, portrait = st.portrait, picture = st.picture, dot = false)
            Column(Modifier.weight(1f)) {
                Text("Your picture", style = Type.label, color = r.text, modifier = Modifier.semantics { heading() })
                Text(
                    note ?: "Pick a Balu or use a photo. Your contacts see it.", style = Type.caption, color = r.muted,
                    modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                )
            }
        }
        Column(Modifier.selectableGroup(), verticalArrangement = Arrangement.spacedBy(Space.s1)) {
            choices.poses.chunked(4).forEach { row ->
                Row(horizontalArrangement = Arrangement.spacedBy(Space.s2)) {
                    row.forEach { pose ->
                        val on = st.picture.isEmpty() && current?.pose == pose
                        Box(
                            Modifier.weight(1f).selectable(selected = on, enabled = !busy, role = Role.RadioButton) { choose(pose, tint) }
                                .semantics { contentDescription = pose }.padding(Space.s1),
                            contentAlignment = Alignment.Center,
                        ) {
                            Box(Modifier.border(if (on) 3.dp else 0.dp, if (on) r.accent else Color.Transparent, CircleShape).padding(3.dp)) {
                                Presence("", 48.dp, online = true, portrait = "$pose-$tint", dot = false)
                            }
                        }
                    }
                    repeat(4 - row.size) { Spacer(Modifier.weight(1f)) }
                }
            }
        }
        FlowRow(Modifier.selectableGroup()) {
            choices.tints.forEachIndexed { i, hex ->
                val on = st.picture.isEmpty() && current != null && tint == i
                Box(
                    Modifier.size(48.dp).selectable(selected = on, enabled = !busy, role = Role.RadioButton) { choose(current?.pose ?: choices.poses[0], i) }
                        .semantics { contentDescription = tintName(hex) }.padding(6.dp)
                        .border(if (on) 3.dp else 1.dp, if (on) r.text else r.line, CircleShape).padding(4.dp)
                        .background(Color(0xFF000000 or hex.drop(1).toLong(16)), CircleShape),
                )
            }
        }
        Buttons {
            Secondary("Use a photo", enabled = !busy, onClick = {
                photo.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
            })
            if (st.portrait.isNotEmpty() || st.picture.isNotEmpty()) {
                Secondary("Reset", enabled = !busy, onClick = { run("Back to the Balu from your ID.") { beluga.setPortrait("") } })
            }
        }
    }
}

/** A colour's spoken name (assets/brand/portraits/portraits.json "tints"). */
internal fun tintName(hex: String): String = when (hex.lowercase()) {
    "#7ed3fc" -> "Sky blue"
    "#8fe3c4" -> "Mint"
    "#ffa69a" -> "Coral"
    "#f6d583" -> "Yellow"
    "#c5b3fa" -> "Lavender"
    "#f9aed0" -> "Pink"
    "#b9d977" -> "Green"
    else -> "Colour $hex"
}
