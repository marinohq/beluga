// Package nearby is the Bluetooth nearby channel (ADR 0006): RFCOMM stream sockets carrying the Python
// transport profile (spec/py-transport.md), so it is the one path where Go and Python nodes talk to each other.
//
// The profile is a clear hello frame, a Noise XX (first contact) or IK (known contact) handshake with
// Noise_*_25519_ChaChaPoly_BLAKE2s from flynn/noise, an identity payload binding the Ed25519 key to the Noise
// static key, and length-prefixed transport frames. Its bytes are pinned by spec/vectors/py-transport.json.
package nearby
