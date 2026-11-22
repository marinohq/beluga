package nearby_test

import (
	"bytes"
	"crypto/ed25519"
	"io"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/nearby"
	"github.com/marinohq/beluga/beluga-go/internal/testvec"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

type transcript struct {
	Pattern       string `json:"pattern"`
	Proto         string `json:"proto"`
	InitSeed      string `json:"initiator_seed_hex"`
	RespSeed      string `json:"responder_seed_hex"`
	InitEph       string `json:"initiator_ephemeral_hex"`
	RespEph       string `json:"responder_ephemeral_hex"`
	InitHandshake string `json:"initiator_handshake_hex"`
	RespHandshake string `json:"responder_handshake_hex"`
	PingID        string `json:"ping_id_hex"`
	InitPing      string `json:"initiator_ping_hex"`
	RespPong      string `json:"responder_pong_hex"`
}

// tape plays back what the other side wrote and records what this side writes.
type tape struct {
	in  io.Reader
	out bytes.Buffer
}

func (t *tape) Read(p []byte) (int, error)  { return t.in.Read(p) }
func (t *tape) Write(p []byte) (int, error) { return t.out.Write(p) }
func (t *tape) Close() error                { return nil }

func load(t *testing.T) []transcript {
	t.Helper()
	var v struct {
		Transcripts []transcript `json:"transcripts"`
	}
	testvec.Load(t, "py-transport.json", &v)
	if len(v.Transcripts) != 2 {
		t.Fatalf("expected XX and IK transcripts, got %d", len(v.Transcripts))
	}
	return v.Transcripts
}

func ident(t *testing.T, hexSeed string) *identity.Identity {
	t.Helper()
	id, err := identity.FromSeed(testvec.Hex(t, hexSeed))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func send(t *testing.T, c *nearby.Conn, b wire.Body, id []byte) {
	t.Helper()
	env, err := wire.EnvelopeWithID(b, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := wire.WriteMessage(c, env); err != nil {
		t.Fatal(err)
	}
}

func recvNonce(t *testing.T, c *nearby.Conn) uint64 {
	t.Helper()
	env, err := wire.ReadMessage(c)
	if err != nil {
		t.Fatal(err)
	}
	body, err := wire.ParseBody(env)
	if err != nil {
		t.Fatal(err)
	}
	switch b := body.(type) {
	case *wire.Ping:
		return b.Nonce
	case *wire.Pong:
		return b.Nonce
	}
	t.Fatalf("unexpected body %T", body)
	return 0
}

// Go as initiator writes exactly the bytes Python's initiator wrote, given Python's responder bytes.
func TestInitiatorMatchesPython(t *testing.T) {
	for _, v := range load(t) {
		t.Run(v.Pattern, func(t *testing.T) {
			a, b := ident(t, v.InitSeed), ident(t, v.RespSeed)
			tp := &tape{in: bytes.NewReader(append(testvec.Hex(t, v.RespHandshake), testvec.Hex(t, v.RespPong)...))}
			var remote ed25519.PublicKey
			if v.Pattern == "IK" {
				remote = b.PublicKey()
			}
			c, err := nearby.Initiate(tp, a, v.Proto, remote, bytes.NewReader(testvec.Hex(t, v.InitEph)))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(c.PeerPub, b.PublicKey()) {
				t.Fatal("wrong peer key")
			}
			if !bytes.Equal(tp.out.Bytes(), testvec.Hex(t, v.InitHandshake)) {
				t.Fatal("handshake bytes differ from Python's")
			}
			tp.out.Reset()
			send(t, c, &wire.Ping{Nonce: 7}, testvec.Hex(t, v.PingID))
			if !bytes.Equal(tp.out.Bytes(), testvec.Hex(t, v.InitPing)) {
				t.Fatal("PING frame differs from Python's")
			}
			if recvNonce(t, c) != 7 {
				t.Fatal("PONG did not decrypt")
			}
		})
	}
}

// Go as responder writes exactly the bytes Python's responder wrote, given Python's initiator bytes.
func TestResponderMatchesPython(t *testing.T) {
	for _, v := range load(t) {
		t.Run(v.Pattern, func(t *testing.T) {
			a, b := ident(t, v.InitSeed), ident(t, v.RespSeed)
			tp := &tape{in: bytes.NewReader(append(testvec.Hex(t, v.InitHandshake), testvec.Hex(t, v.InitPing)...))}
			var asked string
			c, err := nearby.Respond(tp, b, func(p string, k ed25519.PublicKey) bool {
				asked = p
				return bytes.Equal(k, a.PublicKey())
			}, bytes.NewReader(testvec.Hex(t, v.RespEph)))
			if err != nil {
				t.Fatal(err)
			}
			if asked != v.Proto || c.Protocol != v.Proto {
				t.Fatalf("protocol %q", asked)
			}
			if !bytes.Equal(tp.out.Bytes(), testvec.Hex(t, v.RespHandshake)) {
				t.Fatal("handshake bytes differ from Python's")
			}
			if recvNonce(t, c) != 7 {
				t.Fatal("PING did not decrypt")
			}
			tp.out.Reset()
			send(t, c, &wire.Pong{Nonce: 7}, testvec.Hex(t, v.PingID))
			if !bytes.Equal(tp.out.Bytes(), testvec.Hex(t, v.RespPong)) {
				t.Fatal("PONG frame differs from Python's")
			}
		})
	}
}

// A responder that refuses the peer stops before finishing the handshake.
func TestRefusedPeer(t *testing.T) {
	v := load(t)[1] // IK
	b := ident(t, v.RespSeed)
	tp := &tape{in: bytes.NewReader(testvec.Hex(t, v.InitHandshake))}
	if _, err := nearby.Respond(tp, b, func(string, ed25519.PublicKey) bool { return false }, nil); err == nil {
		t.Fatal("refused peer completed the handshake")
	}
	if tp.out.Len() != 0 {
		t.Fatal("responder wrote message 2 to a refused IK peer")
	}
}
