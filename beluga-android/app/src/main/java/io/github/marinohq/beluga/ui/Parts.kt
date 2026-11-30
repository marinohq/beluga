package io.github.marinohq.beluga.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

@Composable
fun Emote(id: Int, size: Dp, modifier: Modifier = Modifier) =
    Image(painterResource(id), contentDescription = null, modifier = modifier.size(size))

private val sky = Color(0xFF7ED3FC) // belu-sky, belu-tide (assets/brand/palette.md)
private val tide = Color(0xFF70B4DD)

/** Balu as presence. He is white with a fine outline: the palette's sky behind him reads on every theme. */
@Composable
fun Presence(id: Int, size: Dp, away: Boolean) {
    val back = if (away) lerp(LocalRoles.current.panel, tide, 0.7f) else sky
    Image(painterResource(id), contentDescription = null, modifier = Modifier.size(size).background(back, CircleShape).padding(size / 8))
}

@Composable
fun Primary(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true) {
    val r = LocalRoles.current
    Button(
        onClick = onClick, enabled = enabled, modifier = modifier,
        shape = RoundedCornerShape(Radius.md),
        colors = ButtonDefaults.buttonColors(containerColor = r.accent, contentColor = r.onAccent),
        contentPadding = PaddingValues(horizontal = Space.s4, vertical = Space.s3),
    ) { Text(text, style = Type.label) }
}

@Composable
fun Secondary(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true) {
    val r = LocalRoles.current
    OutlinedButton(
        onClick = onClick, enabled = enabled, modifier = modifier,
        shape = RoundedCornerShape(Radius.md), border = BorderStroke(1.dp, r.line),
        colors = ButtonDefaults.outlinedButtonColors(contentColor = r.text),
        contentPadding = PaddingValues(horizontal = Space.s4, vertical = Space.s3),
    ) { Text(text, style = Type.label) }
}

@Composable
fun Field(value: String, onChange: (String) -> Unit, label: String, modifier: Modifier = Modifier, singleLine: Boolean = true, minLines: Int = 1, enabled: Boolean = true) {
    val r = LocalRoles.current
    OutlinedTextField(
        value = value, onValueChange = onChange, label = { Text(label, style = Type.caption) },
        modifier = modifier.fillMaxWidth(), singleLine = singleLine, minLines = minLines, enabled = enabled,
        textStyle = Type.body, shape = RoundedCornerShape(Radius.md),
        colors = OutlinedTextFieldDefaults.colors(
            focusedBorderColor = r.accent, unfocusedBorderColor = r.line, focusedTextColor = r.text, unfocusedTextColor = r.text,
            focusedLabelColor = r.accent, unfocusedLabelColor = r.muted, cursorColor = r.accent,
        ),
    )
}

/** A bubble's corners: rounded, with a small tail corner on the sender's side (as on the desktop). */
fun bubbleShape(out: Boolean, tail: Boolean = true): RoundedCornerShape {
    val (big, small) = when (Look.current.bubbles) {
        "soft" -> 20.dp to 20.dp
        "square" -> Radius.sm to 2.dp
        else -> Radius.lg to Radius.sm
    }
    return RoundedCornerShape(big, big, if (out && tail) small else big, if (!out && tail) small else big)
}

@Composable
fun TextBubble(text: String, out: Boolean, modifier: Modifier = Modifier, tail: Boolean = true) {
    val r = LocalRoles.current
    Text(
        text, style = Type.body, color = if (out) r.onOutBubble else r.text,
        modifier = modifier.background(if (out) r.outBubble else r.inBubble, bubbleShape(out, tail))
            .padding(horizontal = Space.s3, vertical = if (Look.current.compact) Space.s1 else Space.s2),
    )
}

/** A centred empty state: Balu, a Belu Hand title, a sans-serif explanation, then actions. */
@Composable
fun EmptyState(emote: Int, title: String, body: String, actions: @Composable () -> Unit = {}) {
    val r = LocalRoles.current
    Column(
        Modifier.fillMaxWidth().padding(Space.s6),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(Space.s3),
    ) {
        Emote(emote, 96.dp)
        Text(title, style = Type.title1, color = r.text, textAlign = TextAlign.Center)
        Text(body, style = Type.body, color = r.muted, textAlign = TextAlign.Center)
        Spacer(Modifier.height(Space.s2))
        Row(horizontalArrangement = Arrangement.spacedBy(Space.s3)) { actions() }
    }
}
