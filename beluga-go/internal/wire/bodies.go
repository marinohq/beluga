package wire

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fxamacker/cbor/v2"

	"github.com/marinohq/beluga/beluga-go/internal/cborx"
)

// Message type numbers added in P1 and 0.2.0 (spec/app-protocol.md §5). Types 3 and 4 were the 0.1.0 invite
// messages: retired and never reused (ADR 0012).
const (
	TypeInviteRedeem uint64 = 5
	TypeInviteResult uint64 = 6
	TypeHints        uint64 = 12
)

// Shared-folder message types (spec/app-protocol.md §5.4, ADR 0008).
const (
	TypeShareWalk    uint64 = 30
	TypeShareStat    uint64 = 31
	TypeShareReaddir uint64 = 32
	TypeShareEntries uint64 = 33
	TypeShareRead    uint64 = 34
	TypeShareError   uint64 = 35
)

// Profile message types (spec/app-protocol.md §5.5).
const (
	TypeProfile    uint64 = 40
	TypePictureGet uint64 = 41
	TypePicture    uint64 = 42
)

// SHARE_ERROR codes.
const (
	ShareNotShared uint64 = 1
	ShareNotFound  uint64 = 2
	ShareNotDir    uint64 = 3
	ShareIsDir     uint64 = 4
)

// Body limits (spec/app-protocol.md §5).
const (
	MaxHints     = 16
	MaxHintLen   = 256
	MaxText      = 16384
	MaxName      = 255
	MaxChunk     = 262144
	DefaultChunk = 61440
	MaxPath      = 1024
	MaxEntries   = 64
	// MaxDisplayName bounds the display names in the contact protocol, in UTF-8 bytes.
	MaxDisplayName = 64
	// MaxPicture bounds a profile picture, in bytes (§5.5).
	MaxPicture = 65536
	// PictureHashLen is the length of a profile picture's BLAKE3-256 hash.
	PictureHashLen = 32
)

// Body is a typed message body.
type Body interface {
	Type() uint64
	validate() error
}

// Ping and Pong carry a nonce.
type Ping struct {
	Nonce uint64 `cbor:"0,keyasint"`
}

// Pong answers a Ping.
type Pong struct {
	Nonce uint64 `cbor:"0,keyasint"`
}

// InviteRedeem presents an invite secret on /beluga/contact/0.2.0. Name is the invitee's display name, a
// suggestion for the inviter (may be empty).
type InviteRedeem struct {
	Secret []byte   `cbor:"0,keyasint"`
	Hints  []string `cbor:"1,keyasint"`
	Name   string   `cbor:"2,keyasint"`
}

// InviteResult answers an InviteRedeem. Name is the inviter's display name, sent only when OK.
type InviteResult struct {
	OK   bool   `cbor:"0,keyasint"`
	Name string `cbor:"1,keyasint"`
}

// Hints carries the sender's current addresses: the first message on every chat stream it opens (§5.2).
type Hints struct {
	Hints []string `cbor:"0,keyasint"`
}

// ChatMsg is one text message.
type ChatMsg struct {
	Text     string `cbor:"0,keyasint"`
	SentAtMS uint64 `cbor:"1,keyasint"`
}

// ChatAck acknowledges a ChatMsg by envelope id.
type ChatAck struct {
	AckedID []byte `cbor:"0,keyasint"`
}

// FileOffer starts a transfer.
type FileOffer struct {
	FileID    []byte `cbor:"0,keyasint"`
	Name      string `cbor:"1,keyasint"`
	Size      uint64 `cbor:"2,keyasint"`
	ChunkSize uint64 `cbor:"3,keyasint"`
	BLAKE3    []byte `cbor:"4,keyasint"`
}

// FileAccept answers a FileOffer.
type FileAccept struct {
	FileID []byte `cbor:"0,keyasint"`
	Accept bool   `cbor:"1,keyasint"`
}

// ChunkReq asks for one chunk.
type ChunkReq struct {
	FileID []byte `cbor:"0,keyasint"`
	Index  uint64 `cbor:"1,keyasint"`
}

// Chunk carries one chunk of file data.
type Chunk struct {
	FileID []byte `cbor:"0,keyasint"`
	Index  uint64 `cbor:"1,keyasint"`
	Data   []byte `cbor:"2,keyasint"`
}

// FileDone reports the receiver's verification result.
type FileDone struct {
	FileID []byte `cbor:"0,keyasint"`
	OK     bool   `cbor:"1,keyasint"`
}

// ShareWalk resolves a path in the owner's shared folder; the owner answers ShareStat.
type ShareWalk struct {
	Path string `cbor:"0,keyasint"`
}

// Entry is one file or directory in a shared folder. On the wire it is [name, dir, size, mtime].
type Entry struct {
	_     struct{} `cbor:",toarray"`
	Name  string
	Dir   bool
	Size  uint64
	MTime uint64
}

// ShareStat describes one entry; the root's name is empty.
type ShareStat struct {
	Name  string `cbor:"0,keyasint"`
	Dir   bool   `cbor:"1,keyasint"`
	Size  uint64 `cbor:"2,keyasint"`
	MTime uint64 `cbor:"3,keyasint"`
}

// ShareReaddir asks for up to 64 entries of a directory, starting at Offset.
type ShareReaddir struct {
	Path   string `cbor:"0,keyasint"`
	Offset uint64 `cbor:"1,keyasint"`
}

// ShareEntries answers ShareReaddir.
type ShareEntries struct {
	Entries []Entry `cbor:"0,keyasint"`
	More    bool    `cbor:"1,keyasint"`
}

// ShareRead asks for a file; the owner answers with a FileOffer and the stream continues as §5.3.
type ShareRead struct {
	Path string `cbor:"0,keyasint"`
}

// ShareError answers any share request that failed.
type ShareError struct {
	Code uint64 `cbor:"0,keyasint"`
}

// Profile is a contact's current display name and picture (§5.5). Portrait names a drawn Balu ("wave-3"); Picture is
// the BLAKE3-256 hash of an image, fetched with PictureGet. At most one of them is set; both empty means neither.
// Picture is never nil: an empty one is []byte{}.
type Profile struct {
	Version  uint64 `cbor:"0,keyasint"`
	Name     string `cbor:"1,keyasint"`
	Portrait string `cbor:"2,keyasint"`
	Picture  []byte `cbor:"3,keyasint"`
}

// PictureGet asks for the picture with this hash.
type PictureGet struct {
	Picture []byte `cbor:"0,keyasint"`
}

// PictureData answers PictureGet with the picture's bytes (PICTURE).
type PictureData struct {
	Data []byte `cbor:"0,keyasint"`
}

func (*Ping) Type() uint64         { return TypePing }
func (*Profile) Type() uint64      { return TypeProfile }
func (*PictureGet) Type() uint64   { return TypePictureGet }
func (*PictureData) Type() uint64  { return TypePicture }
func (*Pong) Type() uint64         { return TypePong }
func (*InviteRedeem) Type() uint64 { return TypeInviteRedeem }
func (*InviteResult) Type() uint64 { return TypeInviteResult }
func (*Hints) Type() uint64        { return TypeHints }
func (*ChatMsg) Type() uint64      { return TypeChatMsg }
func (*ChatAck) Type() uint64      { return TypeChatAck }
func (*FileOffer) Type() uint64    { return TypeFileOffer }
func (*FileAccept) Type() uint64   { return TypeFileAccept }
func (*ChunkReq) Type() uint64     { return TypeChunkReq }
func (*Chunk) Type() uint64        { return TypeChunk }
func (*FileDone) Type() uint64     { return TypeFileDone }
func (*ShareWalk) Type() uint64    { return TypeShareWalk }
func (*ShareStat) Type() uint64    { return TypeShareStat }
func (*ShareReaddir) Type() uint64 { return TypeShareReaddir }
func (*ShareEntries) Type() uint64 { return TypeShareEntries }
func (*ShareRead) Type() uint64    { return TypeShareRead }
func (*ShareError) Type() uint64   { return TypeShareError }

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrWire, fmt.Sprintf(format, a...))
}

func checkID(b []byte, what string) error {
	if len(b) != IDLen {
		return invalid("%s must be %d bytes", what, IDLen)
	}
	return nil
}

func checkText(s, what string, lo, hi int) error {
	if !utf8.ValidString(s) || len(s) < lo || len(s) > hi {
		return invalid("%s length must be %d..%d bytes", what, lo, hi)
	}
	return nil
}

// ValidFileName reports whether name is a plain base name (spec/app-protocol.md §5).
func ValidFileName(name string) bool {
	return name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00")
}

func (*Ping) validate() error { return nil }
func (*Pong) validate() error { return nil }

func checkHints(hints []string, lo int) error {
	if hints == nil || len(hints) < lo || len(hints) > MaxHints {
		return invalid("hints: expected an array of %d to %d", lo, MaxHints)
	}
	for _, h := range hints {
		if err := checkText(h, "hint", 1, MaxHintLen); err != nil {
			return err
		}
	}
	return nil
}

// ValidDisplayName reports whether name fits §5: 0-64 UTF-8 bytes, no control characters (C0, DEL, C1) and no
// bidirectional formatting characters, which could make a name display as something else.
func ValidDisplayName(name string) bool {
	if !utf8.ValidString(name) || len(name) > MaxDisplayName {
		return false
	}
	for _, r := range name {
		switch {
		case r < 0x20, r >= 0x7f && r <= 0x9f:
			return false
		case r == 0x061c, r == 0x200e, r == 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return false
		}
	}
	return true
}

func checkDisplayName(name string) error {
	if !ValidDisplayName(name) {
		return invalid("name: at most %d bytes, no control or bidi formatting characters", MaxDisplayName)
	}
	return nil
}

func (b *InviteRedeem) validate() error {
	if len(b.Secret) != 16 {
		return invalid("secret must be 16 bytes")
	}
	if err := checkHints(b.Hints, 0); err != nil {
		return err
	}
	return checkDisplayName(b.Name)
}

func (b *Hints) validate() error { return checkHints(b.Hints, 1) }

// String omits the secret so the body is safe to log.
func (b *InviteRedeem) String() string { return fmt.Sprintf("InviteRedeem(hints=%d)", len(b.Hints)) }

func (b *InviteResult) validate() error { return checkDisplayName(b.Name) }

func (b *ChatMsg) validate() error { return checkText(b.Text, "text", 1, MaxText) }

func (b *ChatAck) validate() error { return checkID(b.AckedID, "acked_id") }

func (b *FileOffer) validate() error {
	if err := checkID(b.FileID, "file_id"); err != nil {
		return err
	}
	if err := checkText(b.Name, "name", 1, MaxName); err != nil {
		return err
	}
	if !ValidFileName(b.Name) {
		return invalid("name must be a plain base name")
	}
	if b.ChunkSize < 1 || b.ChunkSize > MaxChunk {
		return invalid("chunk_size outside 1..%d", MaxChunk)
	}
	if len(b.BLAKE3) != 32 {
		return invalid("blake3 must be 32 bytes")
	}
	return nil
}

// Chunks is the number of chunks in the file.
func (b *FileOffer) Chunks() uint64 { return (b.Size + b.ChunkSize - 1) / b.ChunkSize }

// ChunkLen is the length of chunk i.
func (b *FileOffer) ChunkLen(i uint64) uint64 { return min(b.ChunkSize, b.Size-i*b.ChunkSize) }

func (b *FileAccept) validate() error { return checkID(b.FileID, "file_id") }
func (b *ChunkReq) validate() error   { return checkID(b.FileID, "file_id") }

func (b *Chunk) validate() error {
	if len(b.Data) > MaxChunk {
		return invalid("chunk data longer than %d", MaxChunk)
	}
	return checkID(b.FileID, "file_id")
}

// String omits file contents.
func (b *Chunk) String() string { return fmt.Sprintf("Chunk(index=%d, len=%d)", b.Index, len(b.Data)) }

func (b *FileDone) validate() error { return checkID(b.FileID, "file_id") }

// ValidSharePath reports whether p is empty (the root) or base names joined by "/" (§5.4).
func ValidSharePath(p string) bool {
	if !utf8.ValidString(p) || len(p) > MaxPath {
		return false
	}
	if p == "" {
		return true
	}
	for part := range strings.SplitSeq(p, "/") {
		if part == "" || len(part) > MaxName || !ValidFileName(part) {
			return false
		}
	}
	return true
}

func checkPath(p string) error {
	if !ValidSharePath(p) {
		return invalid("path must be empty or /-joined base names")
	}
	return nil
}

func checkEntryName(name string) error {
	if err := checkText(name, "name", 1, MaxName); err != nil {
		return err
	}
	if !ValidFileName(name) {
		return invalid("name must be a plain base name")
	}
	return nil
}

func (b *ShareWalk) validate() error    { return checkPath(b.Path) }
func (b *ShareReaddir) validate() error { return checkPath(b.Path) }
func (b *ShareRead) validate() error    { return checkPath(b.Path) }

func (b *ShareStat) validate() error {
	if b.Name == "" {
		return nil
	}
	return checkEntryName(b.Name)
}

func (b *ShareEntries) validate() error {
	if b.Entries == nil || len(b.Entries) > MaxEntries {
		return invalid("entries: expected an array of at most %d", MaxEntries)
	}
	for _, e := range b.Entries {
		if err := checkEntryName(e.Name); err != nil {
			return err
		}
	}
	return nil
}

func (b *ShareError) validate() error {
	if b.Code < ShareNotShared || b.Code > ShareIsDir {
		return invalid("code outside 1..4")
	}
	return nil
}

// ValidPortrait reports whether p is empty or "<pose>-<tint>": 1-16 lowercase ASCII letters, a hyphen, one digit.
func ValidPortrait(p string) bool {
	if p == "" {
		return true
	}
	pose, tint, ok := strings.Cut(p, "-")
	if !ok || len(pose) < 1 || len(pose) > 16 || len(tint) != 1 || tint[0] < '0' || tint[0] > '9' {
		return false
	}
	for _, r := range pose {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}

func (b *Profile) validate() error {
	if err := checkDisplayName(b.Name); err != nil {
		return err
	}
	if !ValidPortrait(b.Portrait) {
		return invalid("portrait must be empty or <pose>-<digit>")
	}
	if b.Picture == nil || (len(b.Picture) != 0 && len(b.Picture) != PictureHashLen) {
		return invalid("picture must be empty or %d bytes", PictureHashLen)
	}
	if b.Portrait != "" && len(b.Picture) != 0 {
		return invalid("portrait and picture are not both set")
	}
	return nil
}

func (b *PictureGet) validate() error {
	if len(b.Picture) != PictureHashLen {
		return invalid("picture must be %d bytes", PictureHashLen)
	}
	return nil
}

func (b *PictureData) validate() error {
	if len(b.Data) < 1 || len(b.Data) > MaxPicture {
		return invalid("data length must be 1..%d", MaxPicture)
	}
	if !PictureFormat(b.Data) {
		return invalid("data must be a JPEG, PNG or WebP image")
	}
	return nil
}

// String omits the picture's bytes.
func (b *PictureData) String() string { return fmt.Sprintf("PictureData(len=%d)", len(b.Data)) }

// PictureFormat reports whether data starts like a JPEG, PNG or WebP image.
func PictureFormat(data []byte) bool {
	switch {
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return true
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		return true
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return true
	}
	return false
}

var keyCount = map[uint64]int{
	TypePing: 1, TypePong: 1, TypeInviteRedeem: 3, TypeInviteResult: 2, TypeHints: 1, TypeChatMsg: 2, TypeChatAck: 1,
	TypeFileOffer: 5, TypeFileOffer3: 9, TypeFileAccept: 2, TypeChunkReq: 2, TypeChunk: 3, TypeFileDone: 2,
	TypeText: 4, TypeReact: 3, TypeEdit: 3, TypeDelete: 2, TypeRead: 1, TypeSticker: 5,
	TypeShareWalk: 1, TypeShareStat: 4, TypeShareReaddir: 2, TypeShareEntries: 2, TypeShareRead: 1, TypeShareError: 1,
	TypeProfile: 4, TypePictureGet: 1, TypePicture: 1,
}

func newBody(t uint64) Body {
	switch t {
	case TypePing:
		return &Ping{}
	case TypePong:
		return &Pong{}
	case TypeInviteRedeem:
		return &InviteRedeem{}
	case TypeInviteResult:
		return &InviteResult{}
	case TypeHints:
		return &Hints{}
	case TypeChatMsg:
		return &ChatMsg{}
	case TypeChatAck:
		return &ChatAck{}
	case TypeText:
		return &Text{}
	case TypeReact:
		return &React{}
	case TypeEdit:
		return &Edit{}
	case TypeDelete:
		return &Delete{}
	case TypeRead:
		return &Read{}
	case TypeSticker:
		return &Sticker{}
	case TypeFileOffer:
		return &FileOffer{}
	case TypeFileOffer3:
		return &FileOffer3{}
	case TypeFileAccept:
		return &FileAccept{}
	case TypeChunkReq:
		return &ChunkReq{}
	case TypeChunk:
		return &Chunk{}
	case TypeFileDone:
		return &FileDone{}
	case TypeShareWalk:
		return &ShareWalk{}
	case TypeShareStat:
		return &ShareStat{}
	case TypeShareReaddir:
		return &ShareReaddir{}
	case TypeShareEntries:
		return &ShareEntries{}
	case TypeShareRead:
		return &ShareRead{}
	case TypeShareError:
		return &ShareError{}
	case TypeProfile:
		return &Profile{}
	case TypePictureGet:
		return &PictureGet{}
	case TypePicture:
		return &PictureData{}
	}
	return nil
}

// ParseBody decodes and validates the body of e. Unknown types and any key set other than the
// spec's exact keys are rejected.
func ParseBody(e *Envelope) (Body, error) {
	b := newBody(e.T)
	if b == nil {
		return nil, invalid("unknown message type %d", e.T)
	}
	var keys map[uint64]cbor.RawMessage
	if err := cborx.Unmarshal(e.Body, &keys); err != nil {
		return nil, invalid("body: %v", err)
	}
	n := keyCount[e.T]
	if len(keys) != n {
		return nil, invalid("body: expected %d keys", n)
	}
	for k := range keys {
		if k >= uint64(n) { //nolint:gosec // n is a small constant
			return nil, invalid("body: unexpected key %d", k)
		}
	}
	if err := cborx.Unmarshal(e.Body, b); err != nil {
		return nil, invalid("body: %v", err)
	}
	if err := b.validate(); err != nil {
		return nil, err
	}
	return b, nil
}

// Expect decodes e as the body type T, failing on any other message type.
func Expect[T any, P interface {
	*T
	Body
}](e *Envelope) (P, error) {
	var zero T
	want := P(&zero).Type()
	if e.T != want {
		return nil, invalid("expected type %d, got %d", want, e.T)
	}
	b, err := ParseBody(e)
	if err != nil {
		return nil, err
	}
	return b.(P), nil
}

// NewEnvelope wraps b in an envelope with a fresh random id.
func NewEnvelope(b Body) (*Envelope, error) {
	id := make([]byte, IDLen)
	if _, err := rand.Read(id); err != nil {
		return nil, fmt.Errorf("wire: random id: %w", err)
	}
	return EnvelopeWithID(b, id)
}

// EnvelopeWithID wraps b in an envelope with the given id.
func EnvelopeWithID(b Body, id []byte) (*Envelope, error) {
	if err := b.validate(); err != nil {
		return nil, err
	}
	body, err := cborx.Marshal(b)
	if err != nil {
		return nil, fmt.Errorf("wire: encode body: %w", err)
	}
	return &Envelope{V: Version, T: b.Type(), ID: slices.Clone(id), Body: body}, nil
}
