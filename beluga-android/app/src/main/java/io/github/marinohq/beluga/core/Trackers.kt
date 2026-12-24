package io.github.marinohq.beluga.core

import java.net.URLDecoder

/**
 * Takes known tracking parameters off a web address, so that a link someone sends doesn't tell the site who shared it,
 * from which app or campaign. The same lists and rules as the desktop's `internal/linkclean`: only exact names go, and
 * host, path, fragment and the order and spelling of what stays never change.
 */
object Trackers {
    /** Click and campaign identifiers that mean the same on every site. None selects content. */
    private val everywhere = setOf(
        // Google Analytics campaigns and Google Ads clicks
        "utm_source", "utm_medium", "utm_campaign", "utm_term", "utm_content", "utm_id", "utm_name", "utm_source_platform",
        "utm_creative_format", "utm_marketing_tactic", "gclid", "gclsrc", "dclid", "gbraid", "wbraid", "_ga", "_gl",
        // Meta, Microsoft, X, TikTok, LinkedIn, Pinterest, Snapchat, Reddit, Yandex
        "fbclid", "msclkid", "twclid", "ttclid", "li_fat_id", "epik", "sccid", "rdt_cid", "yclid", "ysclid", "_openstat",
        "igshid", "igsh",
        // Mailchimp, HubSpot, Marketo, Klaviyo, Drip, Vero, Olytics, Matomo
        "mc_cid", "mc_eid", "_hsenc", "_hsmi", "__hstc", "__hssc", "__hsfp", "hsctatracking", "mkt_tok", "_kx",
        "__s", "vero_id", "vero_conv", "oly_enc_id", "oly_anon_id", "mtm_source", "mtm_medium", "mtm_campaign",
        "mtm_keyword", "mtm_content", "mtm_cid", "mtm_group", "mtm_placement",
    )

    /** Parameters that track on one site, its subdomains included, and may mean something on another. */
    private val sites = mapOf(
        "youtube.com" to setOf("si", "pp", "feature"),
        "youtu.be" to setOf("si", "feature"),
        "open.spotify.com" to setOf("si", "dlsi"),
        "x.com" to setOf("s", "t", "ref_src", "ref_url"),
        "twitter.com" to setOf("s", "t", "ref_src", "ref_url"),
        "reddit.com" to setOf("share_id", "ref_source", "ref", "rdt"),
        "tiktok.com" to setOf("_t", "_r", "is_from_webapp", "sender_device", "web_id"),
        "linkedin.com" to setOf("trk", "trackingid", "refid", "lipi"),
    )

    /** [url] without its trackers. [host] is the site it really leads to, in lower case (see [LinkRules]). */
    fun clean(host: String, url: String): String {
        val hash = url.indexOf('#').let { if (it < 0) url.length else it }
        val ask = url.indexOf('?').takeIf { it in 0 until hash } ?: return url
        val site = siteOf(host)
        val parts = url.substring(ask + 1, hash).split('&')
        val kept = parts.filterNot { tracks(it, site) }
        if (kept.size == parts.size) return url
        val query = if (kept.isEmpty()) "" else kept.joinToString("&", prefix = "?")
        return url.substring(0, ask) + query + url.substring(hash)
    }

    private fun tracks(part: String, site: Set<String>): Boolean {
        if (';' in part) return false // some servers split at ";" too: it may hold another parameter
        val name = try {
            URLDecoder.decode(part.substringBefore('='), "UTF-8").lowercase()
        } catch (e: IllegalArgumentException) {
            return false // a broken escape
        }
        return name in everywhere || name in site
    }

    private fun siteOf(host: String): Set<String> =
        generateSequence(host.removeSuffix(".")) { h -> h.substringAfter('.', "").ifEmpty { null } }.firstNotNullOfOrNull { sites[it] }.orEmpty()
}
