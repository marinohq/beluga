package io.github.marinohq.beluga.core

import org.json.JSONObject

// The local API's JSON shapes (spec/local-api.md), as the app uses them.

data class Contact(val short: String, val name: String, val verified: Boolean, val online: Boolean) {
    val display: String get() = name.trim().ifEmpty { short }

    companion object {
        fun from(o: JSONObject) = Contact(
            short = o.getString("short"),
            name = clean(o.optString("name")),
            verified = o.optBoolean("verified"),
            online = o.optBoolean("online"),
        )
    }
}

data class Message(
    val id: String,
    val contact: String,
    val outgoing: Boolean,
    val text: String,
    val sentAtMs: Long,
    val state: String,
) {
    companion object {
        fun from(o: JSONObject) = Message(
            id = o.getString("id"),
            contact = o.getString("contact"),
            outgoing = o.optBoolean("outgoing"),
            text = o.optString("text"),
            sentAtMs = o.optLong("sent_at_ms"),
            state = o.optString("state"),
        )
    }
}

data class Offer(val transfer: String, val contact: String, val from: String, val name: String, val size: Long)

data class Safety(val name: String, val groups: List<String>, val verified: Boolean)

/** Names come from contacts: drop control and bidi formatting characters before they reach the screen. */
fun clean(s: String): String = s.filter { ch ->
    !Character.isISOControl(ch) && Character.getType(ch) != Character.FORMAT.toInt()
}
