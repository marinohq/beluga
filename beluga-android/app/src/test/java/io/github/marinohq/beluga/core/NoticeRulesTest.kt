package io.github.marinohq.beluga.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class NoticeRulesTest {
    private val on = BackgroundPrefs()
    private val ana = "3a7c0011aabbccdd"

    private fun message(prefs: BackgroundPrefs = on, visible: Boolean = false, file: Boolean = false, name: String = "Ana", unread: Int = 1) =
        NoticeRules.message(prefs, visible, ana, name, file, unread)

    @Test fun privateByDefault() {
        val n = message()!!
        assertEquals("New message from Ana", n.title)
        assertNull("no message text, ever", n.text)
        assertEquals("the version without sensitive content names nobody", "New message", n.publicTitle)
        assertEquals(ana, n.contact)
    }

    @Test fun aFileNamesNoFile() {
        val n = message(file = true)!!
        assertEquals("Ana sent a file", n.title)
        assertNull(n.text)
        assertEquals("New message", n.publicTitle)
    }

    @Test fun severalMessagesAreCounted() {
        assertEquals("3 new messages", message(unread = 3)!!.text)
        assertEquals("999+ new messages", message(unread = 1000)!!.text)
        assertNull(message(unread = 0)!!.text) // the node doesn't say
    }

    @Test fun quietWhileTheAppIsOnScreenOrOff() {
        assertNull(message(visible = true))
        assertNull(message(prefs = on.copy(notify = false)))
        assertNotNull(message(prefs = on.copy(keepRunning = false))) // the node may still run for a while
    }

    @Test fun namesAreCleaned() {
        assertEquals("New message from evil", message(name = "e‮vil\u0007\n")!!.title)
        assertEquals("New message from 3a7c0011", message(name = "  ")!!.title)
        assertTrue(message(name = "x".repeat(500))!!.title.length <= 100)
    }

    @Test fun offers() {
        val n = NoticeRules.offer(on, visible = false, ana, "Ana")!!
        assertEquals("Ana wants to send you a file", n.title)
        assertEquals("New message", n.publicTitle)
        assertNull(NoticeRules.offer(on, visible = true, ana, "Ana"))
        assertNull(NoticeRules.offer(on.copy(notify = false), false, ana, "Ana"))
    }

    @Test fun onlyRealContactIdsBecomeTags() {
        assertNull(NoticeRules.message(on, false, "../x", "Ana", false, 1))
        assertNull(NoticeRules.message(on, false, "", "Ana", false, 1))
    }

    @Test fun clearsWhatWasSeen() {
        assertTrue(NoticeRules.clears(unread = 0))
        assertFalse(NoticeRules.clears(unread = 2))
    }

    @Test fun openRequestsNameAKnownContact() {
        val known = setOf(ana)
        assertEquals(ana, NoticeRules.openRequest(ana, known))
        assertNull(NoticeRules.openRequest("0000000000000000", known))
        assertNull(NoticeRules.openRequest(null, known))
        assertNull(NoticeRules.openRequest("$ana/../x", known))
    }
}
