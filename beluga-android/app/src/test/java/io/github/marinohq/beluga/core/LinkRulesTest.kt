package io.github.marinohq.beluga.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class LinkRulesTest {
    private fun one(text: String): Link = LinkRules.find(text).single()
    private fun shown(text: String) = LinkRules.find(text).map { text.substring(it.start, it.end) }

    @Test fun findsWebAddressesOnly() {
        assertEquals(listOf("https://a.example/x?y=1#z", "http://b.example"), shown("see https://a.example/x?y=1#z and http://b.example"))
        for (t in listOf("", "hello", "a.example", "ftp://a.example", "javascript:alert(1)", "file:///etc/passwd", "intent://x#Intent;end", "beluga://invite/abc", "xhttps://a.example", "https://", "https:///x")) {
            assertEquals(t, emptyList<Link>(), LinkRules.find(t))
        }
    }

    @Test fun leavesTheSentenceAround() {
        assertEquals(listOf("https://a.example/x"), shown("(look at https://a.example/x)."))
        assertEquals(listOf("https://a.example/x"), shown("https://a.example/x, really?!"))
        assertEquals(listOf("https://a.example/Whale_(animal)"), shown("https://a.example/Whale_(animal)"))
        assertEquals(listOf("https://a.example/Whale_(animal)"), shown("(https://a.example/Whale_(animal))"))
        assertEquals(listOf("https://a.example/"), shown("\"https://a.example/\""))
    }

    @Test fun namesTheRealSite() {
        assertEquals("evil.example", one("https://good.example@evil.example/login").host)
        assertEquals("evil.example", one("https://good.example:pw@evil.example:8443/").host)
        assertEquals("a backslash is a slash to browsers", "evil.example", one("""https://evil.example\@good.example/""").host)
        assertEquals("good.example.evil.example", one("HTTPS://Good.Example.EVIL.example").host)
        assertEquals("a Cyrillic a", "xn--pple-43d.com", one("https://\u0430pple.com/").host)
        assertEquals("[2001:db8::1]", one("http://[2001:db8::1]:80/x").host)
    }

    @Test fun opensWhatItShows() {
        assertEquals("https://evil.example:8443/a?b=@c", one("https://good.example@evil.example:8443/a?b=@c").url)
        assertEquals("https://xn--pple-43d.com/", one("https://\u0430pple.com/").url)
        for (t in listOf("https://fa\u00df.de", "https://a.example:99999/", "https://a.example:x/", "https://a%2eb.example/", "https://[::1/", "https://-/")) {
            assertEquals("$t stays text", emptyList<Link>(), LinkRules.find(t))
        }
    }

    /** What strips trackers later must keep the address an address; until then nothing changes. */
    @Test fun trackersAreStrippedInOnePlace() {
        assertEquals(LinkRules.withoutTrackers("https://a.example/x?id=1"), one("https://a.example/x?id=1").url)
    }

    @Test fun staysQuickOnHostileText() {
        assertEquals(50, LinkRules.find("https://a.example ".repeat(5000)).size)
        val start = System.nanoTime()
        LinkRules.find("https://a.example/" + "(".repeat(100_000) + ")".repeat(200_000))
        LinkRules.find("https://".repeat(50_000))
        assertTrue("not quadratic", System.nanoTime() - start < 5_000_000_000)
    }
}
