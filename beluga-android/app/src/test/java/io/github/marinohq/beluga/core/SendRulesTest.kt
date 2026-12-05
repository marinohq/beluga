package io.github.marinohq.beluga.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class SendRulesTest {
    @Test fun sendErrorIsShownUnlessItsItemShowsIt() {
        assertNull(SendRules.sendNotice(BelugaError("transfer failed: peer declined the file", 1), hasItem = true))
        assertEquals("no contact \"ana\"", SendRules.sendNotice(BelugaError("no contact \"ana\"", 1), hasItem = false))
        assertEquals("That file could not be sent.", SendRules.sendNotice(RuntimeException("java.io.Whatever"), hasItem = false))
    }

    @Test fun retryErrorByCodeNotWords() {
        assertEquals("That file is no longer on this phone.", SendRules.retryNotice(BelugaError("anything", 2)))
        assertEquals("that file is being sent right now", SendRules.retryNotice(BelugaError("that file is being sent right now", 1)))
        // The words alone decide nothing.
        assertEquals("it is no longer there", SendRules.retryNotice(BelugaError("it is no longer there", 1)))
    }
}

class BelugaErrorTest {
    @Test fun parsesTheNodesErrors() {
        for ((text, code, message) in listOf(
            Triple("2 the file is no longer there", 2, "the file is no longer there"),
            Triple("-32602 ttl_s: expected 60..2592000", -32602, "ttl_s: expected 60..2592000"),
            Triple("1 no contact \"ana\"\nsecond line", 1, "no contact \"ana\"\nsecond line"),
            Triple("mobile: something", 0, "mobile: something"), // not from the API
            Triple("", 0, "something went wrong"),
            Triple("7", 0, "7"),
            Triple("99999999999 x", 0, "99999999999 x"),
        )) {
            val e = BelugaError.parse(text)
            assertEquals(text, code, e.code)
            assertEquals(message, e.message)
        }
        assertEquals("something went wrong", BelugaError.parse(null).message)
    }
}

class CleanTest {
    @Test fun messageTextKeepsLinesAndLosesTricks() {
        assertEquals("one\ntwo\tthree", cleanText("one\ntwo\tthree"))
        assertEquals("invoice gpj.exe", cleanText("invoice \u202Egpj.exe\u202C"))
        assertEquals("ab", cleanText("a\u0000\u001B\u0007b"))
        assertEquals("a\nb", cleanText("a\r\nb"))
        assertEquals("family 👨‍👩‍👧", cleanText("family 👨‍👩‍👧")) // the joiner inside an emoji stays
    }

    /** contact.add's "the node keeps trying" comes as its own code, not as a failure. */
    @Test fun waitingIsItsOwnCode() {
        val e = BelugaError.parse("4 your friend's Beluga isn't reachable yet; Beluga keeps trying until the invite expires")
        assertEquals(BelugaError.WAITING, e.code)
    }
}
