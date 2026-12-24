package io.github.marinohq.beluga.core

import org.junit.Assert.assertEquals
import org.junit.Test
import java.text.DateFormat
import java.util.Date

class ModelTest {
    /** A contact can send any number as the time of a message; the conversation must still open. */
    @Test fun timesAreBounded() {
        val last = 253402300799999L
        for ((ms, want) in listOf(0L to 0L, 1763400000000L to 1763400000000L, last to last, last + 1 to last,
            9_000_000_000_000_000L to last, Long.MAX_VALUE to last, -1L to 0L, Long.MIN_VALUE to 0L)) {
            assertEquals(want, boundTime(ms))
            DateFormat.getTimeInstance(DateFormat.SHORT).format(Date(boundTime(ms)))
        }
    }

    /** One message dated 9999 must not stay below everything that comes after it. */
    @Test fun messagesStayInOrderOfArrival() {
        fun msg(id: String, at: Long, state: String = "received") = Message(id, "c", false, id, at, state)
        val have = listOf(msg("a", 5), msg("b", 253402300799999), msg("c", 0))
        assertEquals(listOf("a", "b", "c", "d"), place(have, msg("d", 7)).map { it.id })
        val changed = place(have, msg("b", 1, "read"))
        assertEquals(listOf("a", "b", "c"), changed.map { it.id })
        assertEquals("read", changed[1].state)
    }

    private fun out(id: String, more: Message.() -> Message = { this }) = Message(id, "c", true, "t$id", 1, "delivered").more()

    /** A message the contact read says so, but only up to their mark and only messages from 0.3 nodes. */
    @Test fun readUpToTheMark() {
        assertEquals("Read", stateLabel(out("a") { copy(lamport = 5) }, "Al", 5))
        assertEquals("Delivered", stateLabel(out("b") { copy(lamport = 6) }, "Al", 5))
        assertEquals("Delivered", stateLabel(out("c"), "Al", 9)) // no lamport: from before 0.3
        assertEquals("Read", stateLabel(out("d") { copy(state = "read") }, "Al"))
        assertEquals("", stateLabel(out("e") { copy(deleted = true) }, "Al", 9))
        // As on the desktop: only an offline contact is something to wait for.
        assertEquals("Waiting for Al to come online", stateLabel(out("f") { copy(state = "pending") }, "Al"))
        assertEquals("Waiting to be sent", stateLabel(out("f") { copy(state = "pending") }, "Al", online = true))
    }

    @Test fun repliesQuoteWhatTheyAnswer() {
        val list = listOf(out("a") { copy(text = "  hello\n there ") }, out("b") { copy(outgoing = false, deleted = true, text = "") })
        assertEquals(true to "hello there", quoteOf(list, "a"))
        assertEquals(false to "Message deleted", quoteOf(list, "b"))
        assertEquals(false to "An earlier message", quoteOf(list, "gone"))
        assertEquals(null, quoteOf(list, ""))
        assertEquals(80, preview(out("c") { copy(text = "x".repeat(200)) }).length)
    }

    /** Only the user's own texts can be edited, only their own messages deleted for both; an older contact gets neither. */
    @Test fun actionsFollowTheRules() {
        assertEquals(Actions(reply = true, react = true, edit = true, deleteBoth = true), actionsFor(out("a")))
        assertEquals(Actions(reply = true, react = true, edit = false, deleteBoth = false), actionsFor(out("a") { copy(outgoing = false) }))
        assertEquals(false, actionsFor(out("a") { copy(sticker = true) }).edit)
        val file = out("a") { copy(file = FileItem("map.png", 1, "image/png", "", "t")) }
        assertEquals(Actions(reply = true, react = true, edit = false, deleteBoth = true), actionsFor(file))
        assertEquals(Actions(false, false, false, false), actionsFor(out("a") { copy(deleted = true) }))
        assertEquals(Actions(reply = true, react = false, edit = false, deleteBoth = false), actionsFor(out("a"), tooOld = true))
    }

    /** A contact's reaction can't carry direction overrides, controls or more than one line. */
    @Test fun reactionsAreCleaned() {
        assertEquals("🐋", cleanEmoji("\u202e🐋\u0007\n"))
        assertEquals("❤️‍🔥", cleanEmoji("❤️‍🔥")) // joiners stay
        assertEquals(32, cleanEmoji("a".repeat(100)).length)
    }

    /** An older page joins only the conversation it was asked for (R12). */
    @Test fun olderPageNeedsItsAnchor() {
        fun out(id: String) = Message(id, "c", true, id, 1, "delivered")
        val have = listOf(out("c"), out("d"))
        assertEquals(listOf("a", "b", "c", "d"), withOlder(have, "c", listOf(out("a"), out("b"), out("c")))?.map { it.id })
        assertEquals(null, withOlder(listOf(out("x"), out("y")), "c", listOf(out("a"), out("b"))))
        assertEquals(null, withOlder(emptyList(), "c", listOf(out("a"))))
    }

    /** The invites the node keeps trying: names cleaned like contacts', entries with a bad ID left out. */
    @Test fun pendingEntries() {
        val zoe = Pending.of("0123456789abcdef", "Zoe\u202e", 5L)!!
        assertEquals(5L, zoe.expiresMs)
        assertEquals(clean("Zoe\u202e"), zoe.name)
        assertEquals(null, Pending.of("../etc", "x", 0))
        assertEquals(null, Pending.of("0123456789ABCDEF", "x", 0))
        assertEquals("fedcba9876543210", Pending.of("fedcba9876543210", "", 0)!!.display) // no name: the short ID
    }

    @Test fun screenReadersHearNewMessages() {
        val hi = Message("1", "c", false, "hi\nthere", 1, "")
        assertEquals("", spokenNews(emptyList(), "Ana"))
        assertEquals("Ana: hi there", spokenNews(listOf(hi), "Ana"))
        assertEquals("Ana sent whale.png", spokenNews(listOf(hi.copy(text = "", file = FileItem("whale.png", 1, "image/png", "", ""))), "Ana"))
        assertEquals("2 new messages from Ana", spokenNews(listOf(hi, hi.copy(id = "2")), "Ana"))
    }

    @Test fun saysHowAContactIsReached() {
        val c = Contact(short = "ab", name = "Al", verified = false, online = true, route = "tor")
        assertEquals("Online · through Tor", c.status)
        assertEquals("Online · directly", c.reached("direct").status)
        assertEquals("Online · through a relay", c.reached("relay").status)
        val gone = c.reached("tor", online = false)
        assertEquals("Offline · messages will wait", gone.status)
        assertEquals("a node that doesn't say how", "Online", gone.reached("", online = true).status)
        assertEquals("a late route doesn't bring anyone online", "Offline · messages will wait", gone.reached("direct").status)
    }
}
