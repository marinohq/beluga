package io.github.marinohq.beluga.core

import org.json.JSONObject

// The local API's JSON shapes (spec/local-api.md), as the app uses them.

data class Contact(
    val short: String,
    val name: String,
    val verified: Boolean,
    val online: Boolean,
    val unread: Int = 0,
    val portrait: String = "", // a drawn Balu the contact chose ("wave-3"), checked when drawn (Portraits.chosen)
    val picture: String = "", // the hash of the contact's own picture (picture.get), or ""
    val route: String = "", // while online: "direct", "relay" or "tor"; "" when the node doesn't say
) {
    val display: String get() = name.trim().ifEmpty { short }

    /** The words under the name in a conversation: whether they are online, and how they are reached. */
    val status: String get() = when {
        !online -> "Offline · messages will wait"
        route == "direct" -> "Online · directly"
        route == "relay" -> "Online · through a relay"
        route == "tor" -> "Online · through Tor"
        else -> "Online"
    }

    /** After an event about this contact's link: contact.route has no [online], since the contact stays online. */
    fun reached(route: String, online: Boolean = this.online) = copy(online = online, route = if (online) route else "")

    companion object {
        fun from(o: JSONObject) = Contact(
            short = o.getString("short"),
            name = clean(o.optString("name")),
            verified = o.optBoolean("verified"),
            online = o.optBoolean("online"),
            unread = o.optInt("unread"),
            portrait = o.optString("portrait").take(18),
            picture = Portraits.pictureHash(o.optString("picture")),
            route = o.optString("route"),
        )
    }
}

/** An invite the node keeps trying because the friend's Beluga didn't answer yet (contact.pending). */
data class Pending(val short: String, val name: String, val expiresMs: Long) {
    val display: String get() = name.trim().ifEmpty { short }

    companion object {
        private val shortRe = Regex("[0-9a-f]{16}")

        /** One entry as the node gave it, its name cleaned like a contact's; null for a bad short ID. */
        fun of(short: String, name: String, expiresMs: Long): Pending? =
            if (shortRe.matches(short)) Pending(short, clean(name), expiresMs) else null

        /** The list from contact.pending or its event. */
        fun list(a: org.json.JSONArray?): List<Pending> = (0 until (a?.length() ?: 0)).mapNotNull { i ->
            val o = a!!.optJSONObject(i) ?: return@mapNotNull null
            of(o.optString("short"), o.optString("name"), o.optLong("expires_ms"))
        }
    }
}

data class Message(
    val id: String,
    val contact: String,
    val outgoing: Boolean,
    val text: String,
    val sentAtMs: Long,
    val state: String,
    val file: FileItem? = null,
    // The conversation log (chat 0.3); empty on messages from older nodes.
    val replyTo: String = "",
    val sticker: Boolean = false,
    val edited: Boolean = false,
    val deleted: Boolean = false,
    val mine: String = "", // the reactions: the user's, the contact's
    val theirs: String = "",
    val lamport: Long = 0,
) {
    companion object {
        private val ID = Regex("^[0-9a-f]{32}$")

        fun from(o: JSONObject): Message {
            val r = o.optJSONObject("reactions")
            return Message(
                id = o.getString("id"),
                contact = o.getString("contact"),
                outgoing = o.optBoolean("outgoing"),
                text = cleanText(o.optString("text")),
                sentAtMs = boundTime(o.optLong("sent_at_ms")),
                state = o.optString("state"),
                file = o.optJSONObject("file")?.let { FileItem.from(it) },
                replyTo = o.optString("reply_to").takeIf { ID.matches(it) }.orEmpty(),
                sticker = o.optJSONObject("sticker") != null,
                edited = o.optBoolean("edited"),
                deleted = o.optBoolean("deleted"),
                mine = cleanEmoji(r?.optString("mine").orEmpty()),
                theirs = cleanEmoji(r?.optString("theirs").orEmpty()),
                lamport = o.optLong("lamport").coerceAtLeast(0),
            )
        }
    }
}

/** The reactions anyone may pick from the menu; any other emoji a contact sends still shows. */
val QUICK_REACTIONS = listOf("👍", "❤️", "😂", "😮", "😢", "🙏")

/** A reaction is one emoji (at most 32 bytes on the wire): one line, no direction overrides. */
fun cleanEmoji(s: String): String = cleanText(s).filter { it != '\n' && it != '\t' }.take(32)

/** What a reply quotes: who wrote the message it answers and its start, or that it isn't here. */
fun quoteOf(list: List<Message>, id: String): Pair<Boolean, String>? {
    if (id.isEmpty()) return null
    val m = list.find { it.id == id } ?: return false to "An earlier message"
    return m.outgoing to preview(m)
}

/** One line for a message: its text, or what it is. */
fun preview(m: Message): String = when {
    m.deleted -> "Message deleted"
    m.sticker -> "Sticker"
    m.file != null -> m.file.name
    else -> m.text.replace(Regex("\\s+"), " ").trim().let { if (it.length > 80) it.take(79) + "…" else it }
}

/** What a screen reader says when messages arrive in the open conversation; "" for nothing. */
fun spokenNews(fresh: List<Message>, name: String): String = when (fresh.size) {
    0 -> ""
    1 -> fresh[0].let { if (it.file != null && !it.deleted) "$name sent ${it.file.name}" else "$name: ${preview(it)}" }
    else -> "${fresh.size} new messages from $name"
}

/** What the user can do with a message: only their own texts are edited, only their own messages deleted for both. */
data class Actions(val reply: Boolean, val react: Boolean, val edit: Boolean, val deleteBoth: Boolean)

fun actionsFor(m: Message, tooOld: Boolean = false): Actions {
    val live = !m.deleted && m.state != "sending"
    return Actions(
        reply = live,
        react = live && !tooOld,
        edit = live && !tooOld && m.outgoing && m.file == null && !m.sticker,
        deleteBoth = live && !tooOld && m.outgoing,
    )
}

/**
 * The conversation with an older page in front, or null if the page no longer fits: it was asked for the messages
 * before [anchor], and the conversation was loaded again meanwhile, so joining them could leave a gap.
 */
fun withOlder(have: List<Message>, anchor: String, older: List<Message>): List<Message>? {
    if (have.firstOrNull()?.id != anchor) return null
    val ids = have.mapTo(HashSet()) { it.id }
    return older.filterNot { it.id in ids } + have
}

/** A message's time is another person's clock. What is beyond the year 9999 can't be shown as a date everywhere. */
fun boundTime(ms: Long): Long = ms.coerceIn(0, 253402300799999)

/** A new message goes last, whatever its time says: the node's order is arrival. A changed one keeps its place. */
fun place(have: List<Message>, m: Message): List<Message> {
    val at = have.indexOfFirst { it.id == m.id }
    return if (at < 0) have + m else have.toMutableList().also { it[at] = m }
}

/** The attachment of a file item (spec/local-api.md "file item"). path is on this phone. */
data class FileItem(val name: String, val size: Long, val mime: String, val path: String, val transfer: String) {
    companion object {
        fun from(o: JSONObject) = FileItem(
            name = clean(o.optString("name")),
            size = o.optLong("size"),
            mime = o.optString("mime"),
            path = o.optString("path"),
            transfer = o.optString("transfer"),
        )
    }
}

/** Bytes done of a transfer that is running. */
data class Progress(val done: Long, val total: Long) {
    val percent: Int get() = if (total <= 0) 0 else ((done * 100) / total).toInt().coerceAtMost(99)
}

/** The words under an outgoing bubble (one table for every state). */
fun stateLabel(m: Message, contact: String, readUpTo: Long = 0, online: Boolean = false): String = when {
    !m.outgoing -> ""
    m.deleted -> ""
    m.state == "read" -> "Read"
    m.state == "delivered" && m.file == null && m.lamport in 1..readUpTo -> "Read"
    m.state == "pending" || m.state == "waiting" -> if (online) "Waiting to be sent" else "Waiting for $contact to come online"
    m.state == "sending" -> "Sending"
    m.state == "failed" -> "Not sent"
    m.state == "delivered" -> if (m.file != null) "Sent" else "Delivered"
    else -> ""
}

data class Offer(val transfer: String, val contact: String, val from: String, val name: String, val size: Long)

data class Safety(val name: String, val groups: List<String>, val verified: Boolean)

/** Names come from contacts: drop control and bidi formatting characters before they reach the screen. */
fun clean(s: String): String = s.filter { ch ->
    !Character.isISOControl(ch) && Character.getType(ch) != Character.FORMAT.toInt()
}

/**
 * A message's text: lines stay, other control characters go, and so do the direction overrides that make text read
 * backwards. Joiners stay: emoji and several scripts need them.
 */
fun cleanText(s: String): String = s.filter { ch ->
    when (ch) {
        '\n', '\t' -> true
        in '\u202A'..'\u202E', in '\u2066'..'\u2069', '\u200E', '\u200F', '\u061C' -> false
        else -> !Character.isISOControl(ch)
    }
}
