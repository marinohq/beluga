// Package store persists local state in an SQLite database (beluga.db): contacts, pending invites, the profile and
// message history, including messages that wait for their contact. Every row is sealed with ChaCha20-Poly1305 under a
// key derived from the identity, and lookup columns are HMACs (db.go).
package store
