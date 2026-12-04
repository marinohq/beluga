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

    /** An older page joins only the conversation it was asked for (R12). */
    @Test fun olderPageNeedsItsAnchor() {
        fun out(id: String) = Message(id, "c", true, id, 1, "delivered")
        val have = listOf(out("c"), out("d"))
        assertEquals(listOf("a", "b", "c", "d"), withOlder(have, "c", listOf(out("a"), out("b"), out("c")))?.map { it.id })
        assertEquals(null, withOlder(listOf(out("x"), out("y")), "c", listOf(out("a"), out("b"))))
        assertEquals(null, withOlder(emptyList(), "c", listOf(out("a"))))
    }
}
