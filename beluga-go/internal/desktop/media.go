package desktop

import (
	"errors"
	"image"
	_ "image/gif"  // headers for pixels()
	_ "image/jpeg" // idem
	_ "image/png"  // idem
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// File items (spec/local-api.md "file item"): the page shows files in the conversation, but it never sees a path.
// It names a file by contact and message ID; the service remembers where each one is, from the history and events
// it has passed on, and serves pictures to the webview from MediaPrefix.

// MediaPrefix is the asset route for pictures: MediaPrefix + "{contact}/{message id}".
const MediaPrefix = "/media/"

// MaxPreview is the largest picture shown inline (bytes); bigger ones get a file bubble.
const MaxPreview = 50 << 20

// MaxPixels bounds a picture's width × height before the webview may decode it: a small file can claim a huge
// canvas (a decompression bomb), and contacts' pictures arrive without a click.
const MaxPixels = 40_000_000

var idRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// previewable are the media types the webview decodes as a picture. SVG is never one: it is a document that can
// carry scripts and external references, so it gets a file bubble.
var previewable = map[string]bool{"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true}

// playable are the video types the webview plays inline, on a click (the page asks for nothing before that). By
// their bytes too: Go's sniffer knows MP4 (ftyp) and WebM (EBML with the webm doctype).
var playable = map[string]bool{"video/mp4": true, "video/webm": true}

// MaxVideo is the largest video played inline (bytes); bigger ones get a file bubble.
const MaxVideo = 4 << 30

type fileRef struct{ path, mime string }

// files remembers file items by contact + "/" + message ID.
type files struct {
	mu sync.Mutex
	m  map[string]fileRef // guarded by mu
}

func (f *files) put(key string, r fileRef) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.m == nil {
		f.m = map[string]fileRef{}
	}
	f.m[key] = r
}

// drop forgets a removed contact's files.
func (f *files) drop(short string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k := range f.m {
		if strings.HasPrefix(k, short+"/") {
			delete(f.m, k)
		}
	}
}

func (f *files) get(key string) (fileRef, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.m[key]
	return r, ok
}

// track cleans a message for the page: the text, and for a file item the name, and it drops the path after
// remembering it. Image is set when the page may ask MediaPrefix for the picture.
func (s *Service) track(m *client.Message) {
	m.Text = client.Clean(m.Text, true)
	if !idRe.MatchString(m.ReplyTo) {
		m.ReplyTo = ""
	}
	if r := m.Reactions; r != nil {
		r.Mine, r.Theirs = cleanName(r.Mine), cleanName(r.Theirs)
		if r.Mine == "" && r.Theirs == "" {
			m.Reactions = nil
		}
	}
	if m.Lamport < 0 {
		m.Lamport = 0
	}
	f := m.File
	if f == nil {
		return
	}
	f.Name = client.Clean(f.Name, false)
	f.Image, f.Video = false, false
	if f.Path != "" && shortRe.MatchString(m.Contact) && idRe.MatchString(m.ID) {
		s.files.put(m.Contact+"/"+m.ID, fileRef{path: f.Path, mime: f.Mime})
		f.Image = previewable[f.Mime] && f.Size > 0 && f.Size <= MaxPreview
		f.Video = playable[f.Mime] && f.Size > 0 && f.Size <= MaxVideo
	}
	f.Path = ""
}

func (s *Service) lookup(short, id string) (fileRef, error) {
	if !shortRe.MatchString(short) || !idRe.MatchString(id) {
		return fileRef{}, errors.New("not a file")
	}
	r, ok := s.files.get(short + "/" + id)
	if !ok {
		return fileRef{}, errors.New("that file isn't known")
	}
	return r, nil
}

// ShowFile opens the folder holding a file item's file, with the file selected. It never opens the file itself.
func (s *Service) ShowFile(short, id string) error {
	r, err := s.lookup(short, id)
	if err != nil {
		return err
	}
	if _, err := os.Stat(r.path); err != nil {
		return errors.New("the file is no longer there")
	}
	if s.OpenFolder == nil {
		return errors.New("can't open folders here")
	}
	return s.OpenFolder(r.path)
}

// RetryFile sends a failed file item again and returns at once, like SendFiles; a failure is a file.error event.
func (s *Service) RetryFile(short, id string) error {
	if !shortRe.MatchString(short) || !idRe.MatchString(id) {
		return errors.New("not a file")
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if err := client.LongCall(s.API, "file.retry", map[string]any{"contact": short, "id": id}, nil); err != nil {
			s.Emit(EventName, Event{Type: "file.error", Short: short, Error: client.Clean(err.Error(), false)})
		}
	}()
	return nil
}

// Media serves the picture or video of a file item at MediaPrefix + "{contact}/{id}" to the webview: only files the page was
// told about, only when their bytes are one of the previewable picture types (checked, not trusted from the name),
// and with headers that keep the webview from treating them as anything else.
func (s *Service) Media(w http.ResponseWriter, r *http.Request) {
	short, id, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, MediaPrefix), "/")
	ref, err := s.lookup(short, id)
	if err != nil || !previewable[ref.mime] && !playable[ref.mime] {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(ref.path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	kind := http.DetectContentType(head[:n])
	switch {
	case previewable[kind] && previewable[ref.mime] && fi.Size() <= MaxPreview:
		if px, ok := pixels(f, kind); !ok || px > MaxPixels {
			http.NotFound(w, r)
			return
		}
	case playable[kind] && playable[ref.mime] && fi.Size() <= MaxVideo:
		// Played by the webview's media stack on a click; ServeContent answers its range requests.
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			http.NotFound(w, r)
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// pixels reads a picture's width × height from its header (no decoding of the image data).
func pixels(f io.ReadSeeker, kind string) (int64, bool) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, false
	}
	defer func() { _, _ = f.Seek(0, io.SeekStart) }()
	if kind == "image/webp" {
		w, h, ok := webpSize(f)
		return int64(w) * int64(h), ok
	}
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, false
	}
	return int64(cfg.Width) * int64(cfg.Height), true
}

// webpSize reads a WebP's canvas size from its first chunk (VP8, VP8L or VP8X), per the WebP container spec.
func webpSize(r io.Reader) (w, h int, ok bool) {
	b := make([]byte, 30)
	if _, err := io.ReadFull(r, b); err != nil || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, false
	}
	switch string(b[12:16]) {
	case "VP8X": // 24-bit canvas width-1 and height-1, little endian, at 24 and 27
		w = 1 + (int(b[24]) | int(b[25])<<8 | int(b[26])<<16)
		h = 1 + (int(b[27]) | int(b[28])<<8 | int(b[29])<<16)
	case "VP8L": // signature 0x2f, then 14-bit width-1 and height-1
		if b[20] != 0x2f {
			return 0, 0, false
		}
		bits := uint32(b[21]) | uint32(b[22])<<8 | uint32(b[23])<<16 | uint32(b[24])<<24
		w = 1 + int(bits&0x3fff)
		h = 1 + int((bits>>14)&0x3fff)
	case "VP8 ": // key frame start code 9d 01 2a, then 14-bit width and height
		if b[23] != 0x9d || b[24] != 0x01 || b[25] != 0x2a {
			return 0, 0, false
		}
		w = int(uint16(b[26])|uint16(b[27])<<8) & 0x3fff
		h = int(uint16(b[28])|uint16(b[29])<<8) & 0x3fff
	default:
		return 0, 0, false
	}
	return w, h, w > 0 && h > 0
}
