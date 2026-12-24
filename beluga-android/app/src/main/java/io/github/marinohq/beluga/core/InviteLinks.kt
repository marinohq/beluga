package io.github.marinohq.beluga.core

/** The two forms of an invite (spec/app-protocol.md §4). The node checks the invite itself; this only tells them apart. */
object InviteLinks {
    const val APP = "beluga://invite/"

    /** Opens a page for someone without Beluga; a browser never sends what is after "#". */
    const val WEB = "https://marinohq.github.io/beluga/invite/#"

    /** Whether [text] can be an invite at all: one of the two prefixes, with something after it. */
    fun looksRight(text: String): Boolean = listOf(APP, WEB).any { text.startsWith(it) && text.length > it.length }

    /** The web form of an invite this node made. */
    fun web(uri: String): String = WEB + uri.removePrefix(APP)
}
