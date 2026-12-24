package io.github.marinohq.beluga.core

/**
 * What a notification says. Private by default: who wrote, never what; not even who on a lock screen that hides sensitive
 * content. No Android here, so it is tested on the JVM.
 */
data class Notice(
    val contact: String, // short ID: one notification per contact
    val title: String,
    val text: String?,
    val publicTitle: String, // what a locked screen shows if the user hides sensitive content there
    val answerable: Boolean = false, // offers Reply and Mark as read
    val brief: Boolean = false, // an answer to what the user just did: silent, and gone after a few seconds
)

object NoticeRules {
    private const val PUBLIC = "New message"
    private const val APP = "Beluga"
    private const val MAX_NAME = 60
    private val shortId = Regex("[0-9a-f]{16}")

    /** For an incoming message or file item; null for none. [unread] is the contact's count with it. */
    fun message(prefs: BackgroundPrefs, visible: Boolean, contact: String, name: String, file: Boolean, unread: Int): Notice? {
        if (!wanted(prefs, visible, contact)) return null
        val who = who(name, contact)
        val title = if (file) "$who sent a file" else "New message from $who"
        val text = when {
            unread >= 1000 -> "999+ new messages"
            unread > 1 -> "$unread new messages"
            else -> null
        }
        return Notice(contact, title, text, PUBLIC, answerable = true)
    }

    /** For a large file that waits for the user's answer. */
    fun offer(prefs: BackgroundPrefs, visible: Boolean, contact: String, name: String): Notice? {
        if (!wanted(prefs, visible, contact)) return null
        return Notice(contact, "${who(name, contact)} wants to send you a file", null, PUBLIC)
    }

    /** What the user typed into a notification, as it is sent; null for nothing. */
    fun reply(typed: CharSequence?): String? = typed?.toString()?.trim()?.ifEmpty { null }

    /** After a reply from a notification: sent, or waiting for the contact ([state] is the message's). Never the text. */
    fun replied(contact: String, name: String, state: String): Notice {
        val who = who(name, contact)
        val waits = state == "pending" || state == "waiting"
        return Notice(contact, if (waits) "Your reply waits until $who is online" else "Reply sent to $who", null, APP, brief = true)
    }

    /** A reply that couldn't go: it stays in the conversation's message field. */
    fun notReplied(contact: String, name: String): Notice =
        Notice(contact, "Your reply to ${who(name, contact)} wasn't sent", "Open Beluga to try again.", APP)

    /** The message field of a conversation after a reply that couldn't go: what was there stays. */
    fun joinDraft(have: String?, reply: String): String = if (have.isNullOrBlank()) reply else have.trimEnd() + "\n" + reply

    /** Whether a contact's notification goes away, now that it has [unread] messages. */
    fun clears(unread: Int): Boolean = unread == 0

    /** The conversation a tapped notification asks for, if it is one of this node's contacts. Any app can start the launcher. */
    fun openRequest(contact: String?, known: Set<String>): String? = contact?.takeIf { shortId.matches(it) && it in known }

    private fun wanted(prefs: BackgroundPrefs, visible: Boolean, contact: String) = prefs.notify && !visible && shortId.matches(contact)

    private fun who(name: String, contact: String): String = clean(name).trim().take(MAX_NAME).ifEmpty { contact.take(8) }
}
