package io.github.marinohq.beluga.core

import android.content.Context
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.wifi.WifiManager
import android.util.Log
import io.github.marinohq.beluga.core.mobile.Listener
import io.github.marinohq.beluga.core.mobile.Mobile
import io.github.marinohq.beluga.core.mobile.Node
import io.github.marinohq.beluga.service.NodeService
import io.github.marinohq.beluga.service.Notifications
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONArray
import org.json.JSONObject
import java.io.File

/** How long a notification's button waits for the node: the system gives a receiver about ten seconds. */
private const val NOTICE_WAIT_MS = 7000L

/** Everything the screens show. One immutable value, replaced on every change. */
data class AppState(
    val started: Boolean = false,
    val failed: String? = null,
    val me: String = "",
    val short: String = "",
    val portrait: String = "", // this user's chosen Balu, or ""
    val picture: String = "", // the hash of this user's own picture, or ""
    val contacts: List<Contact> = emptyList(),
    val pending: List<Pending> = emptyList(), // invites the node keeps trying (contact.pending)
    val history: Map<String, List<Message>> = emptyMap(),
    val older: Set<String> = emptySet(), // conversations with messages before the loaded ones (Beluga.loadOlder)
    val unread: Map<String, Int> = emptyMap(),
    val offers: List<Offer> = emptyList(),
    val progress: Map<String, Progress> = emptyMap(), // running transfers, by transfer ID
    val notice: String? = null,
    val readBy: Map<String, Long> = emptyMap(), // how far each contact read (read receipts, both sides on)
    val tooOld: Set<String> = emptySet(), // contacts whose Beluga can't take reactions, edits and deletes
)

/**
 * The node inside the app and the state built from its events. There is one, in the app's process; NodeService keeps the
 * process running while the window is closed.
 */
class Beluga(private val context: Context) {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    @Volatile private var node: Node? = null
    private val starting = java.util.concurrent.atomic.AtomicBoolean(false)
    private var multicast: WifiManager.MulticastLock? = null
    private val _state = MutableStateFlow(AppState())
    val state: StateFlow<AppState> = _state.asStateFlow()

    /** The user's choices about running in the background; change them with [setBackground]. */
    val background = Background(context)

    /** The user's choices about update notices; [update] is what the last check found. */
    val updates = Updates(context)
    private val _update = MutableStateFlow<UpdateInfo?>(null)
    val update: StateFlow<UpdateInfo?> = _update.asStateFlow()
    private val notifications = Notifications(context)

    /** Which conversation is open: while the app is on screen, its messages count as read. */
    @Volatile var open: String? = null

    /** Whether the app's window is on screen (BelugaApp tells). */
    @Volatile private var visible = false

    private val _openRequest = MutableStateFlow<String?>(null)

    /** The conversation a tapped notification asks for; the screens open it and call [openRequestDone]. */
    val openRequest: StateFlow<String?> = combine(_openRequest, _state) { short, s -> // once the contacts are loaded
        NoticeRules.openRequest(short, s.contacts.mapTo(HashSet()) { it.short })
    }.stateIn(scope, SharingStarted.Eagerly, null)

    /** Received files, in the app's own storage: before Android 11 other apps can read the external one. */
    val downloads: File get() = File(context.filesDir, "received")

    /** What is written and not sent yet, by contact. In memory only: a draft is as private as a message. */
    val drafts = java.util.concurrent.ConcurrentHashMap<String, String>()

    fun start() {
        if (!starting.compareAndSet(false, true)) return // one node, however often the app and the service ask
        _state.update { it.copy(failed = null) } // another try
        scope.launch(Dispatchers.IO) {
            try {
                val dir = File(context.filesDir, "node").apply { mkdirs() }
                downloads.mkdirs()
                Media.sweepHalfCopies(context)
                // Tor for the onion route, installed runnable with the app's libraries (release builds only).
                val tor = File(context.applicationInfo.nativeLibraryDir, "libTor.so").takeIf { it.isFile }?.path ?: ""
                // The core carries no version of its own; update.check compares this one with the latest release.
                runCatching { context.packageManager.getPackageInfo(context.packageName, 0).versionName }.getOrNull()?.let { Mobile.setVersion(it) }
                val n = Mobile.start(dir.path, downloads.path, Passphrase.get(context), tor)
                node = n
                val wifi = context.applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
                multicast = wifi.createMulticastLock("beluga-lan").apply { setReferenceCounted(false); if (visible) acquire() }
                n.setListener(object : Listener {
                    override fun onEvent(event: String) = onEvent(JSONObject(event))
                })
                watchAddresses(n)
                refresh()
                _state.update { it.copy(started = true, failed = null) }
                scope.launch { // at start, then once a day while the node runs
                    while (true) {
                        checkUpdate()
                        delay(UpdateRules.DAY_MS)
                    }
                }
            } catch (e: Exception) {
                starting.set(node != null) // the next opening tries again
                Log.w("Beluga", "node did not start", e)
                _state.update { it.copy(failed = e.message ?: "the node did not start") }
            }
        }
    }

    /**
     * Tells the node the phone's addresses whenever the default network changes. libp2p can't list them on Android 11+
     * (netlink is refused), so without this an invite holds only loopback and the onion address: no LAN, no IPv6.
     */
    private fun watchAddresses(n: Node) {
        val cm = context.getSystemService(ConnectivityManager::class.java) ?: return
        fun tell(lp: LinkProperties?) = runCatching {
            n.setLocalAddrs(lp?.linkAddresses.orEmpty().mapNotNull { it.address?.hostAddress }.joinToString("\n"))
        }
        tell(cm.getLinkProperties(cm.activeNetwork))
        runCatching {
            cm.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
                override fun onLinkPropertiesChanged(network: Network, lp: LinkProperties) { tell(lp) }
                override fun onLost(network: Network) { tell(null) }
            })
        }.onFailure { Log.w("Beluga", "network changes not watched", it) }
    }

    /** One local-API call on a background thread. */
    suspend fun call(method: String, params: JSONObject? = null): JSONObject = withContext(Dispatchers.IO) {
        val n = node ?: throw BelugaError("Beluga is still starting")
        val out = try {
            n.call(method, params?.toString() ?: "")
        } catch (e: Exception) {
            throw BelugaError.parse(e.message)
        }
        if (out.startsWith("[")) JSONObject().put("list", JSONArray(out)) else JSONObject(out)
    }

    suspend fun refresh() {
        val info = call("node.info")
        val list = call("contact.list").getJSONArray("contacts")
        val contacts = (0 until list.length()).map { i -> Contact.from(list.getJSONObject(i)) }
        val pending = Pending.list(call("contact.pending").optJSONArray("pending"))
        _state.update {
            it.copy(
                unread = contacts.filter { c -> c.unread > 0 }.associate { c -> c.short to c.unread },
                me = clean(info.optString("name")),
                short = info.optString("short"),
                portrait = info.optString("portrait").take(18),
                picture = Portraits.pictureHash(info.optString("picture")),
                contacts = contacts,
                pending = pending,
            )
        }
    }

    /** Stops trying the invite from this inviter. */
    suspend fun cancelPending(short: String) {
        val left = call("contact.cancel", JSONObject().put("contact", short)).optJSONArray("pending")
        _state.update { it.copy(pending = Pending.list(left)) }
    }

    suspend fun loadHistory(short: String) {
        val (list, more) = page(short, null)
        _state.update {
            it.copy(history = it.history + (short to list), older = if (more) it.older + short else it.older - short, unread = it.unread - short)
        }
    }

    /** Loads the page before the oldest message on screen (AppState.older says whether there is one). */
    suspend fun loadOlder(short: String) {
        val first = _state.value.history[short]?.firstOrNull() ?: return
        val (list, more) = page(short, first.id)
        _state.update { s ->
            val joined = withOlder(s.history[short] ?: emptyList(), first.id, list) ?: return@update s
            s.copy(history = s.history + (short to joined), older = if (more) s.older + short else s.older - short)
        }
    }

    /** One page of a conversation, oldest first, and whether there are older ones (chat.history). */
    private suspend fun page(short: String, before: String?): Pair<List<Message>, Boolean> {
        val p = JSONObject().put("contact", short)
        if (before != null) p.put("before", before)
        val r = call("chat.history", p)
        val ms = r.getJSONArray("messages")
        return (0 until ms.length()).map { Message.from(ms.getJSONObject(it)) } to r.optBoolean("more")
    }

    /** Sends a text; [replyTo] is the ID of the message it answers, or "". */
    suspend fun send(short: String, text: String, replyTo: String = ""): Message {
        val p = JSONObject().put("contact", short).put("text", text)
        if (replyTo.isNotEmpty()) p.put("reply_to", replyTo)
        return Message.from(call("chat.send", p)).also { upsert(it) }
    }

    /** Puts the user's reaction on a message, or takes it off with "". */
    suspend fun react(short: String, id: String, emoji: String) =
        upsert(Message.from(call("chat.react", JSONObject().put("contact", short).put("id", id).put("emoji", emoji))))

    /** Replaces the text of one of the user's own messages, here and at the contact's. */
    suspend fun edit(short: String, id: String, text: String) =
        upsert(Message.from(call("chat.edit", JSONObject().put("contact", short).put("id", id).put("text", text))))

    /** Deletes one of the user's own messages here and asks the contact's phone or computer to do the same. */
    suspend fun deleteForBoth(short: String, id: String) =
        upsert(Message.from(call("chat.delete", JSONObject().put("contact", short).put("id", id).put("for", "both"))))

    /** Read receipts: off by default, and they work only when both sides turn them on. */
    /** Asks whether a newer Beluga is out, unless notices are off. A failed check (offline) says nothing. */
    suspend fun checkUpdate() {
        if (updates.prefs.value.off) return
        runCatching { call("update.check") }.onSuccess { _update.value = UpdateInfo.from(it) }
    }

    suspend fun receipts(): Boolean = call("receipts.get").optBoolean("on")

    suspend fun setReceipts(on: Boolean): Boolean = call("receipts.set", JSONObject().put("on", on)).optBoolean("on")

    /**
     * Sends a file the user picked. Preparing it (copy, photo re-encode) and the transfer run in the app's scope, so
     * leaving the chat doesn't stop them; the file item in the conversation shows how it goes. A failure without an
     * item is told, and its copy deleted.
     */
    fun sendFile(short: String, uri: android.net.Uri) {
        scope.launch(Dispatchers.IO) {
            val f = try {
                Media.prepareOutgoing(context, short, uri)
            } catch (e: BelugaError) {
                notice(e.message ?: "That file could not be sent.")
                return@launch
            } catch (e: Exception) {
                Log.w("Beluga", "pick failed", e)
                notice("That file could not be read.")
                return@launch
            }
            try {
                call("file.send", JSONObject().put("contact", short).put("path", f.path))
            } catch (e: Exception) {
                val hasItem = runCatching { page(short, null).first.any { it.file?.path == f.path } }.getOrDefault(true)
                if (!hasItem) Media.deleteSent(context, f.path)
                SendRules.sendNotice(e, hasItem)?.let { notice(it) }
            }
        }
    }

    /** Makes a drawn Balu ("wave-3") this user's picture; "" goes back to the one from their ID. */
    suspend fun setPortrait(portrait: String) {
        call("profile.picture", JSONObject().put("portrait", portrait))
        refresh()
    }

    /** Makes the photo the user picked their picture: prepared here (Media.prepareProfilePhoto), finished by the node. */
    suspend fun setPhoto(uri: android.net.Uri) = withContext(Dispatchers.IO) {
        val f = Media.prepareProfilePhoto(context, uri)
        try {
            call("profile.picture", JSONObject().put("path", f.path))
        } finally {
            f.delete()
        }
        refresh()
    }

    private val pictures = android.util.LruCache<String, android.graphics.Bitmap>(48)

    /** A profile picture by its hash, from the node; null if it isn't there or isn't a picture. */
    suspend fun picture(hash: String): android.graphics.Bitmap? {
        if (Portraits.pictureHash(hash).isEmpty()) return null
        pictures.get(hash)?.let { return it }
        val data = runCatching { call("picture.get", JSONObject().put("picture", hash)).getString("data") }.getOrNull() ?: return null
        val bytes = runCatching { android.util.Base64.decode(data, android.util.Base64.DEFAULT) }.getOrNull() ?: return null
        return withContext(Dispatchers.Default) { Media.profilePicture(bytes) }?.also { pictures.put(hash, it) }
    }

    /** Sends a failed file item again (file.retry). */
    fun retryFile(short: String, id: String) {
        scope.launch(Dispatchers.IO) {
            runCatching { call("file.retry", JSONObject().put("contact", short).put("id", id)) }
                .onFailure { notice(SendRules.retryNotice(it)) }
        }
    }

    /** The user saw a conversation: the node keeps that, so the count survives a restart (chat.read). */
    fun markRead(short: String) {
        _state.update { it.copy(unread = it.unread - short) }
        notifications.clear(short)
        if (!visible) return // a conversation that is open behind a closed window wasn't seen
        scope.launch { runCatching { call("chat.read", JSONObject().put("contact", short)) } }
    }

    /** Sends what the user typed into a contact's notification; [done] is called when that is over. */
    fun replyFromNotice(contact: String, typed: CharSequence?, done: () -> Unit) = fromNotice(contact, done) { c ->
        val text = NoticeRules.reply(typed)
        val answer = when {
            text == null -> null
            c == null -> NoticeRules.notReplied(contact, "")
            else -> try {
                seen(contact) // first: its event clears the notification
                NoticeRules.replied(contact, c.name, send(contact, text).state)
            } catch (e: BelugaError) {
                NoticeRules.notReplied(contact, c.name)
            }
        }
        if (text != null && answer?.brief == false) drafts.compute(contact) { _, have -> NoticeRules.joinDraft(have, text) }
        // Shown even if it is the same again: that ends the field's "sending".
        if (answer != null) notifications.show(answer) else notifications.clear(contact)
    }

    /** "Mark as read" of a contact's notification. */
    fun readFromNotice(contact: String, done: () -> Unit) = fromNotice(contact, done) { c ->
        notifications.clear(contact)
        if (c != null) seen(contact)
    }

    private suspend fun seen(short: String) {
        _state.update { it.copy(unread = it.unread - short) }
        call("chat.read", JSONObject().put("contact", short))
    }

    /**
     * Runs a notification's button. The notification may have outlived the app's process: then the node starts first.
     * [act] gets null for the contact when the node doesn't run in time; for one who was removed it isn't called.
     */
    private fun fromNotice(contact: String, done: () -> Unit, act: suspend (Contact?) -> Unit) {
        start()
        scope.launch {
            try {
                val s = withTimeoutOrNull(NOTICE_WAIT_MS) { state.first { it.started || it.failed != null } }
                val known = if (s?.started == true) s.contacts else null
                val c = known?.find { it.short == contact }
                if (known != null && c == null) notifications.clear(contact) else act(c)
            } catch (e: BelugaError) {
                Log.w("Beluga", "a notification's button failed")
            } finally {
                done()
            }
        }
    }

    /** Removes a message from this phone; the contact keeps their copy. The event takes it off the screen. */
    suspend fun deleteMessage(short: String, id: String) {
        call("chat.delete", JSONObject().put("contact", short).put("id", id))
    }

    /** Messages whose text or file name contains [query], newest first, in one conversation or (null) in all. */
    suspend fun search(short: String?, query: String): List<Message> {
        val p = JSONObject().put("query", query)
        if (short != null) p.put("contact", short)
        val ms = call("chat.search", p).getJSONArray("messages")
        return (0 until ms.length()).map { Message.from(ms.getJSONObject(it)) }
    }

    /** Changes what Beluga does in the background, and starts or stops the service to match. */
    fun setBackground(p: BackgroundPrefs) {
        background.set(p)
        syncService()
    }

    /** Called when the welcome screens are done, too: the service waits for them. */
    fun syncService() = NodeService.sync(context, BackgroundRules.wantsService(background.prefs.value, background.onboarded))

    /** Whether to ask for the notification permission now (Android 13). MainActivity asks. */
    fun askForNotifications(): Boolean = BackgroundRules.askForNotifications(
        android.os.Build.VERSION.SDK_INT, notifications.granted, background.asked, _state.value.contacts.size, background.prefs.value,
    )

    fun setVisible(v: Boolean) {
        visible = v
        // Multicast keeps the radio awake; with the window closed, contacts are reached at their stored addresses.
        runCatching { multicast?.let { if (v) it.acquire() else if (it.isHeld) it.release() } }
        if (v) open?.let { markRead(it) }
    }

    fun requestOpen(short: String?) {
        if (short != null) _openRequest.value = short
    }

    fun openRequestDone() {
        _openRequest.value = null
    }

    fun dismissNotice() = _state.update { it.copy(notice = null) }

    fun notice(text: String) = _state.update { it.copy(notice = text) }

    /** Offers the user declined: their file.failed is the answer, not a failure to report. */
    private val declined = java.util.Collections.synchronizedSet(mutableSetOf<String>())

    fun dropOffer(transfer: String, declinedByUser: Boolean = false) {
        if (declinedByUser) declined += transfer
        _state.update { s -> s.copy(offers = s.offers.filterNot { it.transfer == transfer }) }
    }

    fun QR(text: String): ByteArray = Mobile.qrCode(text)

    private fun upsert(m: Message) = _state.update { s ->
        s.copy(history = s.history + (m.contact to place(s.history[m.contact] ?: emptyList(), m)))
    }

    private fun setUnread(short: String, n: Int) {
        _state.update { s -> s.copy(unread = if (n > 0) s.unread + (short to n) else s.unread - short) }
        if (NoticeRules.clears(n)) notifications.clear(short)
    }

    private fun upsertContact(c: Contact) = _state.update { s ->
        s.copy(contacts = s.contacts.filterNot { it.short == c.short } + c, pending = s.pending.filterNot { it.short == c.short })
    }

    private fun onEvent(e: JSONObject) {
        when (e.optString("type")) {
            "contact.added" -> upsertContact(Contact.from(e.getJSONObject("contact")))
            "contact.pending" -> _state.update { it.copy(pending = Pending.list(e.optJSONArray("pending"))) }
            "contact.add_failed" -> {
                val short = e.optString("short")
                val who = clean(e.optString("name")).trim().ifEmpty { "Your friend" }
                _state.update { s -> s.copy(pending = s.pending.filterNot { it.short == short }) }
                notice("$who couldn't be added: ${clean(e.optString("error")).ifEmpty { "the invite ended" }}. Ask them for a new invite.")
            }
            "contact.updated" -> _state.update { s -> // a new name or picture from the contact; never a removed one back
                val c = Contact.from(e.getJSONObject("contact"))
                s.copy(contacts = s.contacts.map { if (it.short == c.short) c.copy(unread = it.unread) else it })
            }
            "contact.removed" -> {
                val short = e.getJSONObject("contact").getString("short")
                val copies = _state.value.history[short].orEmpty().filter { it.outgoing }.mapNotNull { it.file?.path }
                _state.update { s ->
                    s.copy(
                        contacts = s.contacts.filterNot { it.short == short }, history = s.history - short,
                        older = s.older - short, unread = s.unread - short, readBy = s.readBy - short, tooOld = s.tooOld - short,
                    )
                }
                drafts.remove(short)
                copies.forEach { Media.deleteSent(context, it) } // copies from before they had a folder per contact
                Media.deleteSentTo(context, short)
                notifications.clear(short)
            }
            "contact.presence", "contact.route" -> _state.update { s ->
                val short = e.optString("contact")
                s.copy(contacts = s.contacts.map { if (it.short == short) it.reached(e.optString("route"), e.optBoolean("online", it.online)) else it })
            }
            "chat.message" -> {
                val m = Message.from(e.getJSONObject("message"))
                upsert(m)
                val unread = e.optInt("unread")
                if (visible && open == m.contact) {
                    markRead(m.contact)
                } else {
                    setUnread(m.contact, unread)
                    NoticeRules.message(background.prefs.value, visible, m.contact, e.optString("name"), m.file != null, unread)?.let { notifications.show(it) }
                }
            }
            "chat.read" -> setUnread(e.optString("contact"), e.optInt("unread"))
            "chat.deleted" -> {
                val short = e.optString("contact")
                val id = e.optString("id")
                setUnread(short, e.optInt("unread"))
                // A copy of a file that was sent goes with its item; a received file stays.
                _state.value.history[short]?.find { it.id == id && it.outgoing }?.file?.let { Media.deleteSent(context, it.path) }
                _state.update { s -> s.copy(history = s.history + (short to s.history[short].orEmpty().filterNot { it.id == id })) }
            }
            "chat.sent", "chat.state" -> upsert(Message.from(e.getJSONObject("message")))
            "chat.updated" -> {
                // A reaction, edit or delete: changes a message that is shown, adds nothing.
                val m = Message.from(e.getJSONObject("message"))
                if (_state.value.history[m.contact]?.any { it.id == m.id } == true) upsert(m)
            }
            "chat.read_by" -> {
                val short = e.optString("contact")
                val l = e.optLong("lamport")
                _state.update { s -> if (l > (s.readBy[short] ?: 0)) s.copy(readBy = s.readBy + (short to l)) else s }
            }
            "chat.too_old" -> if (e.optString("event") != "read") _state.update { s -> s.copy(tooOld = s.tooOld + e.optString("contact")) }
            "file.offer" -> {
                val o = Offer(e.optString("transfer"), e.optString("contact"), clean(e.optString("from")), clean(e.optString("name")), e.optLong("size"))
                _state.update { s -> s.copy(offers = s.offers + o) }
                NoticeRules.offer(background.prefs.value, visible, o.contact, o.from)?.let { notifications.show(it) }
            }
            "file.progress" -> {
                val t = e.optString("transfer")
                val p = Progress(e.optLong("done"), e.optLong("total"))
                // One update per percent: a 100 MiB file sends ~1700 progress events.
                if (_state.value.progress[t]?.percent != p.percent) _state.update { s -> s.copy(progress = s.progress + (t to p)) }
            }
            "file.done" -> _state.update { s -> s.copy(progress = s.progress - e.optString("transfer")) }
            "file.failed" -> {
                _state.update { s -> s.copy(progress = s.progress - e.optString("transfer")) }
                // Outgoing failures show on their file item; an incoming one has no item to show it.
                if (e.optString("direction") == "in" && !declined.remove(e.optString("transfer"))) notice("A file from a contact did not arrive.")
            }
        }
    }
}
