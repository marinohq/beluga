// Package node wires identity, store, the libp2p host and the contact/chat/filex protocols
// together. libp2p runs each inbound stream handler in its own goroutine; shared state here
// is guarded by mutexes declared next to it.
package node
