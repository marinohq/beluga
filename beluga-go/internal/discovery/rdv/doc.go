// Package rdv derives and seals blinded rendezvous records (spec/app-protocol.md §6).
//
// A node publishes its addresses for one contact under a DHT key that only that contact can
// compute, encrypted so only that contact can read it. DHT peers see random 32-byte keys and
// values of two fixed sizes, so they learn neither whose record it is nor who looks it up.
package rdv
