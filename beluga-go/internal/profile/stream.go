package profile

import (
	"bytes"
	"errors"
	"io"

	"lukechampine.com/blake3"

	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// ErrPicture means a picture that doesn't match its hash or fails Check.
var ErrPicture = errors.New("profile: the picture doesn't match its hash")

// Send writes p on a stream this node opened and answers one PICTURE_GET for p's picture with picture(), the
// picture's bytes (spec §5.5). The receiver may also just close the stream: then Send returns nil.
func Send(rw io.ReadWriter, p *wire.Profile, picture func() []byte) error {
	env, err := wire.NewEnvelope(p)
	if err != nil {
		return err
	}
	if err := wire.WriteMessage(rw, env); err != nil {
		return err
	}
	if len(p.Picture) == 0 {
		return nil
	}
	env, err = wire.ReadMessage(rw)
	if errors.Is(err, io.EOF) {
		return nil // it has the picture already
	}
	if err != nil {
		return err
	}
	get, err := wire.Expect[wire.PictureGet](env)
	if err != nil {
		return err
	}
	data := picture()
	if !bytes.Equal(get.Picture, p.Picture) || len(data) == 0 {
		return errors.New("profile: asked for another picture")
	}
	env, err = wire.NewEnvelope(&wire.PictureData{Data: data})
	if err != nil {
		return err
	}
	return wire.WriteMessage(rw, env)
}

// Receive reads the PROFILE a contact sent on a stream it opened. need reports whether this node wants the picture
// (it is newer than the last profile seen and not in the store yet); then Receive fetches it, checks its hash and
// its header (Check) and returns it with the profile.
func Receive(rw io.ReadWriter, need func(*wire.Profile) bool) (*wire.Profile, []byte, error) {
	env, err := wire.ReadMessage(rw)
	if err != nil {
		return nil, nil, err
	}
	p, err := wire.Expect[wire.Profile](env)
	if err != nil {
		return nil, nil, err
	}
	if len(p.Picture) == 0 || !need(p) {
		return p, nil, nil
	}
	env, err = wire.NewEnvelope(&wire.PictureGet{Picture: p.Picture})
	if err != nil {
		return nil, nil, err
	}
	if err := wire.WriteMessage(rw, env); err != nil {
		return nil, nil, err
	}
	env, err = wire.ReadMessage(rw)
	if err != nil {
		return nil, nil, err
	}
	pic, err := wire.Expect[wire.PictureData](env)
	if err != nil {
		return nil, nil, err
	}
	if sum := blake3.Sum256(pic.Data); !bytes.Equal(sum[:], p.Picture) || Check(pic.Data) != nil {
		return nil, nil, ErrPicture
	}
	return p, pic.Data, nil
}
