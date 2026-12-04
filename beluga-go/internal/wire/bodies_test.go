package wire

import (
	"bytes"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/testvec"
)

type messageVectors struct {
	Vectors []struct {
		Name        string `json:"name"`
		T           uint64 `json:"t"`
		IDHex       string `json:"id_hex"`
		BodyCBORHex string `json:"body_cbor_hex"`
		MessageHex  string `json:"message_hex"`
	} `json:"vectors"`
	Invalid []struct {
		Name        string `json:"name"`
		T           uint64 `json:"t"`
		BodyCBORHex string `json:"body_cbor_hex"`
	} `json:"invalid_bodies"`
}

func TestMessageVectors(t *testing.T) {
	t.Parallel()
	var vs messageVectors
	testvec.Load(t, "messages.json", &vs)
	if len(vs.Vectors) == 0 || len(vs.Invalid) == 0 {
		t.Fatal("empty messages.json")
	}
	for _, v := range vs.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			t.Parallel()
			msg := testvec.Hex(t, v.MessageHex)
			env, err := DecodeMessage(msg)
			if err != nil {
				t.Fatal(err)
			}
			if env.T != v.T {
				t.Fatalf("type %d, want %d", env.T, v.T)
			}
			body, err := ParseBody(env)
			if err != nil {
				t.Fatal(err)
			}
			again, err := EnvelopeWithID(body, testvec.Hex(t, v.IDHex))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(again.Body, testvec.Hex(t, v.BodyCBORHex)) {
				t.Fatalf("body re-encoding differs")
			}
			out, err := EncodeMessage(again)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out, msg) {
				t.Fatal("message re-encoding differs")
			}
		})
	}
	for _, v := range vs.Invalid {
		t.Run("invalid/"+v.Name, func(t *testing.T) {
			t.Parallel()
			env := &Envelope{T: v.T, ID: make([]byte, IDLen), Body: testvec.Hex(t, v.BodyCBORHex)}
			if _, err := ParseBody(env); err == nil {
				t.Fatal("accepted an invalid body")
			}
		})
	}
}

func TestExpect(t *testing.T) {
	t.Parallel()
	env, err := NewEnvelope(&ChatMsg{Text: "hi", SentAtMS: 1})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Expect[ChatMsg](env)
	if err != nil || m.Text != "hi" {
		t.Fatalf("Expect: %v %v", m, err)
	}
	if _, err := Expect[ChatAck](env); err == nil {
		t.Fatal("Expect accepted the wrong type")
	}
}

func FuzzParseBody(f *testing.F) {
	f.Add(uint64(10), []byte{0xa2, 0x00, 0x62, 0x68, 0x69, 0x01, 0x00})
	f.Add(uint64(13), []byte{0xa4, 0x00, 0x62, 0x68, 0x69, 0x01, 0x00, 0x02, 0x40, 0x03, 0x01}) // TEXT, not a reply
	f.Fuzz(func(t *testing.T, typ uint64, body []byte) {
		env := &Envelope{T: typ, ID: make([]byte, IDLen), Body: body}
		b, err := ParseBody(env)
		if err != nil {
			return
		}
		again, err := EnvelopeWithID(b, env.ID)
		if err != nil {
			t.Fatalf("accepted body fails re-encoding: %v", err)
		}
		if !bytes.Equal(again.Body, body) {
			t.Fatal("accepted body is not canonical")
		}
	})
}
