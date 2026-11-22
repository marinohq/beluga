package wire

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/testvec"
)

type envelopeVectors struct {
	Vectors []struct {
		Name            string `json:"name"`
		V               uint64 `json:"v"`
		T               uint64 `json:"t"`
		IDHex           string `json:"id_hex"`
		BodyCBORHex     string `json:"body_cbor_hex"`
		EnvelopeCBORHex string `json:"envelope_cbor_hex"`
		PaddedLen       int    `json:"padded_len"`
		MessageSHA256   string `json:"message_sha256"`
		MessageHex      string `json:"message_hex"`
	} `json:"vectors"`
}

type paddingVectors struct {
	Sizes []struct {
		ContentLen int `json:"content_len"`
		PaddedLen  int `json:"padded_len"`
	} `json:"sizes"`
	Invalid []struct {
		Name       string `json:"name"`
		MessageHex string `json:"message_hex"`
	} `json:"invalid_messages"`
}

func TestEnvelopeVectors(t *testing.T) {
	t.Parallel()
	var vs envelopeVectors
	testvec.Load(t, "envelope.json", &vs)
	for _, v := range vs.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			t.Parallel()
			e := &Envelope{V: v.V, T: v.T, ID: testvec.Hex(t, v.IDHex), Body: testvec.Hex(t, v.BodyCBORHex)}
			env, err := EncodeEnvelope(e)
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(env); got != v.EnvelopeCBORHex {
				t.Fatalf("envelope cbor\n got %s\nwant %s", got, v.EnvelopeCBORHex)
			}
			msg, err := EncodeMessage(e)
			if err != nil {
				t.Fatal(err)
			}
			if len(msg)-lenPrefix != v.PaddedLen {
				t.Errorf("padded len = %d, want %d", len(msg)-lenPrefix, v.PaddedLen)
			}
			sum := sha256.Sum256(msg)
			if hex.EncodeToString(sum[:]) != v.MessageSHA256 || hex.EncodeToString(msg) != v.MessageHex {
				t.Error("message bytes differ from vector")
			}
			back, err := DecodeMessage(msg)
			if err != nil {
				t.Fatal(err)
			}
			if back.T != v.T || !bytes.Equal(back.ID, e.ID) || !bytes.Equal(back.Body, e.Body) {
				t.Error("decode round trip mismatch")
			}
			streamed, err := ReadMessage(bytes.NewReader(msg))
			if err != nil || !bytes.Equal(streamed.ID, e.ID) {
				t.Errorf("ReadMessage: %v", err)
			}
		})
	}
}

func TestPaddingVectors(t *testing.T) {
	t.Parallel()
	var vs paddingVectors
	testvec.Load(t, "padding.json", &vs)
	for _, s := range vs.Sizes {
		if got := PaddedSize(s.ContentLen); got != s.PaddedLen {
			t.Errorf("PaddedSize(%d) = %d, want %d", s.ContentLen, got, s.PaddedLen)
		}
	}
	for _, v := range vs.Invalid {
		t.Run(v.Name, func(t *testing.T) {
			t.Parallel()
			if _, err := DecodeMessage(testvec.Hex(t, v.MessageHex)); !errors.Is(err, ErrWire) {
				t.Errorf("want ErrWire, got %v", err)
			}
		})
	}
}

func TestEncodeRejectsOversized(t *testing.T) {
	t.Parallel()
	// body {0: <1 MiB text>}
	text := bytes.Repeat([]byte("x"), MaxMessage)
	body := append([]byte{0xa1, 0x00, 0x7a, 0x00, 0x10, 0x00, 0x00}, text...)
	if _, err := EncodeMessage(&Envelope{T: TypeChatMsg, ID: make([]byte, IDLen), Body: body}); !errors.Is(err, ErrWire) {
		t.Errorf("want ErrWire, got %v", err)
	}
}

func FuzzDecodeMessage(f *testing.F) {
	f.Add([]byte{0, 0, 1, 0})
	f.Fuzz(func(t *testing.T, data []byte) {
		e, err := DecodeMessage(data)
		if err != nil {
			return
		}
		again, err := EncodeMessage(e)
		if err != nil || !bytes.Equal(again, data) {
			t.Fatalf("accepted input does not re-encode identically: %v", err)
		}
	})
}
