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

// SendWithID sends a message under a fixed envelope ID: a retry of a pending message reuses its ID, so the
// receiver records it once (spec §5.2).
func SendWithID(rw io.ReadWriter, id []byte, msg *wire.ChatMsg) error {
	env, err := wire.EnvelopeWithID(msg, id)
	if err != nil {
		return err
	}
	return SendEnvelope(rw, env)
}

// SendEnvelope writes a CHAT_MSG envelope and waits for its CHAT_ACK.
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

// Serve receives messages until the peer closes the stream, acknowledging each one after onMessage returns nil. If
// onMessage fails (the message couldn't be recorded), Serve returns that error without the ACK: the sender keeps
// the message pending and sends it again (spec §5.2), instead of believing it was delivered. A HINTS message may
// come first; onHints (if not nil) gets it.
func Serve(rw io.ReadWriter, onMessage func(id []byte, msg *wire.ChatMsg) error, onHints func(hints []string)) error {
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
		msg, err := wire.Expect[wire.ChatMsg](env)
		if err != nil {
			return err
		}
		if err := onMessage(env.ID, msg); err != nil {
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
