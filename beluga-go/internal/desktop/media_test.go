package desktop

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// mediaNode answers chat.history with file items whose files are in dir.
type mediaNode struct{ items []client.Message }

func (m *mediaNode) Call(method string, _, out any) error {
	if method != "chat.history" {
		return nil
	}
	b, err := json.Marshal(map[string]any{"messages": m.items})
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func writePNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMediaServesOnlyKnownPictures(t *testing.T) {
	dir := t.TempDir()
	pic, fake, svg := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png"), filepath.Join(dir, "c.svg")
	writePNG(t, pic)
	if err := os.WriteFile(fake, []byte("<html><script>alert(1)</script>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(svg, []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o600); err != nil {
		t.Fatal(err)
	}
	id := func(c byte) string { return string(bytes.Repeat([]byte{c}, 32)) }
	item := func(c byte, path, mime string) client.Message {
		return client.Message{ID: id(c), Contact: alice, File: &client.File{Name: filepath.Base(path), Size: 10, Mime: mime, Path: path}}
	}
	n := &mediaNode{items: []client.Message{item('a', pic, "image/png"), item('b', fake, "image/png"), item('c', svg, "image/svg+xml")}}
	s := &Service{API: n}
	h, err := s.History(alice)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range h {
		if m.File.Path != "" {
			t.Fatalf("the page got a path: %+v", m.File)
		}
	}
	if !h[0].File.Image || !h[1].File.Image || h[2].File.Image {
		t.Fatalf("image flags %v %v %v", h[0].File.Image, h[1].File.Image, h[2].File.Image)
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.Media(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		return w
	}
	w := get(MediaPrefix + alice + "/" + id('a'))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("picture: %d %v", w.Code, w.Header())
	}
	for _, p := range []string{
		MediaPrefix + alice + "/" + id('b'),    // named .png, is HTML
		MediaPrefix + alice + "/" + id('c'),    // SVG
		MediaPrefix + alice + "/" + id('d'),    // never shown to the page
		MediaPrefix + "../../etc/passwd",       // not an ID
		MediaPrefix + alice + "/../" + id('a'), // not an ID
	} {
		if w := get(p); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	// A small PNG that claims a huge canvas is never handed to the webview.
	bomb := filepath.Join(dir, "bomb.png")
	writeHugePNGHeader(t, bomb)
	n.items = append(n.items, item('e', bomb, "image/png"))
	if _, err := s.History(alice); err != nil {
		t.Fatal(err)
	}
	if w := get(MediaPrefix + alice + "/" + id('e')); w.Code != http.StatusNotFound {
		t.Fatalf("decompression bomb served: %d", w.Code)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("cache: %q", w.Header().Get("Cache-Control"))
	}
	if err := s.RetryFile(alice, "nope"); err == nil {
		t.Fatal("retry of a bad ID")
	}
	s.OpenFolder = func(string) error { return nil }
	if err := s.ShowFile(alice, id('a')); err != nil {
		t.Fatal(err)
	}
	if err := s.ShowFile(alice, id('d')); err == nil {
		t.Fatal("showed an unknown file")
	}
}

// writeHugePNGHeader writes a PNG signature and an IHDR claiming 100000×100000 pixels, and nothing else.
func writeHugePNGHeader(t *testing.T, path string) {
	t.Helper()
	ihdr := []byte{0, 1, 0x86, 0xa0, 0, 1, 0x86, 0xa0, 8, 6, 0, 0, 0}
	var b bytes.Buffer
	b.Write([]byte("\x89PNG\r\n\x1a\n"))
	_ = binary.Write(&b, binary.BigEndian, uint32(13)) // IHDR length
	chunk := append([]byte("IHDR"), ihdr...)
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWebPSize(t *testing.T) {
	vp8x := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00"), 0x3f, 0x01, 0x00, 0xef, 0x00, 0x00)
	if w, h, ok := webpSize(bytes.NewReader(vp8x)); !ok || w != 320 || h != 240 {
		t.Fatalf("VP8X: %d×%d %v", w, h, ok)
	}
	if _, _, ok := webpSize(bytes.NewReader([]byte("RIFF....WEBPXXXX"))); ok {
		t.Fatal("garbage accepted")
	}
}

// Videos play inline only when their bytes are MP4 or WebM, and range requests work (the webview streams them).
func TestMediaServesVideos(t *testing.T) {
	dir := t.TempDir()
	mp4, fake := filepath.Join(dir, "a.mp4"), filepath.Join(dir, "b.mp4")
	box := append([]byte{0, 0, 0, 0x18}, []byte("ftypmp42\x00\x00\x00\x00mp42isom")...)
	if err := os.WriteFile(mp4, append(box, bytes.Repeat([]byte{7}, 4096)...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fake, []byte("<html><script>alert(1)</script>"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := func(c byte) string { return string(bytes.Repeat([]byte{c}, 32)) }
	item := func(c byte, path string) client.Message {
		return client.Message{ID: id(c), Contact: alice, File: &client.File{Name: filepath.Base(path), Size: 4120, Mime: "video/mp4", Path: path}}
	}
	s := &Service{API: &mediaNode{items: []client.Message{item('a', mp4), item('b', fake)}}}
	h, err := s.History(alice)
	if err != nil {
		t.Fatal(err)
	}
	if !h[0].File.Video || h[0].File.Image || !h[1].File.Video {
		t.Fatalf("video flags %+v %+v", h[0].File, h[1].File)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, MediaPrefix+alice+"/"+id('a'), nil)
	req.Header.Set("Range", "bytes=0-99")
	w := httptest.NewRecorder()
	s.Media(w, req)
	if w.Code != http.StatusPartialContent || w.Body.Len() != 100 || w.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("range: %d %d %v", w.Code, w.Body.Len(), w.Header())
	}
	w = httptest.NewRecorder()
	s.Media(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, MediaPrefix+alice+"/"+id('b'), nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("html named .mp4 served: %d", w.Code)
	}
}
