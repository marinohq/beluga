package io.github.marinohq.beluga.ui

import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import io.github.marinohq.beluga.core.Link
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
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

@Composable
fun Emote(id: Int, size: Dp, modifier: Modifier = Modifier) =
    Image(painterResource(id), contentDescription = null, modifier = modifier.size(size))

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
            focusedBorderColor = r.accent, unfocusedBorderColor = r.muted, focusedTextColor = r.text, unfocusedTextColor = r.text,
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
fun TextBubble(text: String, out: Boolean, modifier: Modifier = Modifier, tail: Boolean = true, onLink: (Link) -> Unit = {}) {
    val r = LocalRoles.current
    val open by rememberUpdatedState(onLink)
    val ink = if (out) r.onOutBubble else r.text
    val paper = if (out) r.outBubble else r.inBubble
    Text(
        remember(text, ink, paper) { linked(text, ink, paper) { open(it) } }, style = Type.body, color = ink,
        modifier = modifier.background(paper, bubbleShape(out, tail))
            .padding(horizontal = Space.s3, vertical = if (Look.current.compact) Space.s1 else Space.s2),
    )
}

/** Something went wrong, or needs the user: screen readers say it when it appears. */
@Composable
fun Problem(text: String, modifier: Modifier = Modifier, style: TextStyle = Type.caption) =
    Text(text, style = style, color = LocalRoles.current.warn, modifier = modifier.semantics { liveRegion = LiveRegionMode.Polite })

/** A screen of text and controls below its top bar: it scrolls, and on a wide screen its lines stay short. */
@Composable
fun Page(align: Alignment.Horizontal = Alignment.Start, content: @Composable ColumnScope.() -> Unit) {
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()), horizontalAlignment = Alignment.CenterHorizontally) {
        Column(
            Modifier.widthIn(max = 600.dp).fillMaxWidth().padding(Space.s4),
            verticalArrangement = Arrangement.spacedBy(Space.s3), horizontalAlignment = align, content = content,
        )
    }
}

/** Buttons side by side, or below each other where they don't fit (large text, narrow screens). */
@Composable
fun Buttons(modifier: Modifier = Modifier, align: Alignment.Horizontal = Alignment.Start, content: @Composable () -> Unit) =
    FlowRow(modifier, horizontalArrangement = Arrangement.spacedBy(Space.s3, align), verticalArrangement = Arrangement.spacedBy(Space.s1)) { content() }

/** A centred empty state: Balu, a Belu Hand title, a sans-serif explanation, then actions. Scrolls where it doesn't fit. */
@Composable
fun EmptyState(emote: Int, title: String, body: String, actions: @Composable () -> Unit = {}) {
    val r = LocalRoles.current
    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(Space.s6),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(Space.s3),
    ) {
        Emote(emote, 96.dp)
        Text(title, style = Type.title1, color = r.text, textAlign = TextAlign.Center, modifier = Modifier.semantics { heading() })
        Text(body, style = Type.body, color = r.muted, textAlign = TextAlign.Center)
        Spacer(Modifier.height(Space.s2))
        Buttons(align = Alignment.CenterHorizontally) { actions() }
    }
}
