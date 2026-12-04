package desktop

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/marinohq/beluga/beluga-go/internal/profile"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// PicturePrefix is the asset route for profile pictures: PicturePrefix + "{hex hash}" (spec §5.5).
const PicturePrefix = MediaPrefix + "picture/"

var hashRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// cleanFace keeps a portrait or picture only when it has the shape the spec allows, so the page never builds a URL
// or a file name from anything else.
func cleanFace(portrait, picture *string) {
	if !wire.ValidPortrait(*portrait) {
		*portrait = ""
	}
	if !hashRe.MatchString(*picture) {
		*picture = ""
	}
}

// SetPortrait makes a drawn Balu ("wave-3") the user's picture; "" goes back to the Balu drawn from their ID.
func (s *Service) SetPortrait(portrait string) (Info, error) {
	if !wire.ValidPortrait(portrait) {
		return Info{}, errors.New("not a portrait")
	}
	if err := s.API.Call("profile.picture", map[string]any{"portrait": portrait}, nil); err != nil {
		return Info{}, err
	}
	return s.Info()
}

// SetPicture makes the user's picture from an image file they picked (the node crops, scales and re-encodes it).
func (s *Service) SetPicture(path string) (Info, error) {
	if path == "" {
		return Info{}, errors.New("pick a picture")
	}
	if err := s.API.Call("profile.picture", map[string]any{"path": path}, nil); err != nil {
		return Info{}, err
	}
	return s.Info()
}

// Picture serves a profile picture at PicturePrefix + "{hash}" to the webview: only by its hash, only when its bytes
// pass the same checks as a received one (profile.Check), never cached on disk.
func (s *Service) Picture(w http.ResponseWriter, r *http.Request) {
	hash := strings.TrimPrefix(r.URL.Path, PicturePrefix)
	if !hashRe.MatchString(hash) {
		http.NotFound(w, r)
		return
	}
	var res struct {
		Data []byte `json:"data"`
	}
	if err := s.API.Call("picture.get", map[string]any{"picture": hash}, &res); err != nil || profile.Check(res.Data) != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", http.DetectContentType(res.Data))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(res.Data)
}
