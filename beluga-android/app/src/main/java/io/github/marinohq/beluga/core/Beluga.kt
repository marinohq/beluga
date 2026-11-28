package io.github.marinohq.beluga.core

import android.content.Context
import android.net.wifi.WifiManager
import android.util.Log
import io.github.marinohq.beluga.core.mobile.Listener
import io.github.marinohq.beluga.core.mobile.Mobile
import io.github.marinohq.beluga.core.mobile.Node
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.File

/** Everything the screens show. One immutable value, replaced on every change. */
data class AppState(
    val started: Boolean = false,
    val failed: String? = null,
    val me: String = "",
    val short: String = "",
    val contacts: List<Contact> = emptyList(),
    val history: Map<String, List<Message>> = emptyMap(),
    val older: Set<String> = emptySet(), // conversations with messages before the loaded ones (Beluga.loadOlder)
    val unread: Map<String, Int> = emptyMap(),
    val offers: List<Offer> = emptyList(),
    val progress: Map<String, Progress> = emptyMap(), // running transfers, by transfer ID
    val notice: String? = null,
)

/**
 * The node inside the app and the state built from its events. The node runs in the app process for as long as the
 * process lives (a foreground service comes later, notes/mobile.md).
 */
class Beluga(private val context: Context) {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var node: Node? = null
    private var multicast: WifiManager.MulticastLock? = null
    private val _state = MutableStateFlow(AppState())
    val state: StateFlow<AppState> = _state.asStateFlow()

    /** Which conversation is on screen: its messages don't count as unread. */
    @Volatile var open: String? = null

    /** Received files, in the app's own storage: before Android 11 other apps can read the external one. */
    val downloads: File get() = File(context.filesDir, "received")

    fun start() {
        if (node != null) return
        scope.launch(Dispatchers.IO) {
            try {
                val dir = File(context.filesDir, "node").apply { mkdirs() }
                downloads.mkdirs()
                Media.sweepHalfCopies(context)
                val n = Mobile.start(dir.path, downloads.path, Passphrase.get(context))
                node = n
                val wifi = context.applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
                multicast = wifi.createMulticastLock("beluga-lan").apply { setReferenceCounted(false); acquire() }
                n.setListener(object : Listener {
                    override fun onEvent(event: String) = onEvent(JSONObject(event))
                })
                refresh()
                _state.update { it.copy(started = true) }
            } catch (e: Exception) {
                Log.w("Beluga", "node did not start", e)
                _state.update { it.copy(failed = e.message ?: "the node did not start") }
            }
        }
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
        _state.update {
            it.copy(
                me = clean(info.optString("name")),
                short = info.optString("short"),
                contacts = (0 until list.length()).map { i -> Contact.from(list.getJSONObject(i)) },
            )
        }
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
            val have = s.history[short] ?: emptyList()
            val ids = have.mapTo(HashSet()) { it.id }
            s.copy(
                history = s.history + (short to list.filterNot { it.id in ids } + have),
                older = if (more) s.older + short else s.older - short,
            )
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

    suspend fun send(short: String, text: String) {
        val m = Message.from(call("chat.send", JSONObject().put("contact", short).put("text", text)))
        upsert(m)
    }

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

    /** Sends a failed file item again (file.retry). */
    fun retryFile(short: String, id: String) {
        scope.launch(Dispatchers.IO) {
            runCatching { call("file.retry", JSONObject().put("contact", short).put("id", id)) }
                .onFailure { notice(SendRules.retryNotice(it)) }
        }
    }

    fun markRead(short: String) = _state.update { it.copy(unread = it.unread - short) }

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
        val have = s.history[m.contact] ?: emptyList()
        val at = have.indexOfFirst { it.id == m.id }
        // A new message is the newest (the node's order is arrival); a changed one keeps its place.
        val list = if (at < 0) have + m else have.toMutableList().also { it[at] = m }
        s.copy(history = s.history + (m.contact to list))
    }

    private fun upsertContact(c: Contact) = _state.update { s ->
        s.copy(contacts = s.contacts.filterNot { it.short == c.short } + c)
    }

    private fun onEvent(e: JSONObject) {
        when (e.optString("type")) {
            "contact.added" -> upsertContact(Contact.from(e.getJSONObject("contact")))
            "contact.removed" -> {
                val short = e.getJSONObject("contact").getString("short")
                val copies = _state.value.history[short].orEmpty().filter { it.outgoing }.mapNotNull { it.file?.path }
                _state.update { s ->
                    s.copy(
                        contacts = s.contacts.filterNot { it.short == short }, history = s.history - short,
                        older = s.older - short, unread = s.unread - short,
                    )
                }
                copies.forEach { Media.deleteSent(context, it) } // copies from before they had a folder per contact
                Media.deleteSentTo(context, short)
            }
            "contact.presence" -> _state.update { s ->
                val short = e.optString("contact")
                s.copy(contacts = s.contacts.map { if (it.short == short) it.copy(online = e.optBoolean("online")) else it })
            }
            "chat.message" -> {
                val m = Message.from(e.getJSONObject("message"))
                upsert(m)
                if (open != m.contact) _state.update { s -> s.copy(unread = s.unread + (m.contact to (s.unread[m.contact] ?: 0) + 1)) }
            }
            "chat.sent", "chat.state" -> upsert(Message.from(e.getJSONObject("message")))
            "file.offer" -> _state.update { s ->
                s.copy(offers = s.offers + Offer(e.optString("transfer"), e.optString("contact"), clean(e.optString("from")), clean(e.optString("name")), e.optLong("size")))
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
