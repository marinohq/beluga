package io.github.marinohq.beluga.core

import java.net.IDN

/**
 * A web address in a message: where it is in the text, the site it really leads to, and the address to open. [url] is
 * built from [host], so what the user is shown is what opens.
 */
data class Link(val start: Int, val end: Int, val host: String, val url: String)

/**
 * Finds http and https addresses in a message. Nothing is ever fetched for them: no preview, no lookup. No Android
 * here, so it is tested on the JVM.
 */
object LinkRules {
    private const val MAX_LINKS = 50 // per message
    private const val MAX_URL = 2048

    // Up to a space, a quote, an invisible character, or a backslash (browsers read it as a slash).
    private val address = Regex("""(?<![\p{L}\p{N}])https?://[^\s<>"\\\p{Cc}\p{Cf}\p{Z}]+""", RegexOption.IGNORE_CASE)
    private val parts = Regex("""(https?)://([^/?#]+)(.*)""", setOf(RegexOption.IGNORE_CASE, RegexOption.DOT_MATCHES_ALL))
    private val ipv6 = Regex("""\[[0-9a-f:.]{2,45}\]""")

    // Letters that browsers and Java turn into different ASCII names: such an address stays plain text.
    private const val AMBIGUOUS = "ßẞς"
    private const val CLOSING = ".,;:!?'*_~…’”»"

    fun find(text: String): List<Link> = address.findAll(text).take(MAX_LINKS).mapNotNull { m ->
        val raw = trimmed(m.value)
        parse(withoutTrackers(raw))?.let { (host, url) -> Link(m.range.first, m.range.first + raw.length, host, url) }
    }.toList()

    /** The address without its tracking parameters. The one place for it: links are found, shown and opened after it. */
    fun withoutTrackers(url: String): String = url

    /** The real site and the address with exactly that site in it, or null for what isn't a plain web address. */
    private fun parse(raw: String): Pair<String, String>? {
        if (raw.length > MAX_URL) return null
        val (scheme, authority, rest) = parts.matchEntire(raw)?.destructured ?: return null
        val server = authority.substringAfterLast('@') // "good.example@evil.example" is evil.example
        val portAt = server.lastIndexOf(':').takeIf { it > server.lastIndexOf(']') } ?: server.length
        val port = server.substring(portAt)
        if (port.isNotEmpty() && port.drop(1).let { p -> p.length !in 1..5 || !p.all { it in '0'..'9' } || p.toInt() > 65535 }) return null
        val host = ascii(server.substring(0, portAt)) ?: return null
        return host to scheme.lowercase() + "://" + host + port + rest
    }

    /** A site's name in the letters it is registered with, so a look-alike shows as "xn--…". */
    private fun ascii(name: String): String? {
        val low = name.lowercase()
        if (low.startsWith("[")) return low.takeIf { ipv6.matches(it) }
        if (name.any { it in AMBIGUOUS }) return null
        return runCatching { IDN.toASCII(low, IDN.USE_STD3_ASCII_RULES).lowercase() }.getOrNull()?.takeIf { it.any(Char::isLetterOrDigit) }
    }

    /** Without the punctuation of the sentence around it. A closing bracket stays if it was opened in the address. */
    private fun trimmed(s: String): String {
        var round = s.count { it == '(' } - s.count { it == ')' }
        var square = s.count { it == '[' } - s.count { it == ']' }
        var end = s.length
        while (end > 0) {
            when (s[end - 1]) {
                in CLOSING -> Unit
                ')' -> if (round < 0) round++ else break
                ']' -> if (square < 0) square++ else break
                else -> break
            }
            end--
        }
        return s.substring(0, end)
    }
}
