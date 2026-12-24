package io.github.marinohq.beluga.ui

import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.awaitLongPressOrCancellation
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalAccessibilityManager
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.onLongClick
import androidx.compose.ui.semantics.stateDescription
import io.github.marinohq.beluga.core.InviteLinks
import io.github.marinohq.beluga.core.Link
import io.github.marinohq.beluga.core.spokenNews
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.graphics.BitmapFactory
import android.net.Uri
import android.provider.Settings
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.ContentTransform
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.core.app.NotificationManagerCompat
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.marinohq.beluga.R
import io.github.marinohq.beluga.core.Actions
import io.github.marinohq.beluga.core.AppState
import io.github.marinohq.beluga.core.BackgroundRules
import io.github.marinohq.beluga.core.Beluga
import io.github.marinohq.beluga.core.BelugaError
import io.github.marinohq.beluga.core.Contact
import io.github.marinohq.beluga.core.Message
import io.github.marinohq.beluga.core.Progress
import io.github.marinohq.beluga.core.QUICK_REACTIONS
import io.github.marinohq.beluga.core.Safety
import io.github.marinohq.beluga.core.UpdateRules
import io.github.marinohq.beluga.core.actionsFor
import io.github.marinohq.beluga.core.quoteOf
import io.github.marinohq.beluga.core.stateLabel
import java.text.DateFormat
import java.util.Date
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.json.JSONObject

@Composable
fun BelugaApp(beluga: Beluga, onboarded: Boolean, setOnboarded: () -> Unit, deepLink: String?) {
    val st by beluga.state.collectAsStateWithLifecycle()
    val openReq by beluga.openRequest.collectAsStateWithLifecycle()
    var screen: Screen by rememberSaveable(stateSaver = ScreenSaver) { mutableStateOf(if (deepLink != null) Screen.Add(deepLink) else Screen.Home) }
    var welcome by remember { mutableStateOf(!onboarded) }
    val r = LocalRoles.current
    val reduced = LocalReduceMotion.current

    LaunchedEffect(openReq, st.started, welcome, st.contacts.isEmpty()) {
        val target = openReq ?: return@LaunchedEffect
        if (st.started && !(welcome && st.contacts.isEmpty())) {
            screen = Screen.Chat(target)
            beluga.openRequestDone()
        }
    }

    val loadPicture: suspend (String) -> android.graphics.Bitmap? = remember(beluga) { { h -> beluga.picture(h) } }
    CompositionLocalProvider(LocalPictures provides loadPicture) {
        Box(Modifier.fillMaxSize().background(r.bg).safeDrawingPadding().imePadding()) {
            when {
                st.failed != null -> EmptyState(R.drawable.belu_sad, "Beluga didn't start", st.failed!!) { Primary("Try again", { beluga.start() }) }
                !st.started -> EmptyState(R.drawable.belu_searching, "Starting…", "Getting your node ready.")
                welcome && st.contacts.isEmpty() -> Welcome(beluga, st) { next ->
                    welcome = false
                    setOnboarded()
                    screen = next
                }
                else -> {
                    if (screen != Screen.Home) BackHandler { beluga.open = null; screen = Screen.Home }
                    AnimatedContent(screen, transitionSpec = { push(targetState != Screen.Home, reduced) }, label = "screen") { s ->
                        Box(Modifier.fillMaxSize().background(r.bg)) {
                            when (s) {
                                Screen.Home -> Home(st, beluga) { screen = it }
                                is Screen.Chat -> Chat(st, beluga, s.short, go = { screen = it })
                                Screen.Invite -> InviteScreen(beluga) { screen = Screen.Home }
                                is Screen.Add -> AddScreen(beluga, s.link, back = { screen = Screen.Home }) { screen = Screen.Chat(it) }
                                is Screen.Verify -> VerifyScreen(beluga, s.short) { screen = Screen.Chat(s.short) }
                                Screen.Settings -> SettingsScreen(st, beluga) { screen = Screen.Home }
                            }
                        }
                    }
                }
            }
            st.notice?.let { n -> Notice(n, Modifier.align(Alignment.BottomCenter)) { beluga.dismissNotice() } }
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
}

/** Opening a screen: it comes in from the side by a twelfth of the width, 240 ms; going back, 120 ms. */
private fun push(forward: Boolean, reduced: Boolean): ContentTransform {
    if (reduced) return EnterTransition.None togetherWith ExitTransition.None
    val ms = if (forward) Motion.SLOW else Motion.FAST
    val sign = if (forward) 1 else -1
    val enter = fadeIn(tween(ms, easing = Motion.EaseOut)) + slideInHorizontally(tween(ms, easing = Motion.EaseOut)) { sign * it / 12 }
    return ContentTransform(enter, fadeOut(tween(Motion.FAST, easing = Motion.EaseIn)), sizeTransform = null)
}

/** Something the user should know, without stopping what they are doing. Goes by itself after 8 s. */
@Composable
private fun Notice(text: String, modifier: Modifier, dismiss: () -> Unit) {
    val r = LocalRoles.current
    // Longer for whoever told the phone that they need more time to read or act.
    val patience = LocalAccessibilityManager.current?.calculateRecommendedTimeoutMillis(8000, containsText = true, containsControls = true) ?: 8000
    LaunchedEffect(text) { delay(patience); dismiss() }
    Row(
        modifier.padding(Space.s3).widthIn(max = 560.dp).fillMaxWidth().background(r.text, RoundedCornerShape(Radius.md)).padding(start = Space.s4)
            .semantics { liveRegion = LiveRegionMode.Polite },
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(text, style = Type.caption, color = r.bg, modifier = Modifier.weight(1f).padding(vertical = Space.s3))
        IconBtn("close", "Dismiss", dismiss, tint = r.bg)
    }
}

@Composable
private fun Welcome(beluga: Beluga, st: AppState, done: (Screen) -> Unit) {
    val r = LocalRoles.current
    var step by rememberSaveable { mutableIntStateOf(1) }
    var name by rememberSaveable { mutableStateOf(st.me) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(Space.s5),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(Space.s3, Alignment.CenterVertically),
    ) {
        if (step == 1) {
            Emote(R.drawable.belu_singing, 112.dp)
            // At a very large text size the display size would break words.
            Text("Welcome to Beluga", style = if (LocalDensity.current.fontScale > 1.3f) Type.title1 else Type.displayL, color = r.text, modifier = Modifier.semantics { heading() })
            Text("Chat and share files with people you know, straight from your phone to theirs. No account, no phone number, no company in the middle.", style = Type.body, color = r.muted)
            Field(name, { name = it.take(64) }, "What should your friends call you?")
            Text("Friends see this name when they add you.", style = Type.caption, color = r.muted)
            error?.let { Problem(it) }
            Buttons {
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
        Row(Modifier.fillMaxWidth().padding(horizontal = Space.s2, vertical = Space.s2), verticalAlignment = Alignment.CenterVertically) {
            if (back != null) IconBtn("back", "Back", back, tint = r.accent)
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
                    Text("Beluga", style = Type.title2, color = r.accent, modifier = Modifier.semantics { heading() })
                    Text(st.me.ifEmpty { st.short }, style = Type.caption, color = r.muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            },
            actions = { IconBtn("settings", "Settings", { go(Screen.Settings) }) },
        )
        Row(Modifier.fillMaxWidth().padding(Space.s3), horizontalArrangement = Arrangement.spacedBy(Space.s3)) {
            Secondary("Invite", { go(Screen.Invite) }, Modifier.weight(1f))
            Secondary("Add contact", { go(Screen.Add()) }, Modifier.weight(1f))
        }
        UpdateNotice(beluga)
        if (st.contacts.isEmpty() && st.pending.isEmpty()) {
            EmptyState(R.drawable.belu_sleeping, "No contacts yet", "You add people with an invite link: send yours, or use one a friend sent you.") {
                Primary("Invite a friend", { go(Screen.Invite) })
                Secondary("I have a link", { go(Screen.Add()) })
            }
        } else {
            val sorted = st.contacts.sortedWith(compareByDescending<Contact> { (st.unread[it.short] ?: 0) > 0 }.thenByDescending { it.online }.thenBy { it.display.lowercase() })
            LazyColumn(Modifier.fillMaxSize()) {
                items(sorted, key = { it.short }) { c ->
                    val n = st.unread[c.short] ?: 0
                    val desc = buildString {
                        append(c.display)
                        if (c.verified) append(", verified")
                        append(if (c.online) ", online" else ", offline")
                        if (n > 0) append(", $n unread")
                    }
                    Row(
                        Modifier.fillMaxWidth().clickable(onClickLabel = "Open the conversation", role = Role.Button) { go(Screen.Chat(c.short)) }.padding(horizontal = Space.s4, vertical = Space.s3)
                            .semantics(mergeDescendants = true) { contentDescription = desc },
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.s3),
                    ) {
                        Presence(c.short, 44.dp, online = c.online, portrait = c.portrait, picture = c.picture)
                        Text(c.display + if (c.verified) " ✓" else "", style = Type.body, color = r.text, modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (n > 0) {
                            Text("$n", style = Type.small, color = r.onAccent, modifier = Modifier.background(r.accent, RoundedCornerShape(50)).padding(horizontal = Space.s2, vertical = 2.dp))
                        }
                    }
                }
                items(st.pending, key = { "pending-" + it.short }) { p ->
                    val scope = rememberCoroutineScope()
                    Row(
                        Modifier.fillMaxWidth().padding(start = Space.s4, end = Space.s2, top = Space.s1, bottom = Space.s1),
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.s3),
                    ) {
                        Presence(p.short, 44.dp, online = false)
                        Column(Modifier.weight(1f).semantics(mergeDescendants = true) { contentDescription = "${p.display}, not reachable yet; Beluga keeps trying" }) {
                            Text(p.display, style = Type.body, color = r.muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text("Waiting for their Beluga…", style = Type.caption, color = r.muted, maxLines = 1)
                        }
                        IconBtn("close", "Stop trying to add ${p.display}", {
                            scope.launch { runCatching { beluga.cancelPending(p.short) }.onFailure { beluga.notice(it.message ?: "That didn't work.") } }
                        })
                    }
                }
            }
        }
    }
}

@Composable
private fun Chat(st: AppState, beluga: Beluga, short: String, go: (Screen) -> Unit) {
    val r = LocalRoles.current
    val contact = st.contacts.find { it.short == short }
    // The contact was removed: leave, outside composition.
    LaunchedEffect(contact == null) { if (contact == null) go(Screen.Home) }
    if (contact == null) return
    val messages = st.history[short] ?: emptyList()
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    var draft by rememberSaveable(short) { mutableStateOf(beluga.drafts[short].orEmpty()) }
    // What the composer answers or changes (message IDs), per conversation like the draft.
    var replyTo by rememberSaveable(short) { mutableStateOf("") }
    var editing by rememberSaveable(short) { mutableStateOf("") }
    // What is written stays while the user looks elsewhere, and a reply that couldn't go from a notification joins it.
    LaunchedEffect(draft, editing) { if (editing.isEmpty()) if (draft.isEmpty()) beluga.drafts.remove(short) else beluga.drafts[short] = draft }
    LifecycleResumeEffect(short) {
        if (editing.isEmpty()) beluga.drafts[short]?.let { draft = it }
        onPauseOrDispose {}
    }
    val tooOld = short in st.tooOld
    val readUpTo = st.readBy[short] ?: 0L
    var menu by remember { mutableStateOf(false) }
    var renaming by remember { mutableStateOf(false) }
    var removing by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    fun act(run: suspend () -> Unit) {
        scope.launch {
            try {
                run()
                error = null
            } catch (e: Exception) {
                error = e.message
            }
        }
    }
    val list = rememberLazyListState()
    val time = remember { DateFormat.getTimeInstance(DateFormat.SHORT) }

    val rows = remember(messages) { logRows(messages, System.currentTimeMillis()).asReversed() }
    val reduced = LocalReduceMotion.current
    var stuck by remember(short) { mutableStateOf(true) } // the newest message is in view
    var behind by remember(short) { mutableIntStateOf(0) } // messages that arrived while reading further up
    var news by remember(short) { mutableStateOf("") } // what a screen reader says about new messages
    LaunchedEffect(news) { if (news.isNotEmpty()) { delay(5000); news = "" } }
    val hasOlder = short in st.older
    var loadingOlder by remember(short) { mutableStateOf(false) }

    fun loadMore() {
        if (loadingOlder || !hasOlder) return
        loadingOlder = true
        scope.launch {
            try {
                beluga.loadOlder(short)
            } catch (e: Exception) {
                error = e.message
            } finally {
                loadingOlder = false
            }
        }
    }

    LaunchedEffect(short) {
        beluga.open = short
        runCatching { beluga.loadHistory(short) }.onFailure { error = it.message }
    }
    // Every way out of the chat closes it for the unread count.
    DisposableEffect(short) { onDispose { if (beluga.open == short) beluga.open = null } }
    val slack = with(LocalDensity.current) { 64.dp.roundToPx() }
    LaunchedEffect(list, short) {
        snapshotFlow { list.isScrollInProgress to (list.firstVisibleItemIndex == 0 && list.firstVisibleItemScrollOffset <= slack) }.collect { (moving, end) ->
            // A new row pushes the list by itself, without a scroll: that must not count as scrolling away.
            if (moving || end) stuck = end
            if (end) behind = 0
        }
    }
    LaunchedEffect(list, short, hasOlder, rows.size) {
        if (!hasOlder || rows.isEmpty()) return@LaunchedEffect
        snapshotFlow { list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: -1 }.collect { last ->
            if (last >= rows.size - 5) loadMore()
        }
    }
    val newest = messages.lastOrNull()
    var seen by remember(short) { mutableStateOf<Set<String>?>(null) }
    LaunchedEffect(newest?.id, messages.size) {
        beluga.markRead(short)
        val before = seen
        if (messages.isNotEmpty()) seen = messages.mapTo(HashSet()) { it.id }
        if (newest == null || before == null || newest.id in before) return@LaunchedEffect
        if (stuck || newest.outgoing) {
            val said = spokenNews(messages.filter { it.id !in before && !it.outgoing }, contact.display)
            if (said.isNotEmpty()) news = if (said == news) "$said " else said // the same words again are news, too
            stuck = true
            behind = 0
            list.scrollToItem(0)
        } else {
            behind += messages.count { it.id !in before && !it.outgoing }
        }
    }
    // The copy (and photo re-encode) and the transfer run in the app's scope, off the main thread (Beluga.sendFile).
    val pick = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri: Uri? ->
        if (uri != null) beluga.sendFile(short, uri)
    }
    var viewing by remember { mutableStateOf<Message?>(null) }
    var link by remember { mutableStateOf<Link?>(null) }

    Column(Modifier.fillMaxSize()) {
        // Nothing to see: new messages, for screen readers. Always there, because only a change is announced.
        // One dp, because screen readers don't get what has no size.
        Box(Modifier.fillMaxWidth().height(1.dp).background(r.panel).semantics { liveRegion = LiveRegionMode.Polite; if (news.isNotEmpty()) contentDescription = news })
        TopBar(
            back = { go(Screen.Home) },
            title = {
                Column {
                    // A contact's name is text someone typed: the sans-serif "name" role, never Belu Hand.
                    Text(contact.display, style = Type.name, color = r.text, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.semantics { heading() })
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.s1)) {
                        Presence(contact.short, 24.dp, online = contact.online, portrait = contact.portrait, picture = contact.picture)
                        Text(if (contact.online) "Online" else "Offline · messages will wait", style = Type.caption, color = r.muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            },
            actions = {
                Box {
                    IconBtn("more", "More", { menu = true })
                    DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                        DropdownMenuItem(text = { Text(if (contact.verified) "✓ Verified" else "Verify") }, onClick = { menu = false; go(Screen.Verify(short)) })
                        DropdownMenuItem(text = { Text("Rename") }, onClick = { menu = false; renaming = true })
                        DropdownMenuItem(text = { Text("Remove") }, onClick = { menu = false; removing = true })
                    }
                }
            },
        )
        error?.let {
            Row(Modifier.fillMaxWidth().background(r.warnBg).padding(start = Space.s3).semantics { liveRegion = LiveRegionMode.Polite }, verticalAlignment = Alignment.CenterVertically) {
                Text(it, style = Type.caption, color = r.warn, modifier = Modifier.weight(1f).padding(vertical = Space.s3))
                IconBtn("close", "Dismiss", { error = null }, tint = r.warn)
            }
        }
        if (messages.isEmpty()) {
            Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                EmptyState(
                    R.drawable.belu_singing, "No messages yet",
                    "Say hello to ${contact.display}." + if (contact.online) "" else " Messages wait on your phone until ${contact.display} is online.",
                )
            }
        } else {
            val wall = rememberWallpaper(Look.current.wallpaper)
            BoxWithConstraints(Modifier.weight(1f).fillMaxWidth().then(if (wall != null) Modifier.background(wall) else Modifier)) {
                val widest = minOf(maxWidth * 0.8f, 560.dp)
                LazyColumn(Modifier.fillMaxSize().padding(horizontal = Space.s3), state = list, reverseLayout = true, contentPadding = PaddingValues(vertical = Space.s3)) {
                    items(rows, key = { it.key }, contentType = { it is LogRow.Day }) { row ->
                        // Only rows that join a list already on screen fade in; history doesn't.
                        val arrive = if (reduced) Modifier else Modifier.animateItem(fadeInSpec = tween(Motion.BASE), placementSpec = tween(Motion.BASE, easing = Motion.EaseOut), fadeOutSpec = null)
                        when (row) {
                            is LogRow.Day -> DayChip(row.label, arrive)
                            is LogRow.Item -> {
                                val m = row.m
                                Bubble(
                                    row, contact, time, widest, arrive, progress = m.file?.let { st.progress[it.transfer] },
                                    onView = { viewing = m },
                                    onOpen = { m.file?.let { f -> openFile(context, f)?.let { e -> beluga.notice(e) } } },
                                    onRetry = { beluga.retryFile(short, m.id) },
                                    onLink = { link = it },
                                    quote = if (m.deleted) null else quoteOf(messages, m.replyTo),
                                    readUpTo = readUpTo,
                                    actions = actionsFor(m, tooOld),
                                    onReply = { editing = ""; replyTo = m.id },
                                    onReact = { emoji -> act { beluga.react(short, m.id, if (emoji == m.mine) "" else emoji) } },
                                    onEdit = { replyTo = ""; editing = m.id; draft = m.text },
                                    onDelete = { both -> act { if (both) beluga.deleteForBoth(short, m.id) else beluga.deleteMessage(short, m.id) } },
                                )
                            }
                        }
                    }
                    if (hasOlder) {
                        item(key = "older") {
                            Box(Modifier.fillMaxWidth().padding(vertical = Space.s2), contentAlignment = Alignment.Center) {
                                Secondary(if (loadingOlder) "Loading older messages…" else "Show older messages", { loadMore() }, enabled = !loadingOlder)
                            }
                        }
                    }
                }
                if (behind > 0) {
                    Row(
                        Modifier.align(Alignment.BottomCenter).padding(bottom = Space.s3).heightIn(min = 48.dp).clip(RoundedCornerShape(Radius.pill)).background(r.accent)
                            .clickable(role = Role.Button) { scope.launch { if (reduced) list.scrollToItem(0) else list.animateScrollToItem(0) } }
                            .padding(horizontal = Space.s4).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.s1),
                    ) {
                        Text(if (behind == 1) "1 new message" else "$behind new messages", style = Type.label, color = r.onAccent)
                        Glyph("down", null, r.onAccent, 18.dp)
                    }
                }
            }
        }
        HorizontalDivider(color = r.line)
        if (tooOld) {
            Text(
                "${contact.display}'s Beluga is older: messages arrive, but reactions, edits and deletes reach them only after an update.",
                style = Type.caption, color = r.muted, modifier = Modifier.fillMaxWidth().background(r.panel).padding(horizontal = Space.s3, vertical = Space.s2),
            )
        }
        val quoting = quoteOf(messages, replyTo)
        if (editing.isNotEmpty() || quoting != null) {
            Row(Modifier.fillMaxWidth().background(r.panel).padding(start = Space.s3), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(
                        if (editing.isNotEmpty()) "Editing" else "Replying to ${if (quoting?.first == true) "yourself" else contact.display}",
                        style = Type.label, color = r.text,
                    )
                    if (editing.isEmpty() && quoting != null) Text(quoting.second, style = Type.small, color = r.muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                IconBtn("close", "Cancel", {
                    if (editing.isNotEmpty()) draft = ""
                    replyTo = ""
                    editing = ""
                })
            }
        }
        Row(Modifier.fillMaxWidth().background(r.panel).padding(Space.s2), verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(Space.s1)) {
            IconBtn("attach", "Send a file to ${contact.display}", { pick.launch("*/*") })
            Box(Modifier.weight(1f)) { Composer(draft, { draft = it }, "Message to ${contact.display}", if (editing.isNotEmpty()) "Edit your message" else "Write a message") }
            SendSlot(ready = draft.isNotBlank()) {
                val text = draft.trim()
                val target = editing
                val answer = replyTo
                scope.launch {
                    try {
                        if (target.isNotEmpty()) beluga.edit(short, target, text) else beluga.send(short, text, answer)
                        if (draft.trim() == text) {
                            draft = ""
                            replyTo = ""
                            editing = ""
                        }
                        error = null
                    } catch (e: Exception) {
                        error = e.message
                    }
                }
            }
        }
    }

    link?.let { l -> LinkDialog(l, tell = { beluga.notice(it) }) { link = null } }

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
                    err?.let { Problem(it) }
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

/**
 * A long press anywhere on a message, its links and pictures included, opens its menu; so do Enter and the menu key
 * when the keyboard is on it, which a frame shows. A tap does nothing here and stays with what is in the message.
 */
@Composable
private fun Modifier.opensMenu(open: () -> Unit): Modifier {
    val haptics = LocalHapticFeedback.current
    val run by rememberUpdatedState(open)
    var focused by remember { mutableStateOf(false) }
    val frame = if (focused) Modifier.border(2.dp, LocalRoles.current.focus, RoundedCornerShape(Radius.sm)) else Modifier
    return this
        .pointerInput(Unit) {
            awaitEachGesture {
                val down = awaitFirstDown(requireUnconsumed = false)
                if (awaitLongPressOrCancellation(down.id) == null) return@awaitEachGesture
                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                run()
                do { // letting go isn't a tap on the link or picture under the finger
                    val e = awaitPointerEvent(PointerEventPass.Initial)
                    e.changes.forEach { it.consume() }
                } while (e.changes.any { it.pressed })
            }
        }
        .onKeyEvent { e ->
            val opens = focused && e.type == KeyEventType.KeyUp && e.key in menuKeys
            if (opens) run()
            opens
        }
        .onFocusChanged { focused = it.isFocused }
        .then(frame)
        .focusable()
}

private val menuKeys = setOf(Key.Enter, Key.NumPadEnter, Key.DirectionCenter, Key.Spacebar, Key.Menu)

/** One fixed 48 dp slot: quiet while the field is empty, filled when there is something to send (the mic's place later). */
@Composable
private fun SendSlot(ready: Boolean, send: () -> Unit) {
    val r = LocalRoles.current
    val scale by animateFloatAsState(if (ready) 1f else 0.86f, if (LocalReduceMotion.current) snap() else tween(Motion.FAST, easing = Motion.EaseOut), label = "send")
    Box(
        Modifier.size(48.dp).graphicsLayer { scaleX = scale; scaleY = scale }.clip(CircleShape).background(if (ready) r.accent else r.hover)
            .clickable(enabled = ready, role = Role.Button, onClick = send),
        contentAlignment = Alignment.Center,
    ) { Glyph("send", "Send", if (ready) r.onAccent else r.muted) }
}

/** How high the app's window is, on a split screen too. */
@Composable
private fun windowHeight(): Dp = with(LocalDensity.current) { LocalWindowInfo.current.containerSize.height.toDp() }

/** The message field: grows with its text up to six lines, three where there is little room. */
@Composable
private fun Composer(value: String, onChange: (String) -> Unit, label: String, hint: String = "Write a message") {
    val r = LocalRoles.current
    // On its side, or with very large text, six lines and the keyboard would leave nothing of the conversation.
    val lines = if (windowHeight() < 480.dp || LocalDensity.current.fontScale > 1.5f) 3 else 6
    BasicTextField(
        value = value, onValueChange = onChange, maxLines = lines, textStyle = Type.body.copy(color = r.text), cursorBrush = SolidColor(r.accent),
        keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
        modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).background(r.bg, RoundedCornerShape(Radius.lg)).border(1.dp, r.muted, RoundedCornerShape(Radius.lg))
            .padding(horizontal = Space.s3, vertical = Space.s3).semantics { contentDescription = label },
        decorationBox = { field ->
            if (value.isEmpty()) Text(hint, style = Type.body, color = r.muted, modifier = Modifier.clearAndSetSemantics {})
            field()
        },
    )
}

@Composable
private fun DayChip(label: String, modifier: Modifier) {
    val r = LocalRoles.current
    Box(modifier.fillMaxWidth().padding(top = Space.s4, bottom = Space.s1), contentAlignment = Alignment.Center) {
        Text(
            label, style = Type.small, color = r.muted,
            modifier = Modifier.background(r.panel, RoundedCornerShape(Radius.pill)).border(1.dp, r.line, RoundedCornerShape(Radius.pill)).padding(horizontal = Space.s3, vertical = 2.dp).semantics { heading() },
        )
    }
}

@Composable
private fun Bubble(
    row: LogRow.Item, contact: Contact, time: DateFormat, widest: Dp, modifier: Modifier, progress: Progress? = null,
    onView: () -> Unit = {}, onOpen: () -> Unit = {}, onRetry: () -> Unit = {}, onLink: (Link) -> Unit = {},
    quote: Pair<Boolean, String>? = null, readUpTo: Long = 0, actions: Actions = Actions(false, false, false, false),
    onReply: () -> Unit = {}, onReact: (String) -> Unit = {}, onEdit: () -> Unit = {}, onDelete: (Boolean) -> Unit = {},
) {
    val r = LocalRoles.current
    val m = row.m
    var menu by remember { mutableStateOf(false) }
    val gap = when {
        row.cont -> 3.dp
        Look.current.compact -> Space.s1
        else -> Space.s3
    }
    Column(
        modifier.fillMaxWidth().padding(top = gap)
            // A long press opens the message's menu, and so does Enter on a keyboard; screen readers get it as an
            // action, and hear who wrote.
            .opensMenu { menu = true }
            .semantics(mergeDescendants = true) {
                stateDescription = if (m.outgoing) "You" else contact.display
                onLongClick("Message actions") { menu = true; true }
                customActions = listOf(CustomAccessibilityAction("Message actions") { menu = true; true })
            },
        horizontalAlignment = if (m.outgoing) Alignment.End else Alignment.Start,
    ) {
        if (quote != null) {
            Column(
                Modifier.widthIn(max = widest).padding(bottom = 2.dp).background(r.panel, RoundedCornerShape(Radius.sm)).border(1.dp, r.line, RoundedCornerShape(Radius.sm))
                    .padding(horizontal = Space.s2, vertical = 2.dp),
            ) {
                Text(if (quote.first) "You" else contact.display, style = Type.small, color = r.accent, maxLines = 1)
                Text(quote.second, style = Type.small, color = r.muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        val f = m.file
        Box {
            when {
                m.deleted -> Text(
                    "Message deleted", style = Type.body.copy(fontStyle = FontStyle.Italic), color = r.muted,
                    modifier = Modifier.border(1.dp, r.line, bubbleShape(m.outgoing, row.last)).padding(horizontal = Space.s3, vertical = Space.s2),
                )
                m.sticker -> TextBubble("Sticker", m.outgoing, Modifier.widthIn(max = widest), tail = row.last)
                f != null -> FileBubbleContent(m, f, progress, onView, onOpen)
                else -> TextBubble(m.text, m.outgoing, Modifier.widthIn(max = widest), tail = row.last, onLink = onLink)
            }
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                if (actions.react) {
                    // Two rows: six full-size buttons are wider than a menu gets.
                    FlowRow(Modifier.padding(horizontal = Space.s2), maxItemsInEachRow = 3) {
                        QUICK_REACTIONS.forEach { e ->
                            TextButton(onClick = { menu = false; onReact(e) }, modifier = Modifier.semantics { contentDescription = if (e == m.mine) "Take off $e" else "React $e" }) {
                                Text(e, style = Type.title3, color = if (e == m.mine) r.accent else r.text)
                            }
                        }
                    }
                }
                if (actions.reply) DropdownMenuItem(text = { Text("Reply") }, onClick = { menu = false; onReply() })
                if (actions.edit) DropdownMenuItem(text = { Text("Edit") }, onClick = { menu = false; onEdit() })
                if (actions.deleteBoth) DropdownMenuItem(text = { Text("Delete for both", color = r.warn) }, onClick = { menu = false; onDelete(true) })
                DropdownMenuItem(text = { Text("Delete on this phone", color = r.warn) }, onClick = { menu = false; onDelete(false) })
            }
        }
        if (m.mine.isNotEmpty() || m.theirs.isNotEmpty()) {
            val said = listOfNotNull(m.theirs.ifEmpty { null }?.let { "${contact.display} $it" }, m.mine.ifEmpty { null }?.let { "you $it" })
            Text(
                m.theirs + m.mine, style = Type.body,
                modifier = Modifier.padding(top = 2.dp).background(r.panel, RoundedCornerShape(Radius.pill)).border(1.dp, r.line, RoundedCornerShape(Radius.pill))
                    .padding(horizontal = Space.s2).clearAndSetSemantics { contentDescription = "Reactions: " + said.joinToString(", ") },
            )
        }
        if (!row.meta && !m.edited) return@Column
        // No text sits on a wallpaper: the time line gets a plate.
        val plate = if (Look.current.wallpaper == "none") Modifier else Modifier.padding(top = 2.dp).background(r.bg, RoundedCornerShape(Radius.pill)).padding(horizontal = Space.s2)
        Row(plate, verticalAlignment = Alignment.CenterVertically) {
            val label = if (progress != null && m.outgoing) "Sending · ${size(progress.done)} of ${size(progress.total)}" else stateLabel(m, contact.display, readUpTo, contact.online)
            val edited = if (m.edited && !m.deleted) " · edited" else ""
            Text(time.format(Date(m.sentAtMs)) + edited + (if (label.isEmpty()) "" else " · $label"), style = Type.small, color = if (m.state == "failed") r.warn else r.muted, modifier = Modifier.weight(1f, fill = false).padding(top = 2.dp))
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
    var uri by rememberSaveable { mutableStateOf<String?>(null) } // turning the phone makes no second invite
    var qr by remember { mutableStateOf<androidx.compose.ui.graphics.ImageBitmap?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var copied by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        try {
            val u = uri ?: beluga.call("invite.create", JSONObject().put("ttl_s", 86400).put("max_hints", 4)).getString("uri")
            uri = u
            val png = beluga.QR(u)
            qr = BitmapFactory.decodeByteArray(png, 0, png.size).asImageBitmap()
        } catch (e: Exception) {
            error = e.message
        }
    }
    Column(Modifier.fillMaxSize()) {
        TopBar(back = back, title = { Text("Invite a friend", style = Type.title3, color = r.text, modifier = Modifier.semantics { heading() }) })
        Page(Alignment.CenterHorizontally) {
            when {
                error != null -> Problem(error!!, style = Type.body)
                uri == null -> Text("Making an invite…", style = Type.body, color = r.muted)
                else -> {
                    Text("Let one person scan this code, or send them the link. It works once, for a day.", style = Type.body, color = r.text)
                    qr?.let {
                        Image(it, contentDescription = "QR code of the invite link", filterQuality = FilterQuality.None,
                            modifier = Modifier.size(260.dp).background(androidx.compose.ui.graphics.Color.White, RoundedCornerShape(Radius.sm)))
                    }
                    val share = { text: String ->
                        val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text)
                        context.startActivity(Intent.createChooser(send, "Send your Beluga invite"))
                    }
                    Primary("Share link", { share(uri!!) }, Modifier.fillMaxWidth())
                    Secondary(if (copied) "Copied" else "Copy link", {
                        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                        cm.setPrimaryClip(ClipData.newPlainText("Beluga invite", uri))
                        copied = true
                    }, Modifier.fillMaxWidth().semantics { liveRegion = LiveRegionMode.Polite })
                    Text("Send it in a way only your friend sees. Anyone holding the link can add you until it is used.", style = Type.caption, color = r.muted)
                    Text("Your friend doesn't have Beluga yet? This one opens a web page that helps them install it.", style = Type.caption, color = r.text)
                    Secondary("Share as a web address", { share(InviteLinks.web(uri!!)) }, Modifier.fillMaxWidth())
                }
            }
        }
    }
}

@Composable
private fun AddScreen(beluga: Beluga, link: String, back: () -> Unit, added: (String) -> Unit) {
    val r = LocalRoles.current
    var uri by rememberSaveable { mutableStateOf(link) }
    var name by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var waiting by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    Column(Modifier.fillMaxSize()) {
        TopBar(back = back, title = { Text("Add a friend", style = Type.title3, color = r.text, modifier = Modifier.semantics { heading() }) })
        Page {
            Field(uri, { uri = it.trim() }, "Invite link from your friend", singleLine = false, minLines = 3, enabled = !busy && !waiting)
            Field(name, { name = it.take(64) }, "Name for them (optional)", enabled = !busy && !waiting)
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.s3)) {
                when {
                    busy -> {
                        Emote(R.drawable.belu_searching, 40.dp)
                        Text("Looking for your friend. This can take a minute when they're on another network.", style = Type.caption, color = r.text, modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite })
                    }
                    waiting -> {
                        Emote(R.drawable.belu_searching, 40.dp)
                        Text(
                            "Your friend's Beluga didn't answer yet. Beluga keeps trying until the invite expires, and they show up in your list when it works.",
                            style = Type.caption, color = r.text, modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                        )
                    }
                    error != null -> {
                        Emote(R.drawable.belu_sad, 40.dp)
                        Problem(error!!)
                    }
                }
            }
            if (waiting) {
                Primary("OK", modifier = Modifier.fillMaxWidth(), onClick = back)
            } else Primary(if (busy) "Adding…" else "Add", enabled = !busy && InviteLinks.looksRight(uri), modifier = Modifier.fillMaxWidth(), onClick = {
                busy = true
                error = null
                scope.launch {
                    try {
                        val p = JSONObject().put("uri", uri)
                        if (name.isNotBlank()) p.put("name", name.trim())
                        val c = beluga.call("contact.add", p)
                        beluga.refresh()
                        added(c.getString("short"))
                    } catch (e: BelugaError) {
                        if (e.code == BelugaError.WAITING) waiting = true else error = e.message
                    } catch (e: Exception) {
                        error = e.message
                    } finally {
                        busy = false
                    }
                }
            })
            if (uri.isNotEmpty() && !InviteLinks.looksRight(uri)) {
                Problem("That doesn't look like a Beluga invite link (it starts with beluga://invite/).")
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
        TopBar(back = back, title = { Text("Verify contact", style = Type.title3, color = r.text, modifier = Modifier.semantics { heading() }) })
        Page {
            error?.let { Problem(it, style = Type.body) }
            safety?.let { s ->
                Text("Compare these numbers with ${s.name.ifEmpty { "your contact" }}, in person or on a call. If they match, nobody is in the middle.", style = Type.body, color = r.text)
                Column(Modifier.fillMaxWidth().background(r.panel, RoundedCornerShape(Radius.md)).padding(Space.s3).semantics(mergeDescendants = true) { contentDescription = "Safety number: " + s.groups.joinToString(", ") }) {
                    // Four groups a line, fewer where the text is large; a group is never broken.
                    FlowRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly, maxItemsInEachRow = 4) {
                        s.groups.forEach { Text(it, style = Type.code, color = r.text, softWrap = false, modifier = Modifier.padding(horizontal = Space.s1)) }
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
    var name by rememberSaveable { mutableStateOf(st.me) }
    var note by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    Column(Modifier.fillMaxSize()) {
        TopBar(back = back, title = { Text("Settings", style = Type.title3, color = r.text, modifier = Modifier.semantics { heading() }) })
        Page {
            Text("You", style = Type.heading, color = r.text, modifier = Modifier.semantics { heading() })
            Field(name, { name = it.take(64) }, "Your name")
            Secondary("Save name", enabled = name.trim() != st.me, onClick = {
                scope.launch {
                    note = try {
                        beluga.call("profile.set", JSONObject().put("name", name.trim()))
                        beluga.refresh()
                        "Saved. Your contacts will see it the next time they're connected."
                    } catch (e: Exception) {
                        e.message
                    }
                }
            })
            Text(note ?: "Your contacts see it. A contact who renamed you keeps their name for you.", style = Type.caption, color = r.muted, modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite })
            FacePicker(st, beluga)
            HorizontalDivider(color = r.line)
            AppearanceSettings()
            HorizontalDivider(color = r.line)
            val bg by beluga.background.prefs.collectAsStateWithLifecycle()
            Text("Background & notifications", style = Type.heading, color = r.text, modifier = Modifier.semantics { heading() })
            Toggle("Keep running in the background", bg.keepRunning) { beluga.setBackground(bg.copy(keepRunning = it)) }
            Text("Messages and files arrive while Beluga is closed.", style = Type.caption, color = r.muted)
            Toggle("Start when phone turns on", bg.startAtBoot && bg.keepRunning, enabled = bg.keepRunning) { beluga.setBackground(bg.copy(startAtBoot = it)) }
            Toggle("Notifications", bg.notify) { beluga.setBackground(bg.copy(notify = it)) }
            Text("They say who wrote, never what. To hide names on the lock screen, hide sensitive notifications in your phone's settings.", style = Type.caption, color = r.muted)
            val context = LocalContext.current
            var allowed by remember { mutableStateOf(true) }
            LifecycleResumeEffect(Unit) { // also when coming back from the phone's settings
                allowed = NotificationManagerCompat.from(context).areNotificationsEnabled()
                onPauseOrDispose { }
            }
            if (BackgroundRules.notificationsBlocked(bg, allowed)) {
                Problem("Your phone doesn't let Beluga show notifications.")
                Secondary("Open phone settings", {
                    runCatching {
                        context.startActivity(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName))
                    }
                })
            }
            HorizontalDivider(color = r.line)
            var receipts by remember { mutableStateOf<Boolean?>(null) }
            LaunchedEffect(Unit) { receipts = runCatching { beluga.receipts() }.getOrNull() }
            Toggle("Read receipts", receipts == true, enabled = receipts != null) { on ->
                scope.launch { receipts = runCatching { beluga.setReceipts(on) }.getOrDefault(receipts) }
            }
            Text("Off: nobody learns when you read their messages, and you don't see when they read yours. They work only between two people who both turn them on.", style = Type.caption, color = r.muted)
            val up by beluga.updates.prefs.collectAsStateWithLifecycle()
            Toggle("Tell me when a new Beluga is out", !up.off) { on ->
                beluga.updates.set(up.copy(off = !on))
                if (on) scope.launch { beluga.checkUpdate() }
            }
            Text("Once a day Beluga asks GitHub for its newest version, through Tor when it can, and sends nothing about you. Nothing is installed without you.", style = Type.caption, color = r.muted)
            HorizontalDivider(color = r.line)
            Text("Nearby", style = Type.heading, color = r.text, modifier = Modifier.semantics { heading() })
            Text("Nearby (Bluetooth) is coming to Android later: Android doesn't let apps share their Bluetooth address, so it needs a protocol change first.", style = Type.caption, color = r.muted)
            HorizontalDivider(color = r.line)
            Text("Your ID: ${st.short}", style = Type.caption, color = r.muted)
        }
    }
}

/** "A newer Beluga is out": what changed, and the APK for this phone. Android installs it only over the same signer. */
@Composable
private fun UpdateNotice(beluga: Beluga) {
    val r = LocalRoles.current
    val u by beluga.update.collectAsStateWithLifecycle()
    val prefs by beluga.updates.prefs.collectAsStateWithLifecycle()
    val info = u ?: return
    if (!UpdateRules.show(info, prefs)) return
    val context = LocalContext.current
    var open by remember { mutableStateOf(false) }
    val lines = remember(info.notes) { UpdateRules.noteLines(info.notes) }
    Column(
        Modifier.fillMaxWidth().padding(horizontal = Space.s3).background(r.panel, RoundedCornerShape(12.dp)).padding(Space.s3)
            .semantics { liveRegion = LiveRegionMode.Polite },
        verticalArrangement = Arrangement.spacedBy(Space.s2),
    ) {
        Text("Beluga ${info.latest} is out", style = Type.heading, color = r.text)
        Text("You have ${info.current}.", style = Type.caption, color = r.muted)
        if (open) {
            Column(Modifier.heightIn(max = minOf(240.dp, windowHeight() / 4)).verticalScroll(rememberScrollState())) {
                lines.forEach { Text(it, style = Type.small, color = r.text) }
            }
        }
        Buttons {
            Primary("Get it", {
                val url = UpdateRules.apkUrl(info, android.os.Build.SUPPORTED_ABIS.toList())
                runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, android.net.Uri.parse(url))) }
            })
            if (lines.isNotEmpty()) Secondary(if (open) "Hide" else "What's new", { open = !open })
            Secondary("Not now", { beluga.updates.set(prefs.copy(dismissed = info.latest)) })
        }
    }
}
