package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// pictureNode answers picture.get from a map and remembers profile.picture calls.
type pictureNode struct {
	pics  map[string][]byte
	calls []map[string]any
}

func (p *pictureNode) Call(method string, params, out any) error {
	var v any
	switch method {
	case "picture.get":
		data, ok := p.pics[params.(map[string]any)["picture"].(string)]
		if !ok {
			return errors.New("no such picture")
		}
		v = map[string]any{"data": data}
	case "profile.picture":
		p.calls = append(p.calls, params.(map[string]any))
		return nil
	case "node.info":
		v = map[string]any{"impl": goNode, "portrait": "../x", "picture": "<script>"}
	default:
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func TestPictureRoute(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	good, html, big := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	var huge bytes.Buffer
	if err := png.Encode(&huge, image.NewGray(image.Rect(0, 0, 600, 1))); err != nil {
		t.Fatal(err)
	}
	n := &pictureNode{pics: map[string][]byte{good: buf.Bytes(), html: []byte("<html><script>alert(1)</script>"), big: huge.Bytes()}}
	s := &Service{API: n}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.Picture(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		return w
	}
	w := get(PicturePrefix + good)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("good picture: %d %v", w.Code, w.Header())
	}
	for _, path := range []string{PicturePrefix + html, PicturePrefix + big, PicturePrefix + "../../etc", PicturePrefix + strings.Repeat("d", 64)} {
		if w := get(path); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}

func TestSetPortraitAndCleanFace(t *testing.T) {
	n := &pictureNode{}
	s := &Service{API: n}
	if _, err := s.SetPortrait("../../x"); err == nil {
		t.Fatal("bad portrait sent")
	}
	info, err := s.SetPortrait("wave-3")
	if err != nil || len(n.calls) != 1 || n.calls[0]["portrait"] != "wave-3" {
		t.Fatalf("%v %v", n.calls, err)
	}
	if info.Portrait != "" || info.Picture != "" {
		t.Fatalf("unclean face reached the page: %+v", info)
	}
	c := client.Contact{Name: "x", Portrait: "swim-2", Picture: "zz"}
	cleanContact(&c)
	if c.Portrait != "swim-2" || c.Picture != "" {
		t.Fatalf("%+v", c)
	}
	if _, err := s.SetPicture(""); err == nil {
		t.Fatal("empty path sent")
	}
}
