package io.github.marinohq.beluga.ui

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import io.github.marinohq.beluga.core.Link
import io.github.marinohq.beluga.core.LinkRules

/**
 * A message's text with its web addresses underlined and tappable; each is a link for screen readers and the keyboard,
 * which shows where it is by swapping the bubble's colours ([ink] on [paper]).
 */
fun linked(text: String, ink: Color, paper: Color, open: (Link) -> Unit): AnnotatedString = buildAnnotatedString {
    append(text)
    if ("://" !in text) return@buildAnnotatedString
    val look = TextLinkStyles(
        style = SpanStyle(textDecoration = TextDecoration.Underline),
        focusedStyle = SpanStyle(color = paper, background = ink),
    )
    LinkRules.find(text).forEach { l -> addLink(LinkAnnotation.Clickable(l.url, look) { open(l) }, l.start, l.end) }
}

/** Asks before a contact's link opens, and names the site it really leads to. */
@Composable
fun LinkDialog(link: Link, tell: (String) -> Unit, close: () -> Unit) {
    val r = LocalRoles.current
    val context = LocalContext.current
    AlertDialog(
        onDismissRequest = close,
        title = { Text("Open this link?", style = Type.title3) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(Space.s2)) {
                Text("It leads to", style = Type.caption, color = r.muted)
                Text(link.host, style = Type.heading, color = r.text)
                Text(link.url, style = Type.caption, color = r.muted, maxLines = 4, overflow = TextOverflow.Ellipsis)
                Text("Your browser opens it. The site can see your internet address.", style = Type.caption, color = r.muted)
            }
        },
        confirmButton = {
            TextButton(onClick = {
                close()
                try {
                    context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(link.url)).addCategory(Intent.CATEGORY_BROWSABLE))
                } catch (e: ActivityNotFoundException) {
                    tell("No app on this phone opens links.")
                }
            }) { Text("Open") }
        },
        dismissButton = {
            TextButton(onClick = {
                close()
                (context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager).setPrimaryClip(ClipData.newPlainText("Link", link.url))
                tell("Link copied.")
            }) { Text("Copy link") }
            TextButton(onClick = close) { Text("Cancel") }
        },
    )
}
