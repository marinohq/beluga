package nearby

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/flynn/noise"
	"golang.org/x/crypto/curve25519"

	"github.com/marinohq/beluga/beluga-go/internal/cborx"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

// Profile constants (spec/py-transport.md).
const (
	patternXX  = 1
	patternIK  = 2
	tagLen     = 16
	maxFrame   = 65535
	maxPlain   = maxFrame - tagLen
	maxProtoID = 255
)

var (
	magic    = []byte("BLG0")
	prologue = []byte("beluga-py/0")
	suite    = noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashBLAKE2s)

	// ErrHandshake reports a failed or refused handshake.
	ErrHandshake = errors.New("nearby: handshake failed")
)

// Conn is a secured stream: Read and Write carry app-protocol bytes.
type Conn struct {
	rw       io.ReadWriteCloser
	send     *noise.CipherState
	recv     *noise.CipherState
	buf      []byte
	PeerPub  ed25519.PublicKey
	Protocol string
}

func writeFrame(w io.Writer, b []byte) error {
	if len(b) > maxFrame {
		return fmt.Errorf("nearby: frame of %d bytes", len(b))
	}
	out := make([]byte, 2+len(b))
	binary.BigEndian.PutUint16(out, uint16(len(b))) //nolint:gosec // checked above
	copy(out[2:], b)
	_, err := w.Write(out)
	return err
}

func readFrame(r io.Reader) ([]byte, error) {
	var n [2]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return nil, err
	}
	b := make([]byte, binary.BigEndian.Uint16(n[:]))
	_, err := io.ReadFull(r, b)
	return b, err
}

func hello(pattern byte, proto string) ([]byte, error) {
	if len(proto) == 0 || len(proto) > maxProtoID {
		return nil, fmt.Errorf("nearby: bad protocol id")
	}
	return append(append(bytes.Clone(magic), pattern, byte(len(proto))), proto...), nil //nolint:gosec // len checked ≤ 255 above
}

func parseHello(b []byte) (byte, string, error) {
	if len(b) < 6 || !bytes.Equal(b[:4], magic) || int(b[5]) != len(b)-6 || (b[4] != patternXX && b[4] != patternIK) {
		return 0, "", fmt.Errorf("%w: bad hello", ErrHandshake)
	}
	return b[4], string(b[6:]), nil
}

func staticKey(id *identity.Identity) (noise.DHKey, error) {
	priv := identity.X25519Private(id.PrivateKey().Seed())
	pub, err := curve25519.X25519(priv, curve25519.Basepoint)
	if err != nil {
		return noise.DHKey{}, err
	}
	return noise.DHKey{Private: priv, Public: pub}, nil
}

func idPayload(id *identity.Identity) ([]byte, error) {
	return cborx.Marshal(map[uint64][]byte{0: id.PublicKey()})
}

// peerFromPayload checks that the payload's Ed25519 key maps to the Noise static key the peer proved.
func peerFromPayload(payload, remoteStatic []byte) (ed25519.PublicKey, error) {
	var m map[uint64][]byte
	if err := cborx.Unmarshal(payload, &m); err != nil || len(m) != 1 || len(m[0]) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: bad identity payload", ErrHandshake)
	}
	want, err := identity.X25519Public(m[0])
	if err != nil || subtle.ConstantTimeCompare(want, remoteStatic) != 1 {
		return nil, fmt.Errorf("%w: identity key does not match static key", ErrHandshake)
	}
	return ed25519.PublicKey(m[0]), nil
}

// Initiate runs the initiator side over rw. With remotePub (a known contact) it uses IK, otherwise XX, and the
// caller must check PeerPub itself. random supplies the ephemeral key; nil means crypto/rand.
func Initiate(rw io.ReadWriteCloser, id *identity.Identity, proto string, remotePub ed25519.PublicKey, random io.Reader) (*Conn, error) {
	pattern, hp := byte(patternXX), noise.HandshakeXX
	var rs []byte
	if remotePub != nil {
		x, err := identity.X25519Public(remotePub)
		if err != nil {
			return nil, err
		}
		pattern, hp, rs = patternIK, noise.HandshakeIK, x
	}
	h, err := hello(pattern, proto)
	if err != nil {
		return nil, err
	}
	s, err := staticKey(id)
	if err != nil {
		return nil, err
	}
	if random == nil {
		random = rand.Reader
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite: suite, Random: random, Pattern: hp, Initiator: true,
		Prologue: append(bytes.Clone(prologue), h...), StaticKeypair: s, PeerStatic: rs,
	})
	if err != nil {
		return nil, err
	}
	if err := writeFrame(rw, h); err != nil {
		return nil, err
	}
	payload, err := idPayload(id)
	if err != nil {
		return nil, err
	}
	var send, recv *noise.CipherState
	peer := remotePub
	if pattern == patternIK {
		msg, _, _, err := hs.WriteMessage(nil, payload)
		if err != nil {
			return nil, err
		}
		if err := writeFrame(rw, msg); err != nil {
			return nil, err
		}
		in, err := readFrame(rw)
		if err != nil {
			return nil, err
		}
		if _, send, recv, err = hs.ReadMessage(nil, in); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrHandshake, err)
		}
	} else {
		msg, _, _, err := hs.WriteMessage(nil, nil)
		if err != nil {
			return nil, err
		}
		if err := writeFrame(rw, msg); err != nil {
			return nil, err
		}
		in, err := readFrame(rw)
		if err != nil {
			return nil, err
		}
		got, _, _, err := hs.ReadMessage(nil, in)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrHandshake, err)
		}
		if peer, err = peerFromPayload(got, hs.PeerStatic()); err != nil {
			return nil, err
		}
		if msg, send, recv, err = hs.WriteMessage(nil, payload); err != nil {
			return nil, err
		}
		if err := writeFrame(rw, msg); err != nil {
			return nil, err
		}
	}
	return &Conn{rw: rw, send: send, recv: recv, PeerPub: peer, Protocol: proto}, nil
}

// Respond runs the responder side. authorize(proto, peer) decides whether to keep the stream; for IK it runs
// before message 2 is written, as in the Python reference.
func Respond(rw io.ReadWriteCloser, id *identity.Identity, authorize func(string, ed25519.PublicKey) bool, random io.Reader) (*Conn, error) {
	h, err := readFrame(rw)
	if err != nil {
		return nil, err
	}
	pattern, proto, err := parseHello(h)
	if err != nil {
		return nil, err
	}
	s, err := staticKey(id)
	if err != nil {
		return nil, err
	}
	hp := noise.HandshakeXX
	if pattern == patternIK {
		hp = noise.HandshakeIK
	}
	if random == nil {
		random = rand.Reader
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite: suite, Random: random, Pattern: hp, Prologue: append(bytes.Clone(prologue), h...),
		StaticKeypair: s,
	})
	if err != nil {
		return nil, err
	}
	var send, recv *noise.CipherState
	var peer ed25519.PublicKey
	in, err := readFrame(rw)
	if err != nil {
		return nil, err
	}
	if pattern == patternIK {
		got, _, _, err := hs.ReadMessage(nil, in)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrHandshake, err)
		}
		if peer, err = peerFromPayload(got, hs.PeerStatic()); err != nil {
			return nil, err
		}
		if !authorize(proto, peer) {
			return nil, fmt.Errorf("%w: peer not authorized", ErrHandshake)
		}
		msg, cs1, cs2, err := hs.WriteMessage(nil, nil)
		if err != nil {
			return nil, err
		}
		if err := writeFrame(rw, msg); err != nil {
			return nil, err
		}
		send, recv = cs2, cs1
	} else {
		if _, _, _, err := hs.ReadMessage(nil, in); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrHandshake, err)
		}
		payload, err := idPayload(id)
		if err != nil {
			return nil, err
		}
		msg, _, _, err := hs.WriteMessage(nil, payload)
		if err != nil {
			return nil, err
		}
		if err := writeFrame(rw, msg); err != nil {
			return nil, err
		}
		if in, err = readFrame(rw); err != nil {
			return nil, err
		}
		got, cs1, cs2, err := hs.ReadMessage(nil, in)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrHandshake, err)
		}
		if peer, err = peerFromPayload(got, hs.PeerStatic()); err != nil {
			return nil, err
		}
		if !authorize(proto, peer) {
			return nil, fmt.Errorf("%w: peer not authorized", ErrHandshake)
		}
		send, recv = cs2, cs1
	}
	return &Conn{rw: rw, send: send, recv: recv, PeerPub: peer, Protocol: proto}, nil
}

// Read returns decrypted stream bytes.
func (c *Conn) Read(p []byte) (int, error) {
	for len(c.buf) == 0 {
		f, err := readFrame(c.rw)
		if err != nil {
			return 0, err
		}
		if len(f) < tagLen {
			return 0, fmt.Errorf("nearby: short transport frame")
		}
		if c.buf, err = c.recv.Decrypt(c.buf[:0], nil, f); err != nil {
			return 0, err
		}
	}
	n := copy(p, c.buf)
	c.buf = c.buf[n:]
	return n, nil
}

// Write encrypts p into one or more frames.
func (c *Conn) Write(p []byte) (int, error) {
	for off := 0; off < len(p); off += maxPlain {
		chunk := p[off:min(off+maxPlain, len(p))]
		ct, err := c.send.Encrypt(nil, nil, chunk)
		if err != nil {
			return off, err
		}
		if err := writeFrame(c.rw, ct); err != nil {
			return off, err
		}
	}
	return len(p), nil
}

// Close closes the underlying socket.
func (c *Conn) Close() error { return c.rw.Close() }
