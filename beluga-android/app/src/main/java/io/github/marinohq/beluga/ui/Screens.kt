package io.github.marinohq.beluga.ui

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.graphics.BitmapFactory
import android.net.Uri
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.marinohq.beluga.R
import io.github.marinohq.beluga.core.AppState
import io.github.marinohq.beluga.core.Beluga
import io.github.marinohq.beluga.core.Contact
import io.github.marinohq.beluga.core.Message
import io.github.marinohq.beluga.core.Progress
import io.github.marinohq.beluga.core.stateLabel
import io.github.marinohq.beluga.core.Safety
import kotlinx.coroutines.launch
import org.json.JSONObject
import java.text.DateFormat
import java.util.Date

sealed interface Screen {
    data object Home : Screen
    data class Chat(val short: String) : Screen
    data object Invite : Screen
    data class Add(val link: String = "") : Screen
    data class Verify(val short: String) : Screen
    data object Settings : Screen
}

@Composable
fun BelugaApp(beluga: Beluga, onboarded: Boolean, setOnboarded: () -> Unit, deepLink: String?) {
    val st by beluga.state.collectAsStateWithLifecycle()
    var screen: Screen by remember { mutableStateOf(if (deepLink != null) Screen.Add(deepLink) else Screen.Home) }
    var welcome by remember { mutableStateOf(!onboarded) }
    val r = LocalRoles.current

    Box(Modifier.fillMaxSize().background(r.bg).safeDrawingPadding().imePadding()) {
        when {
            st.failed != null -> EmptyState(R.drawable.belu_sad, "Beluga didn't start", st.failed!!)
            !st.started -> EmptyState(R.drawable.belu_searching, "Starting…", "Getting your node ready.")
            welcome && st.contacts.isEmpty() -> Welcome(beluga, st) { next ->
                welcome = false
                setOnboarded()
                screen = next
            }
            else -> {
                // Back from a chat also closes it for the unread count (ux-audit §1 #2).
                if (screen != Screen.Home) BackHandler { beluga.open = null; screen = Screen.Home }
                when (val s = screen) {
                    Screen.Home -> Home(st, beluga) { screen = it }
                    is Screen.Chat -> Chat(st, beluga, s.short, go = { screen = it })
                    Screen.Invite -> InviteScreen(beluga) { screen = Screen.Home }
                    is Screen.Add -> AddScreen(beluga, s.link, back = { screen = Screen.Home }) { screen = Screen.Chat(it) }
                    is Screen.Verify -> VerifyScreen(beluga, s.short) { screen = Screen.Chat(s.short) }
                    Screen.Settings -> SettingsScreen(st, beluga) { screen = Screen.Home }
                }
            }
        }
        st.notice?.let { n ->
            AlertDialog(
                onDismissRequest = { beluga.dismissNotice() },
                confirmButton = { TextButton(onClick = { beluga.dismissNotice() }) { Text("OK") } },
                text = { Text(n, style = Type.body) },
            )
        }
        st.offers.firstOrNull()?.let { o ->
            val scope = rememberCoroutineScope()
            fun answer(accept: Boolean) = scope.launch {
                runCatching { beluga.call("file.accept", JSONObject().put("transfer", o.transfer).put("accept", accept)) }
                beluga.dropOffer(o.transfer, declinedByUser = !accept)
            }
            AlertDialog(
                onDismissRequest = {},
                title = { Text("A file from ${o.from}", style = Type.heading) },
                text = { Text("${o.from} wants to send you ${o.name} (${size(o.size)}).", style = Type.body) },
                confirmButton = { TextButton(onClick = { answer(true) }) { Text("Accept") } },
                dismissButton = { TextButton(onClick = { answer(false) }) { Text("Decline") } },
            )
        }
    }
}

fun size(n: Long): String = when {
    n >= 1 shl 30 -> "%.1f GiB".format(n / (1 shl 30).toDouble())
    n >= 1 shl 20 -> "%.0f MiB".format(n / (1 shl 20).toDouble())
    n >= 1 shl 10 -> "%.0f KiB".format(n / 1024.0)
    else -> "$n bytes"
}

@Composable
private fun Welcome(beluga: Beluga, st: AppState, done: (Screen) -> Unit) {
    val r = LocalRoles.current
    var step by remember { mutableStateOf(1) }
    var name by remember { mutableStateOf(st.me) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(Space.s5),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(Space.s3, Alignment.CenterVertically),
    ) {
        if (step == 1) {
            Emote(R.drawable.belu_singing, 112.dp)
            Text("Welcome to Beluga", style = Type.displayL, color = r.text, modifier = Modifier.semantics { heading() })
            Text("Chat and share files with people you know, straight from your phone to theirs. No account, no phone number, no company in the middle.", style = Type.body, color = r.muted)
            Field(name, { name = it.take(64) }, "What should your friends call you?")
            Text("Friends see this name when they add you.", style = Type.caption, color = r.muted)
            error?.let { Text(it, style = Type.caption, color = r.warn) }
            Row(horizontalArrangement = Arrangement.spacedBy(Space.s3)) {
                Primary("Continue", enabled = name.isNotBlank(), onClick = {
                    scope.launch {
                        try {
                            beluga.call("profile.set", JSONObject().put("name", name.trim()))
                            beluga.refresh()
                            step = 2
                        } catch (e: Exception) {
                            error = e.message
                        }
                    }
                })
                Secondary("Skip", { done(Screen.Home) })
            }
        } else {
            Emote(R.drawable.belu_signal, 112.dp)
            Text("Add your first friend", style = Type.title1, color = r.text, modifier = Modifier.semantics { heading() })
            Text("Beluga has no directory to search. You connect with an invite link: send yours, or use one a friend sent you. Each link works once.", style = Type.body, color = r.muted)
            Primary("Invite a friend", { done(Screen.Invite) }, Modifier.fillMaxWidth())
            Secondary("I have a link", { done(Screen.Add()) }, Modifier.fillMaxWidth())
            TextButton(onClick = { done(Screen.Home) }) { Text("Later", style = Type.label, color = r.muted) }
        }
    }
}

@Composable
private fun TopBar(title: @Composable () -> Unit, back: (() -> Unit)? = null, actions: @Composable () -> Unit = {}) {
    val r = LocalRoles.current
    Column(Modifier.background(r.panel)) {
        Row(Modifier.fillMaxWidth().padding(horizontal = Space.s3, vertical = Space.s3), verticalAlignment = Alignment.CenterVertically) {
            if (back != null) {
                TextButton(onClick = back) { Text("‹ Back", style = Type.label, color = r.accent) }
            }
            Box(Modifier.weight(1f).padding(horizontal = Space.s2)) { title() }
            actions()
        }
        HorizontalDivider(color = r.line)
    }
}

@Composable
private fun Home(st: AppState, beluga: Beluga, go: (Screen) -> Unit) {
    val r = LocalRoles.current
    Column(Modifier.fillMaxSize()) {
        TopBar(
            title = {
                Column {
                    Text("Beluga", style = Type.title2, color = r.accent)
                    Text(st.me.ifEmpty { st.short }, style = Type.caption, color = r.muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            },
            actions = { TextButton(onClick = { go(Screen.Settings) }) { Text("Settings", style = Type.label, color = r.accent) } },
        )
        Row(Modifier.fillMaxWidth().padding(Space.s3), horizontalArrangement = Arrangement.spacedBy(Space.s3)) {
            Secondary("Invite", { go(Screen.Invite) }, Modifier.weight(1f))
            Secondary("Add contact", { go(Screen.Add()) }, Modifier.weight(1f))
        }
        if (st.contacts.isEmpty()) {
            EmptyState(R.drawable.belu_sleeping, "No contacts yet", "You add people with an invite link: send yours, or use one a friend sent you.") {
                Primary("Invite a friend", { go(Screen.Invite) })
            }
        } else {
            val sorted = st.contacts.sortedWith(compareByDescending<Contact> { (st.unread[it.short] ?: 0) > 0 }.thenByDescending { it.online }.thenBy { it.display.lowercase() })
            LazyColumn(Modifier.fillMaxSize()) {
                items(sorted, key = { it.short }) { c ->
                    val n = st.unread[c.short] ?: 0
                    val emote = when {
                        n > 0 -> R.drawable.belu_singing
                        c.online -> R.drawable.belu_signal
                        else -> R.drawable.belu_sleeping
                    }
                    val desc = buildString {
                        append(c.display)
                        if (c.verified) append(", verified")
                        append(if (c.online) ", online" else ", offline")
                        if (n > 0) append(", $n unread")
                    }
                    Row(
                        Modifier.fillMaxWidth().clickable { go(Screen.Chat(c.short)) }.padding(horizontal = Space.s4, vertical = Space.s3)
                            .semantics(mergeDescendants = true) { contentDescription = desc },
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.s3),
                    ) {
                        Emote(emote, 40.dp)
                        Text(c.display + if (c.verified) " ✓" else "", style = Type.body, color = r.text, modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (n > 0) {
                            Text("$n", style = Type.small, color = r.onAccent, modifier = Modifier.background(r.accent, RoundedCornerShape(50)).padding(horizontal = Space.s2, vertical = 2.dp))
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Chat(st: AppState, beluga: Beluga, short: String, go: (Screen) -> Unit) {
    val r = LocalRoles.current
    val contact = st.contacts.find { it.short == short } ?: run { go(Screen.Home); return }
    val messages = st.history[short] ?: emptyList()
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    var draft by remember { mutableStateOf("") }
    var menu by remember { mutableStateOf(false) }
    var renaming by remember { mutableStateOf(false) }
    var removing by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val list = rememberLazyListState()
    val time = remember { DateFormat.getTimeInstance(DateFormat.SHORT) }

    LaunchedEffect(short) {
        beluga.open = short
        runCatching { beluga.loadHistory(short) }.onFailure { error = it.message }
    }
    LaunchedEffect(messages.size) {
        beluga.markRead(short)
        if (messages.isNotEmpty()) list.animateScrollToItem(messages.size - 1)
    }
    // The copy (and photo re-encode) and the transfer run in the app's scope, off the main thread (Beluga.sendFile).
    val pick = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri: Uri? ->
        if (uri != null) beluga.sendFile(short, uri)
    }
    var viewing by remember { mutableStateOf<Message?>(null) }

    Column(Modifier.fillMaxSize()) {
        TopBar(
            back = { beluga.open = null; go(Screen.Home) },
            title = {
                Column {
                    // A contact's name is text someone typed: the sans-serif "name" role, never Belu Hand.
                    Text(contact.display, style = Type.name, color = r.text, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.semantics { heading() })
                    Text(if (contact.online) "Online" else "Offline", style = Type.caption, color = r.muted)
                }
            },
            actions = {
                Box {
                    TextButton(onClick = { menu = true }) { Text("More", style = Type.label, color = r.accent) }
                    DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                        DropdownMenuItem(text = { Text(if (contact.verified) "✓ Verified" else "Verify") }, onClick = { menu = false; go(Screen.Verify(short)) })
                        DropdownMenuItem(text = { Text("Rename") }, onClick = { menu = false; renaming = true })
                        DropdownMenuItem(text = { Text("Remove") }, onClick = { menu = false; removing = true })
                    }
                }
            },
        )
        error?.let { Text(it, style = Type.caption, color = r.warn, modifier = Modifier.fillMaxWidth().background(r.warnBg).padding(Space.s3)) }
        if (messages.isEmpty()) {
            Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                EmptyState(R.drawable.belu_singing, "No messages yet", "Say hello to ${contact.display}.")
            }
        } else {
            LazyColumn(Modifier.weight(1f).fillMaxWidth().padding(horizontal = Space.s3), state = list, verticalArrangement = Arrangement.spacedBy(Space.s2)) {
                item { Spacer(Modifier.height(Space.s2)) }
                items(messages, key = { it.id }) { m ->
                    Bubble(
                        m, contact, time, progress = m.file?.let { st.progress[it.transfer] },
                        onView = { viewing = m },
                        onOpen = { m.file?.let { f -> openFile(context, f)?.let { e -> beluga.notice(e) } } },
                        onRetry = { beluga.retryFile(short, m.id) },
                    )
                }
                item { Spacer(Modifier.height(Space.s2)) }
            }
        }
        HorizontalDivider(color = r.line)
        Row(Modifier.fillMaxWidth().background(r.panel).padding(Space.s3), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.s2)) {
            TextButton(onClick = { pick.launch("*/*") }, modifier = Modifier.semantics { contentDescription = "Send a file to ${contact.display}" }) {
                Text("+", style = Type.title3, color = r.accent)
            }
            Box(Modifier.weight(1f)) { Field(draft, { draft = it }, "Message", singleLine = false) }
            Primary("Send", enabled = draft.isNotBlank(), onClick = {
                val text = draft.trim()
                scope.launch {
                    try {
                        beluga.send(short, text)
                        draft = ""
                        error = null
                    } catch (e: Exception) {
                        error = e.message
                    }
                }
            })
        }
    }

    viewing?.file?.let { f -> ImageViewer(f, time.format(Date(viewing!!.sentAtMs))) { viewing = null } }

    if (renaming) {
        var name by remember { mutableStateOf(contact.display) }
        var err by remember { mutableStateOf<String?>(null) }
        AlertDialog(
            onDismissRequest = { renaming = false },
            title = { Text("Rename contact", style = Type.title3) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(Space.s2)) {
                    Field(name, { name = it.take(64) }, "Name")
                    Text("Only you see this name. ${contact.display} isn't told.", style = Type.caption, color = r.muted)
                    err?.let { Text(it, style = Type.caption, color = r.warn) }
                }
            },
            confirmButton = {
                TextButton(enabled = name.isNotBlank(), onClick = {
                    scope.launch {
                        try {
                            beluga.call("contact.rename", JSONObject().put("contact", short).put("name", name.trim()))
                            beluga.refresh()
                            renaming = false
                        } catch (e: Exception) {
                            err = e.message
                        }
                    }
                }) { Text("Save") }
            },
            dismissButton = { TextButton(onClick = { renaming = false }) { Text("Cancel") } },
        )
    }
    if (removing) {
        AlertDialog(
            onDismissRequest = { removing = false },
            title = { Text("Remove contact?", style = Type.title3) },
            text = { Text("${contact.display} and your whole conversation are deleted from this phone. They can come back only with a new invite.", style = Type.body) },
            confirmButton = {
                TextButton(onClick = {
                    scope.launch {
                        runCatching { beluga.call("contact.remove", JSONObject().put("contact", short)) }
                        beluga.refresh()
                        removing = false
                        go(Screen.Home)
                    }
                }) { Text("Remove ${contact.display}", color = r.warn) }
            },
            dismissButton = { TextButton(onClick = { removing = false }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun Bubble(
    m: Message, contact: Contact, time: DateFormat, progress: Progress? = null,
    onView: () -> Unit = {}, onOpen: () -> Unit = {}, onRetry: () -> Unit = {},
) {
    val r = LocalRoles.current
    Column(Modifier.fillMaxWidth(), horizontalAlignment = if (m.outgoing) Alignment.End else Alignment.Start) {
        val f = m.file
        if (f != null) {
            FileBubbleContent(m, f, progress, onView, onOpen)
        } else {
            Text(
                m.text, style = Type.body, color = if (m.outgoing) r.onAccent else r.text,
                modifier = Modifier.widthIn(max = 300.dp)
                    .background(if (m.outgoing) r.accent else r.inBubble, RoundedCornerShape(Radius.lg, Radius.lg, if (m.outgoing) Radius.sm else Radius.lg, if (m.outgoing) Radius.lg else Radius.sm))
                    .padding(horizontal = Space.s3, vertical = Space.s2),
            )
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            val label = if (progress != null && m.outgoing) "Sending · ${size(progress.done)} of ${size(progress.total)}" else stateLabel(m, contact.display)
            Text(time.format(Date(m.sentAtMs)) + (if (label.isEmpty()) "" else " · $label"), style = Type.small, color = if (m.state == "failed") r.warn else r.muted, modifier = Modifier.padding(top = 2.dp))
            if ((m.state == "failed" || m.state == "waiting") && m.outgoing && f != null) {
                // Waiting files go by themselves when the contact is back; this is "try now". Failed ones need it.
                val word = if (m.state == "failed") "Retry" else "Try now"
                TextButton(onClick = onRetry, modifier = Modifier.semantics { contentDescription = "Send ${f.name} now" }) { Text(word, style = Type.label, color = r.accent) }
            }
        }
    }
}


@Composable
private fun InviteScreen(beluga: Beluga, back: () -> Unit) {
    val r = LocalRoles.current
    val context = LocalContext.current
    var uri by remember { mutableStateOf<String?>(null) }
    var qr by remember { mutableStateOf<androidx.compose.ui.graphics.ImageBitmap?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var copied by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        try {
            val u = beluga.call("invite.create", JSONObject().put("ttl_s", 86400).put("max_hints", 4)).getString("uri")
            uri = u
            val png = beluga.QR(u)
            qr = BitmapFactory.decodeByteArray(png, 0, png.size).asImageBitmap()
        } catch (e: Exception) {
            error = e.message
        }
    }
    Column(Modifier.fillMaxSize()) {
        TopBar(back = back, title = { Text("Invite a friend", style = Type.title3, color = r.text) })
        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(Space.s4), verticalArrangement = Arrangement.spacedBy(Space.s3), horizontalAlignment = Alignment.CenterHorizontally) {
            when {
                error != null -> Text(error!!, style = Type.body, color = r.warn)
                uri == null -> Text("Making an invite…", style = Type.body, color = r.muted)
                else -> {
                    Text("Let one person scan this code, or send them the link. It works once, for a day.", style = Type.body, color = r.text)
                    qr?.let {
                        Image(it, contentDescription = "QR code of the invite link", filterQuality = FilterQuality.None,
                            modifier = Modifier.size(260.dp).background(androidx.compose.ui.graphics.Color.White, RoundedCornerShape(Radius.sm)))
                    }
                    Primary("Share link", {
                        val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, uri)
                        context.startActivity(Intent.createChooser(send, "Send your Beluga invite"))
                    }, Modifier.fillMaxWidth())
                    Secondary(if (copied) "Copied" else "Copy link", {
                        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                        cm.setPrimaryClip(ClipData.newPlainText("Beluga invite", uri))
                        copied = true
                    }, Modifier.fillMaxWidth())
                    Text("Send it in a way only your friend sees. Anyone holding the link can add you until it is used.", style = Type.caption, color = r.muted)
                }
            }
        }
    }
}

@Composable
private fun AddScreen(beluga: Beluga, link: String, back: () -> Unit, added: (String) -> Unit) {
    val r = LocalRoles.current
    var uri by remember { mutableStateOf(link) }
    var name by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    Column(Modifier.fillMaxSize()) {
        TopBar(back = back, title = { Text("Add a friend", style = Type.title3, color = r.text) })
        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(Space.s4), verticalArrangement = Arrangement.spacedBy(Space.s3)) {
            Field(uri, { uri = it.trim() }, "Invite link from your friend", singleLine = false, minLines = 3, enabled = !busy)
            Field(name, { name = it.take(64) }, "Name for them (optional)", enabled = !busy)
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.s3)) {
                when {
                    busy -> {
                        Emote(R.drawable.belu_searching, 40.dp)
                        Text("Looking for your friend. Their Beluga has to be running.", style = Type.caption, color = r.text)
                    }
                    error != null -> {
                        Emote(R.drawable.belu_sad, 40.dp)
                        Text(error!!, style = Type.caption, color = r.warn)
                    }
                }
            }
            Primary(if (busy) "Adding…" else "Add", enabled = !busy && uri.startsWith("beluga://invite/"), modifier = Modifier.fillMaxWidth(), onClick = {
                busy = true
                error = null
                scope.launch {
                    try {
                        val p = JSONObject().put("uri", uri)
                        if (name.isNotBlank()) p.put("name", name.trim())
                        val c = beluga.call("contact.add", p)
                        beluga.refresh()
                        added(c.getString("short"))
                    } catch (e: Exception) {
                        error = e.message
                    } finally {
                        busy = false
                    }
                }
            })
            if (uri.isNotEmpty() && !uri.startsWith("beluga://invite/")) {
                Text("That doesn't look like a Beluga invite link (it starts with beluga://invite/).", style = Type.caption, color = r.warn)
            }
        }
    }
}

@Composable
private fun VerifyScreen(beluga: Beluga, short: String, back: () -> Unit) {
    val r = LocalRoles.current
    var safety by remember { mutableStateOf<Safety?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(short) {
        try {
            val o = beluga.call("contact.safety", JSONObject().put("contact", short))
            safety = Safety(o.optString("name"), o.getString("safety_number").split(" "), o.optBoolean("verified"))
        } catch (e: Exception) {
            error = e.message
        }
    }
    Column(Modifier.fillMaxSize()) {
        TopBar(back = back, title = { Text("Verify contact", style = Type.title3, color = r.text) })
        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(Space.s4), verticalArrangement = Arrangement.spacedBy(Space.s3)) {
            error?.let { Text(it, style = Type.body, color = r.warn) }
            safety?.let { s ->
                Text("Compare these numbers with ${s.name.ifEmpty { "your contact" }}, in person or on a call. If they match, nobody is in the middle.", style = Type.body, color = r.text)
                Column(Modifier.fillMaxWidth().background(r.panel, RoundedCornerShape(Radius.md)).padding(Space.s3).semantics(mergeDescendants = true) { contentDescription = "Safety number: " + s.groups.joinToString(", ") }) {
                    s.groups.chunked(4).forEach { row ->
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) {
                            row.forEach { Text(it, style = Type.code, color = r.text) }
                        }
                    }
                }
                if (s.verified) Text("✓ Verified", style = Type.heading, color = r.ok)
                Primary(if (s.verified) "Mark as not verified" else "The numbers match", {
                    scope.launch {
                        runCatching {
                            beluga.call("contact.verify", JSONObject().put("contact", short).put("verified", !s.verified))
                            beluga.refresh()
                            safety = s.copy(verified = !s.verified)
                        }.onFailure { error = it.message }
                    }
                }, Modifier.fillMaxWidth())
            }
        }
    }
}

@Composable
private fun SettingsScreen(st: AppState, beluga: Beluga, back: () -> Unit) {
    val r = LocalRoles.current
    var name by remember { mutableStateOf(st.me) }
    var note by remember { mutableStateOf<String?>(null) }
    var nearby by remember { mutableStateOf<JSONObject?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) { nearby = runCatching { beluga.call("nearby.get") }.getOrNull() }
    Column(Modifier.fillMaxSize()) {
        TopBar(back = back, title = { Text("Settings", style = Type.title3, color = r.text) })
        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(Space.s4), verticalArrangement = Arrangement.spacedBy(Space.s3)) {
            Text("You", style = Type.heading, color = r.text, modifier = Modifier.semantics { heading() })
            Field(name, { name = it.take(64) }, "Your name")
            Secondary("Save name", enabled = name.trim() != st.me, onClick = {
                scope.launch {
                    note = try {
                        beluga.call("profile.set", JSONObject().put("name", name.trim()))
                        beluga.refresh()
                        "Saved. New contacts will see this name."
                    } catch (e: Exception) {
                        e.message
                    }
                }
            })
            Text(note ?: "Friends see it when they add you.", style = Type.caption, color = r.muted)
            HorizontalDivider(color = r.line)
            Text("Nearby", style = Type.heading, color = r.text, modifier = Modifier.semantics { heading() })
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Chat with contacts in Bluetooth range, with no network", style = Type.body, color = r.text, modifier = Modifier.weight(1f))
                Switch(checked = nearby?.optBoolean("on") == true, onCheckedChange = null, enabled = nearby?.optBoolean("available") == true)
            }
            Text("Not on Android yet: Android doesn't let apps share their Bluetooth address, so nearby mode needs a protocol change first.", style = Type.caption, color = r.muted)
            HorizontalDivider(color = r.line)
            Text("Your ID: ${st.short}", style = Type.caption, color = r.muted)
        }
    }
}
