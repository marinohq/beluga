// Package linkclean removes known tracking parameters from web links, so that a link someone sends doesn't tell the
// site who shared it, from which app or campaign. It is pure: no network, no redirects followed, no state.
//
// Only parameters on a fixed list go, by their exact name; what isn't known stays, since taking a parameter that means
// something would break the link. Scheme, host, path, fragment and the order and spelling of what stays never change.
package linkclean

import (
	"net/url"
	"strings"
)

// everywhere are parameters that mean the same on every site: click and campaign identifiers that advertising and mail
// services add to links into any site. None selects content.
var everywhere = set(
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

// sites are parameters that track on one site and may mean something on another ("si", "t", "ref"). A site is a domain
// and all its subdomains.
var sites = map[string]map[string]bool{
	"youtube.com":      set("si", "pp", "feature"),
	"youtu.be":         set("si", "feature"),
	"open.spotify.com": set("si", "dlsi"),
	"x.com":            set("s", "t", "ref_src", "ref_url"),
	"twitter.com":      set("s", "t", "ref_src", "ref_url"),
	"reddit.com":       set("share_id", "ref_source", "ref", "rdt"),
	"tiktok.com":       set("_t", "_r", "is_from_webapp", "sender_device", "web_id"),
	"linkedin.com":     set("trk", "trackingid", "refid", "lipi"),
}

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// Clean returns link without its known tracking parameters, and whether it removed any. Anything that isn't an absolute
// http or https URL with a host comes back as it is.
func Clean(link string) (string, bool) {
	// The query is cut out of the text by hand: url.URL would write the rest anew, and could change it.
	rest, fragment := link, ""
	if i := strings.IndexByte(link, '#'); i >= 0 {
		rest, fragment = link[:i], link[i:]
	}
	base, query, ok := strings.Cut(rest, "?")
	if !ok {
		return link, false
	}
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return link, false
	}
	site := siteOf(u.Hostname())
	var b strings.Builder
	b.Grow(len(link))
	b.WriteString(base)
	sep, removed := byte('?'), false
	for part := range strings.SplitSeq(query, "&") {
		if tracks(part, site) {
			removed = true
			continue
		}
		b.WriteByte(sep)
		b.WriteString(part)
		sep = '&'
	}
	if !removed {
		return link, false
	}
	b.WriteString(fragment)
	return b.String(), true
}

// tracks reports whether a "name=value" of a query is on a list.
func tracks(part string, site map[string]bool) bool {
	name, _, _ := strings.Cut(part, "=")
	name, err := url.QueryUnescape(name)
	if err != nil || strings.Contains(part, ";") { // some servers split at ";" too: it may hold another parameter
		return false
	}
	name = strings.ToLower(name)
	return everywhere[name] || site[name]
}

// siteOf finds the list of host's site: its own, or that of a domain above it.
func siteOf(host string) map[string]bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for {
		if s, ok := sites[host]; ok {
			return s
		}
		_, up, ok := strings.Cut(host, ".")
		if !ok {
			return nil
		}
		host = up
	}
}
