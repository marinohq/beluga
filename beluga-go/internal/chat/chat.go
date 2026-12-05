package chat

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// ErrWrongAck is returned when the peer acknowledges a different message.
var ErrWrongAck = errors.New("chat: ack for a different message")

// SendHints tells the contact where this node is now: the first message on every chat stream a node opens
// (spec §5.2). It has no reply. Nothing is sent when there are no hints.
func SendHints(w io.Writer, hints []string) error {
	if len(hints) == 0 {
		return nil
	}
	env, err := wire.NewEnvelope(&wire.Hints{Hints: hints[:min(len(hints), wire.MaxHints)]})
	if err != nil {
		return err
	}
	return wire.WriteMessage(w, env)
}

// Send writes one CHAT_MSG and waits for its CHAT_ACK. The caller sets the stream deadline.
func Send(rw io.ReadWriter, text string) ([]byte, *wire.ChatMsg, error) {
	msg := &wire.ChatMsg{Text: text, SentAtMS: uint64(time.Now().UnixMilli())} //nolint:gosec // clock is after 1970
	env, err := wire.NewEnvelope(msg)
	if err != nil {
		return nil, nil, err
	}
	if err := SendEnvelope(rw, env); err != nil {
		return nil, nil, err
	}
	return env.ID, msg, nil
}

// SendWithID sends a message or event under a fixed envelope ID and waits for its CHAT_ACK: a retry of a pending
// one reuses its ID, so the receiver records it once (spec §5.2).
func SendWithID(rw io.ReadWriter, id []byte, msg wire.Body) error {
	env, err := wire.EnvelopeWithID(msg, id)
	if err != nil {
		return err
	}
	return SendEnvelope(rw, env)
}

// SendEnvelope writes a message or event envelope and waits for its CHAT_ACK.
func SendEnvelope(rw io.ReadWriter, env *wire.Envelope) error {
	if err := wire.WriteMessage(rw, env); err != nil {
		return fmt.Errorf("chat: send: %w", err)
	}
	reply, err := wire.ReadMessage(rw)
	if err != nil {
		return fmt.Errorf("chat: read ack: %w", err)
	}
	ack, err := wire.Expect[wire.ChatAck](reply)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(ack.AckedID, env.ID) != 1 {
		return ErrWrongAck
	}
	return nil
}

// Serve receives 0.2.0 messages (CHAT_MSG) until the peer closes the stream. See ServeLog.
func Serve(rw io.ReadWriter, onMessage func(id []byte, msg *wire.ChatMsg) error, onHints func(hints []string)) error {
	return ServeLog(rw, false, func(id []byte, b wire.Body) error { return onMessage(id, b.(*wire.ChatMsg)) }, onHints)
}

// logTypes are what a 0.3.0 stream carries after HINTS (spec §5.6). CHAT_MSG is 0.2.0's and closes it.
var logTypes = map[uint64]bool{
	wire.TypeText: true, wire.TypeReact: true, wire.TypeEdit: true, wire.TypeDelete: true, wire.TypeRead: true,
	wire.TypeSticker: true,
}

// ServeLog receives messages and events until the peer closes the stream, acknowledging each one after onBody
// returns nil. A 0.2.0 stream (log false) carries CHAT_MSG, a 0.3.0 one the conversation log's types; anything else
// closes it. If onBody fails (it couldn't be recorded), ServeLog returns that error without the ACK: the sender
// keeps it pending and sends it again (spec §5.2), instead of believing it was delivered. A HINTS message may come
// first; onHints (if not nil) gets it.
func ServeLog(rw io.ReadWriter, log bool, onBody func(id []byte, b wire.Body) error, onHints func(hints []string)) error {
	for first := true; ; first = false {
		env, err := wire.ReadMessage(rw)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("chat: read: %w", err)
		}
		if first && env.T == wire.TypeHints {
			h, err := wire.Expect[wire.Hints](env)
			if err != nil {
				return err
			}
			if onHints != nil {
				onHints(h.Hints)
			}
			continue
		}
		if log != logTypes[env.T] || (!log && env.T != wire.TypeChatMsg) {
			return fmt.Errorf("chat: message type %d on this version: %w", env.T, wire.ErrWire)
		}
		b, err := wire.ParseBody(env)
		if err != nil {
			return err
		}
		if err := onBody(env.ID, b); err != nil {
			return fmt.Errorf("chat: not recorded, not acknowledged: %w", err)
		}
		ack, err := wire.NewEnvelope(&wire.ChatAck{AckedID: env.ID})
		if err != nil {
			return err
		}
		if err := wire.WriteMessage(rw, ack); err != nil {
			return fmt.Errorf("chat: ack: %w", err)
		}
	}
}
