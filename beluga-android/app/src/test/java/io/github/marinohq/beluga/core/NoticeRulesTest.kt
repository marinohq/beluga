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

    @Test fun onlyMessagesCanBeAnswered() {
        assertTrue(message()!!.answerable)
        assertTrue(message(file = true)!!.answerable)
        assertFalse("an offer waits for a yes or no", NoticeRules.offer(on, false, ana, "Ana")!!.answerable)
        assertFalse(message()!!.brief)
    }

    @Test fun repliesAreTrimmed() {
        assertEquals("on my way", NoticeRules.reply("  on my way\n"))
        assertNull(NoticeRules.reply(" \n"))
        assertNull(NoticeRules.reply(null))
    }

    @Test fun afterAReply() {
        val sent = NoticeRules.replied(ana, "Ana", "delivered")
        assertEquals("Reply sent to Ana", sent.title)
        assertEquals("Your reply waits until Ana is online", NoticeRules.replied(ana, "Ana", "pending").title)
        val failed = NoticeRules.notReplied(ana, "Ana")
        assertEquals("Your reply to Ana wasn't sent", failed.title)
        assertFalse("stays until the user saw it", failed.brief)
        assertTrue(sent.brief)
        for (n in listOf(sent, failed)) {
            assertEquals("a locked screen that hides names doesn't get one", "Beluga", n.publicTitle)
            assertFalse(n.answerable)
            assertEquals(ana, n.contact)
        }
    }

    @Test fun aReplyThatCouldNotGoIsKept() {
        assertEquals("yes", NoticeRules.joinDraft(null, "yes"))
        assertEquals("yes", NoticeRules.joinDraft("  ", "yes"))
        assertEquals("half a thought\nyes", NoticeRules.joinDraft("half a thought ", "yes"))
    }
}
