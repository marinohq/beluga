// Package filex implements file exchange (spec/app-protocol.md §5.3): one file per stream, the
// receiver pulls chunks, BLAKE3 over the whole file. It works on any io.ReadWriter.
package filex
