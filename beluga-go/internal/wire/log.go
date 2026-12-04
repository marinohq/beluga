package wire

import (
	"github.com/marinohq/beluga/beluga-go/internal/cborx"
)

// Chat 0.3.0, the conversation log (spec/app-protocol.md §5.6). CHAT_MSG (10) is 0.2.0's message; on 0.3.0 a
// message is TEXT or STICKER, and the other events point at one by its envelope id (or a FILE_OFFER file_id).
const (
	TypeText    uint64 = 13
	TypeReact   uint64 = 14
	TypeEdit    uint64 = 15
	TypeDelete  uint64 = 16
	TypeRead    uint64 = 17
	TypeSticker uint64 = 18
)

// Limits of the conversation log's bodies (spec §5).
const (
	MaxEmoji   = 32
	MaxSticker = 65535 // pack and index
	// MaxLamport keeps every Lamport value exact in every client's numbers (JavaScript).
	MaxLamport = 1<<53 - 1
)

// OptID is an id that may be absent: on the wire a byte string of 0 or 16 bytes, never null.
type OptID []byte

// MarshalCBOR writes an absent id as an empty byte string.
func (o OptID) MarshalCBOR() ([]byte, error) {
	if o == nil {
		return cborx.Marshal([]byte{})
	}
	return cborx.Marshal([]byte(o))
}

// UnmarshalCBOR accepts a byte string only.
func (o *OptID) UnmarshalCBOR(data []byte) error {
	if len(data) == 0 || data[0]>>5 != 2 { // major type 2: byte string
		return invalid("expected bytes")
	}
	var b []byte
	if err := cborx.Unmarshal(data, &b); err != nil {
		return invalid("%v", err)
	}
	*o = b
	return nil
}

// Text is one text message, possibly a reply.
type Text struct {
	Text     string `cbor:"0,keyasint"`
	SentAtMS uint64 `cbor:"1,keyasint"`
	ReplyTo  OptID  `cbor:"2,keyasint"`
	Lamport  uint64 `cbor:"3,keyasint"`
}

// React sets (or, with an empty Emoji, removes) the sender's one reaction to a message.
type React struct {
	Target  []byte `cbor:"0,keyasint"`
	Emoji   string `cbor:"1,keyasint"`
	Lamport uint64 `cbor:"2,keyasint"`
}

// Edit replaces the text of one of the sender's own messages.
type Edit struct {
	Target  []byte `cbor:"0,keyasint"`
	Text    string `cbor:"1,keyasint"`
	Lamport uint64 `cbor:"2,keyasint"`
}

// Delete asks the contact to delete one of the sender's own messages.
type Delete struct {
	Target  []byte `cbor:"0,keyasint"`
	Lamport uint64 `cbor:"1,keyasint"`
}

// Read says the sender has read the conversation up to Lamport. Sent only between two people who turned read
// receipts on.
type Read struct {
	Lamport uint64 `cbor:"0,keyasint"`
}

// Sticker is a message made of one sticker; pack 0 is the built-in pack.
type Sticker struct {
	Pack     uint64 `cbor:"0,keyasint"`
	Index    uint64 `cbor:"1,keyasint"`
	ReplyTo  OptID  `cbor:"2,keyasint"`
	SentAtMS uint64 `cbor:"3,keyasint"`
	Lamport  uint64 `cbor:"4,keyasint"`
}

func (*Text) Type() uint64    { return TypeText }
func (*React) Type() uint64   { return TypeReact }
func (*Edit) Type() uint64    { return TypeEdit }
func (*Delete) Type() uint64  { return TypeDelete }
func (*Read) Type() uint64    { return TypeRead }
func (*Sticker) Type() uint64 { return TypeSticker }

func checkLamport(n uint64) error {
	if n < 1 || n > MaxLamport {
		return invalid("lamport outside 1..2^53-1")
	}
	return nil
}

func checkReplyTo(b OptID) error {
	if len(b) != 0 && len(b) != IDLen {
		return invalid("reply_to must be 0 or %d bytes", IDLen)
	}
	return nil
}

func (b *Text) validate() error {
	if err := checkText(b.Text, "text", 1, MaxText); err != nil {
		return err
	}
	if err := checkReplyTo(b.ReplyTo); err != nil {
		return err
	}
	return checkLamport(b.Lamport)
}

func (b *React) validate() error {
	if err := checkID(b.Target, "target"); err != nil {
		return err
	}
	if len(b.Emoji) > MaxEmoji || !ValidDisplayName(b.Emoji) {
		return invalid("emoji: at most %d bytes, no control or bidi formatting characters", MaxEmoji)
	}
	return checkLamport(b.Lamport)
}

func (b *Edit) validate() error {
	if err := checkID(b.Target, "target"); err != nil {
		return err
	}
	if err := checkText(b.Text, "text", 1, MaxText); err != nil {
		return err
	}
	return checkLamport(b.Lamport)
}

func (b *Delete) validate() error {
	if err := checkID(b.Target, "target"); err != nil {
		return err
	}
	return checkLamport(b.Lamport)
}

func (b *Read) validate() error { return checkLamport(b.Lamport) }

func (b *Sticker) validate() error {
	if b.Pack > MaxSticker || b.Index > MaxSticker {
		return invalid("pack and index at most %d", MaxSticker)
	}
	if err := checkReplyTo(b.ReplyTo); err != nil {
		return err
	}
	return checkLamport(b.Lamport)
}
