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

/** An API failure with a message that is safe to show (the node never puts keys or addresses in it). */
class BelugaError(message: String) : Exception(message)

/** Everything the screens show. One immutable value, replaced on every change. */
data class AppState(
    val started: Boolean = false,
    val failed: String? = null,
    val me: String = "",
    val short: String = "",
    val contacts: List<Contact> = emptyList(),
    val history: Map<String, List<Message>> = emptyMap(),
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

    val downloads: File get() = File(context.getExternalFilesDir(null) ?: context.filesDir, "Beluga")

    fun start() {
        if (node != null) return
        scope.launch(Dispatchers.IO) {
            try {
                val dir = File(context.filesDir, "node").apply { mkdirs() }
                downloads.mkdirs()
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
            throw BelugaError(e.message ?: "something went wrong")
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
        val ms = call("chat.history", JSONObject().put("contact", short)).getJSONArray("messages")
        val list = (0 until ms.length()).map { Message.from(ms.getJSONObject(it)) }
        _state.update { it.copy(history = it.history + (short to list), unread = it.unread - short) }
    }

    suspend fun send(short: String, text: String) {
        val m = Message.from(call("chat.send", JSONObject().put("contact", short).put("text", text)))
        upsert(m)
    }

    /**
     * Sends a file the user picked. Preparing it (copy, photo re-encode) and the transfer run in the app's scope, so
     * leaving the chat doesn't stop them; the file item in the conversation shows how it goes, so failures are not
     * reported here beyond a file that couldn't be read.
     */
    fun sendFile(short: String, uri: android.net.Uri) {
        scope.launch(Dispatchers.IO) {
            val f = try {
                Media.prepareOutgoing(context, uri)
            } catch (e: BelugaError) {
                notice(e.message ?: "That file could not be sent.")
                return@launch
            } catch (e: Exception) {
                Log.w("Beluga", "pick failed", e)
                notice("That file could not be read.")
                return@launch
            }
            runCatching { call("file.send", JSONObject().put("contact", short).put("path", f.path)) }
        }
    }

    /** Sends a failed file item again (file.retry). */
    fun retryFile(short: String, id: String) {
        scope.launch(Dispatchers.IO) {
            runCatching { call("file.retry", JSONObject().put("contact", short).put("id", id)) }
                .onFailure { if (it.message?.contains("no longer there") == true) notice("That file is no longer on this phone.") }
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
        val list = (s.history[m.contact] ?: emptyList()).filterNot { it.id == m.id } + m
        s.copy(history = s.history + (m.contact to list.sortedBy { it.sentAtMs }))
    }

    private fun upsertContact(c: Contact) = _state.update { s ->
        s.copy(contacts = s.contacts.filterNot { it.short == c.short } + c)
    }

    private fun onEvent(e: JSONObject) {
        when (e.optString("type")) {
            "contact.added" -> upsertContact(Contact.from(e.getJSONObject("contact")))
            "contact.removed" -> {
                val short = e.getJSONObject("contact").getString("short")
                _state.update { s -> s.copy(contacts = s.contacts.filterNot { it.short == short }, history = s.history - short) }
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
