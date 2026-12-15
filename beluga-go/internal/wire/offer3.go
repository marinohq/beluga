package wire

import (
	"fmt"
	"strings"
)

// TypeFileOffer3 is FILE_OFFER on /beluga/filex/0.3.0 (spec/app-protocol.md §5.7, ADR 0020).
const TypeFileOffer3 uint64 = 25

// What kind of file an offer says it is (FILE_OFFER (0.3) kind).
const (
	KindFile  uint64 = 0
	KindImage uint64 = 1
	KindVoice uint64 = 2
	KindVideo uint64 = 3
)

// Limits of FILE_OFFER (0.3) (spec/app-protocol.md §5).
const (
	MaxMime       = 127
	MaxThumb      = 8192
	MaxDurationMS = 86_400_000
)

// Media is what a 0.3.0 offer says about its file. All of it is a hint from the sender: a receiver decides how to
// show a file from its own reading of the bytes.
type Media struct {
	Kind       uint64
	Mime       string
	DurationMS uint64
	Thumb      []byte
}

// FileOffer3 is the 0.3.0 offer: the 0.2.0 fields and Media.
type FileOffer3 struct {
	FileID     []byte `cbor:"0,keyasint"`
	Name       string `cbor:"1,keyasint"`
	Size       uint64 `cbor:"2,keyasint"`
	ChunkSize  uint64 `cbor:"3,keyasint"`
	BLAKE3     []byte `cbor:"4,keyasint"`
	Kind       uint64 `cbor:"5,keyasint"`
	Mime       string `cbor:"6,keyasint"`
	DurationMS uint64 `cbor:"7,keyasint"`
	Thumb      []byte `cbor:"8,keyasint"`
}

func (*FileOffer3) Type() uint64 { return TypeFileOffer3 }

// NewFileOffer3 is o with m, as a 0.3.0 offer.
func NewFileOffer3(o *FileOffer, m Media) *FileOffer3 {
	thumb := m.Thumb
	if thumb == nil {
		thumb = []byte{} // never null on the wire
	}
	return &FileOffer3{
		FileID: o.FileID, Name: o.Name, Size: o.Size, ChunkSize: o.ChunkSize, BLAKE3: o.BLAKE3,
		Kind: m.Kind, Mime: m.Mime, DurationMS: m.DurationMS, Thumb: thumb,
	}
}

// Split is the offer's 0.2.0 fields and its Media.
func (b *FileOffer3) Split() (*FileOffer, Media) {
	return &FileOffer{FileID: b.FileID, Name: b.Name, Size: b.Size, ChunkSize: b.ChunkSize, BLAKE3: b.BLAKE3},
		Media{Kind: b.Kind, Mime: b.Mime, DurationMS: b.DurationMS, Thumb: b.Thumb}
}

// OfferBody is the offer to send: the 0.3.0 one when m is set, the 0.2.0 one otherwise.
func OfferBody(o *FileOffer, m *Media) Body {
	if m == nil {
		return o
	}
	return NewFileOffer3(o, *m)
}

// IsOffer reports whether t is a FILE_OFFER of either version.
func IsOffer(t uint64) bool { return t == TypeFileOffer || t == TypeFileOffer3 }

// ReadOffer decodes a FILE_OFFER of either version: Media is nil for a 0.2.0 offer.
func ReadOffer(env *Envelope) (*FileOffer, *Media, error) {
	if env.T == TypeFileOffer3 {
		b, err := Expect[FileOffer3](env)
		if err != nil {
			return nil, nil, err
		}
		o, m := b.Split()
		return o, &m, nil
	}
	o, err := Expect[FileOffer](env)
	return o, nil, err
}

// ValidMime reports whether s is empty or a media type as FILE_OFFER (0.3) allows it: type/subtype of lowercase
// ASCII letters, digits and + - . on both sides of one slash.
func ValidMime(s string) bool {
	if s == "" {
		return true
	}
	if len(s) < 3 || len(s) > MaxMime {
		return false
	}
	typ, sub, ok := strings.Cut(s, "/")
	if !ok || typ == "" || sub == "" {
		return false
	}
	for _, part := range []string{typ, sub} {
		for _, c := range []byte(part) {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '+' && c != '-' && c != '.' {
				return false
			}
		}
	}
	return true
}

func (b *FileOffer3) validate() error {
	o, _ := b.Split()
	if err := o.validate(); err != nil {
		return err
	}
	if b.Kind > KindVideo {
		return invalid("kind outside 0..3")
	}
	if !ValidMime(b.Mime) {
		return invalid("mime must be empty or type/subtype")
	}
	if b.DurationMS > MaxDurationMS {
		return invalid("duration_ms above %d", MaxDurationMS)
	}
	if b.Thumb == nil {
		return invalid("thumb must be a byte string")
	}
	if len(b.Thumb) > MaxThumb {
		return invalid("thumb longer than %d", MaxThumb)
	}
	if len(b.Thumb) > 0 && !PictureFormat(b.Thumb) {
		return invalid("thumb must be a JPEG, PNG or WebP image")
	}
	return nil
}

// String omits the preview's bytes.
func (b *FileOffer3) String() string {
	return fmt.Sprintf("FileOffer3(name=%q, size=%d, kind=%d, thumb=%d bytes)", b.Name, b.Size, b.Kind, len(b.Thumb))
}
