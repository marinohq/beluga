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
)

object NoticeRules {
    private const val PUBLIC = "New message"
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
        return Notice(contact, title, text, PUBLIC)
    }

    /** For a large file that waits for the user's answer. */
    fun offer(prefs: BackgroundPrefs, visible: Boolean, contact: String, name: String): Notice? {
        if (!wanted(prefs, visible, contact)) return null
        return Notice(contact, "${who(name, contact)} wants to send you a file", null, PUBLIC)
    }

    /** Whether a contact's notification goes away, now that it has [unread] messages. */
    fun clears(unread: Int): Boolean = unread == 0

    /** The conversation a tapped notification asks for, if it is one of this node's contacts. Any app can start the launcher. */
    fun openRequest(contact: String?, known: Set<String>): String? = contact?.takeIf { shortId.matches(it) && it in known }

    private fun wanted(prefs: BackgroundPrefs, visible: Boolean, contact: String) = prefs.notify && !visible && shortId.matches(contact)

    private fun who(name: String, contact: String): String = clean(name).trim().take(MAX_NAME).ifEmpty { contact.take(8) }
}
