package io.github.marinohq.beluga.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class InviteLinksTest {
    @Test fun bothFormsCarryTheSameCode() {
        assertEquals("https://marinohq.github.io/beluga/invite/#abc234", InviteLinks.web("beluga://invite/abc234"))
        assertTrue(InviteLinks.looksRight("beluga://invite/abc234"))
        assertTrue(InviteLinks.looksRight(InviteLinks.web("beluga://invite/abc234")))
    }

    @Test fun anotherAddressIsNoInvite() {
        for (t in listOf("", "abc234", "beluga://invite/", InviteLinks.WEB, "https://example.org/beluga/invite/#abc234", "https://marinohq.github.io/beluga/invite/abc234", "http://marinohq.github.io/beluga/invite/#abc234")) {
            assertFalse(t, InviteLinks.looksRight(t))
        }
    }
}
