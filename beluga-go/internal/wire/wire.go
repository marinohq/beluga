package wire

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/fxamacker/cbor/v2"

	"github.com/marinohq/beluga/beluga-go/internal/cborx"
)

// Protocol constants (spec/app-protocol.md §2-3).
const (
	Version    = 0
	IDLen      = 16
	MaxMessage = 1 << 20
	lenPrefix  = 4
	padPrefix  = 2
)

// Buckets are the canonical padded sizes; above the last one, sizes round up to multiples of it.
var Buckets = [...]int{256, 1024, 4096, 16384, 65536}

// ErrWire reports malformed or non-canonical wire data.
var ErrWire = errors.New("wire: invalid")

// Message types (spec/app-protocol.md §5).
const (
	TypePing       uint64 = 1
	TypePong       uint64 = 2
	TypeChatMsg    uint64 = 10
	TypeChatAck    uint64 = 11
	TypeFileOffer  uint64 = 20
	TypeFileAccept uint64 = 21
	TypeChunkReq   uint64 = 22
	TypeChunk      uint64 = 23
	TypeFileDone   uint64 = 24
)

// Envelope is the outer message. Body holds the type-specific CBOR map as raw bytes.
type Envelope struct {
	V    uint64          `cbor:"0,keyasint"`
	T    uint64          `cbor:"1,keyasint"`
	ID   []byte          `cbor:"2,keyasint"`
	Body cbor.RawMessage `cbor:"3,keyasint"`
}

func (e *Envelope) validate() error {
	if len(e.ID) != IDLen {
		return fmt.Errorf("%w: id must be %d bytes", ErrWire, IDLen)
	}
	if err := cborx.CheckCanonicalMap(e.Body); err != nil {
		return fmt.Errorf("%w: body: %w", ErrWire, err)
	}
	return nil
}

// EncodeEnvelope returns the deterministic CBOR encoding of e.
func EncodeEnvelope(e *Envelope) ([]byte, error) {
	if err := e.validate(); err != nil {
		return nil, err
	}
	return cborx.Marshal(e)
}

// DecodeEnvelope parses and validates deterministic envelope CBOR.
func DecodeEnvelope(data []byte) (*Envelope, error) {
	var e Envelope
	if err := cborx.Unmarshal(data, &e); err != nil {
		return nil, fmt.Errorf("%w: envelope: %w", ErrWire, err)
	}
	if err := e.validate(); err != nil {
		return nil, err
	}
	return &e, nil
}

// PaddedSize is the canonical padded length for contentLen = 2 + len(envelope CBOR).
func PaddedSize(contentLen int) int {
	for _, b := range Buckets {
		if contentLen <= b {
			return b
		}
	}
	last := Buckets[len(Buckets)-1]
	return (contentLen + last - 1) / last * last
}

// Pad returns pad_len:u16be || envelopeCBOR || zero padding.
func Pad(envelopeCBOR []byte) []byte {
	total := PaddedSize(padPrefix + len(envelopeCBOR))
	out := make([]byte, total)
	binary.BigEndian.PutUint16(out, uint16(total-padPrefix-len(envelopeCBOR))) //nolint:gosec // < 65536 by construction
	copy(out[padPrefix:], envelopeCBOR)
	return out
}

// Unpad validates padding (zero bytes, canonical bucket) and returns the content.
func Unpad(padded []byte) ([]byte, error) {
	if len(padded) < padPrefix {
		return nil, fmt.Errorf("%w: padded too short", ErrWire)
	}
	padLen := int(binary.BigEndian.Uint16(padded))
	if padLen > len(padded)-padPrefix {
		return nil, fmt.Errorf("%w: pad_len exceeds payload", ErrWire)
	}
	end := len(padded) - padLen
	for _, b := range padded[end:] {
		if b != 0 {
			return nil, fmt.Errorf("%w: non-zero padding", ErrWire)
		}
	}
	content := padded[padPrefix:end]
	if len(padded) != PaddedSize(padPrefix+len(content)) {
		return nil, fmt.Errorf("%w: non-canonical bucket", ErrWire)
	}
	return content, nil
}

// EncodeMessage returns len:u32be || padded.
func EncodeMessage(e *Envelope) ([]byte, error) {
	env, err := EncodeEnvelope(e)
	if err != nil {
		return nil, err
	}
	padded := Pad(env)
	if len(padded) > MaxMessage {
		return nil, fmt.Errorf("%w: message exceeds 1 MiB", ErrWire)
	}
	out := make([]byte, lenPrefix, lenPrefix+len(padded))
	binary.BigEndian.PutUint32(out, uint32(len(padded))) //nolint:gosec // bounded by MaxMessage
	return append(out, padded...), nil
}

// DecodeMessage decodes exactly one message with no trailing bytes.
func DecodeMessage(data []byte) (*Envelope, error) {
	if len(data) < lenPrefix {
		return nil, fmt.Errorf("%w: message too short", ErrWire)
	}
	n := binary.BigEndian.Uint32(data)
	if n > MaxMessage {
		return nil, fmt.Errorf("%w: message exceeds 1 MiB", ErrWire)
	}
	if uint64(len(data)) != lenPrefix+uint64(n) {
		return nil, fmt.Errorf("%w: length mismatch", ErrWire)
	}
	content, err := Unpad(data[lenPrefix:])
	if err != nil {
		return nil, err
	}
	return DecodeEnvelope(content)
}

// ReadMessage reads one message from r, checking the size before allocating.
func ReadMessage(r io.Reader) (*Envelope, error) {
	var head [lenPrefix]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n > MaxMessage {
		return nil, fmt.Errorf("%w: message exceeds 1 MiB", ErrWire)
	}
	padded := make([]byte, n)
	if _, err := io.ReadFull(r, padded); err != nil {
		return nil, err
	}
	content, err := Unpad(padded)
	if err != nil {
		return nil, err
	}
	return DecodeEnvelope(content)
}

// WriteMessage encodes e and writes it to w.
func WriteMessage(w io.Writer, e *Envelope) error {
	msg, err := EncodeMessage(e)
	if err != nil {
		return err
	}
	_, err = w.Write(msg)
	return err
}
