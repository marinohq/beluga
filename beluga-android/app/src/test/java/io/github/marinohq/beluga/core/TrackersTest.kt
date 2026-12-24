package io.github.marinohq.beluga.core

import org.junit.Assert.assertEquals
import org.junit.Test

/** The cases of the desktop's linkclean_test.go that can reach a phone: LinkRules finds only http and https. */
class TrackersTest {
    private fun opened(text: String) = LinkRules.find(text).single().url

    @Test fun takesKnownTrackersOff() {
        for ((sent, opens) in listOf(
            "https://example.org/a?utm_source=x&utm_medium=y" to "https://example.org/a",
            "https://example.org/?fbclid=1&a=1&gclid=2&b=2&msclkid=3" to "https://example.org/?a=1&b=2",
            "https://example.org/?z=%2f&utm_id=1&a=b+c&a=%7E&Z" to "https://example.org/?z=%2f&a=b+c&a=%7E&Z",
            "https://example.org/a?utm_source=x#top?utm_source=y" to "https://example.org/a#top?utm_source=y",
            "HTTPS://Example.org/A?UTM_Source=x&q=1" to "https://example.org/A?q=1",
            "https://example.org/?%75tm_source=x&q=1" to "https://example.org/?q=1",
            "https://example.org/?fbclid&q" to "https://example.org/?q",
            "https://example.org/?&a=1&&fbclid=1&" to "https://example.org/?&a=1&&",
            "https://www.youtube.com/watch?v=abc&si=xyz&t=42" to "https://www.youtube.com/watch?v=abc&t=42",
            "https://youtu.be/abc?si=xyz&t=42" to "https://youtu.be/abc?t=42",
            "https://x.com/a/status/1?s=46&t=abc" to "https://x.com/a/status/1",
            "https://open.spotify.com/track/1?si=abc" to "https://open.spotify.com/track/1",
            "https://www.instagram.com/p/abc/?igsh=abc" to "https://www.instagram.com/p/abc/",
            "https://x.com@example.org/?s=1&fbclid=2" to "https://example.org/?s=1",
        )) {
            assertEquals(sent, opens, opened(sent))
        }
    }

    @Test fun leavesTheRestAlone() {
        for (url in listOf(
            "https://example.org/?id=7&page=2",
            "https://example.org/?utm_sources=1&my_utm_source=2&utm=3",
            "https://example.org/?si=1&t=2&s=3&ref=4&feature=5",
            "https://notx.com/?s=1&t=2",
            "https://x.com.example.org/?s=1",
            "https://example.org/utm_source=x",
            "https://example.org/#/?utm_source=x",
            "https://example.org/?next=https%3A%2F%2Fa.b%2F%3Futm_source%3Dx",
            "https://example.org/?utm_source=x;id=7",
            "https://example.org/?%zz=1&utm%_source=2",
            "https://example.org/",
            "http://[2001:db8::1]:80/?s=1",
        )) {
            assertEquals(url, opened(url))
        }
    }

    @Test fun theMessageKeepsItsWholeLink() {
        val text = "see https://example.org/a?utm_source=x, ok"
        val l = LinkRules.find(text).single()
        assertEquals("https://example.org/a?utm_source=x", text.substring(l.start, l.end))
    }
}
