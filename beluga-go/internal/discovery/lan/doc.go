// Package lan sends and hears blinded LAN beacons (spec/app-protocol.md §7): UDP multicast that only contacts can
// tell apart. Each beacon carries a fresh nonce and one 8-byte tag per contact, HMAC(lan_key, nonce) with lan_key
// from the pair secret (§6), padded with filler. Go and Python send the same format.
package lan
