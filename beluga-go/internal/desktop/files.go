package desktop

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	"github.com/marinohq/beluga/beluga-go/internal/client"
	"github.com/marinohq/beluga/beluga-go/internal/scrub"
)

// G3: files. Paths come only from the OS file dialog or a drop onto the window, never from the page:
// the Wails layer calls SendFiles with what the OS handed it, and the page refers to finished downloads by
// transfer ID, so it can never name a path to send or to open.

// MaxFilesPerSend bounds one drop or one dialog selection.
const MaxFilesPerSend = 20

var transferRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

// downloads remembers where incoming files were saved, by transfer ID, for "Show in folder".
type downloads struct {
	mu    sync.Mutex
	paths map[string]string // guarded by mu
}

func (d *downloads) put(transfer, path string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.paths == nil {
		d.paths = map[string]string{}
	}
	d.paths[transfer] = path
}

func (d *downloads) get(transfer string) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, ok := d.paths[transfer]
	return p, ok
}

// SendFiles starts sending each file to a contact and returns at once: a transfer takes as long as it takes (the
// node waits up to 10 minutes if the contact must accept), and progress arrives as file.started / file.progress /
// file.done events. A call that fails is reported as a file.error event, so the page can say what went wrong.
func (s *Service) SendFiles(short string, paths []string) error {
	if !shortRe.MatchString(short) {
		return errors.New("not a contact ID")
	}
	switch {
	case len(paths) == 0:
		return nil
	case len(paths) > MaxFilesPerSend:
		return errors.New("that's a lot of files at once: send at most 20, or put them in a folder and share it")
	}
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			return errors.New("the system gave an unexpected file location")
		}
	}
	for _, p := range paths {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			fail := func(err error) {
				s.Emit(EventName, Event{
					Type: "file.error", Short: short, Name: client.Clean(filepath.Base(p), false), Error: client.Clean(err.Error(), false),
				})
			}
			send, err := s.cleanCopy(short, p)
			if err != nil {
				fail(err)
				return
			}
			if err := client.LongCall(s.API, "file.send", map[string]any{"contact": short, "path": send}, nil); err != nil {
				if send != p {
					_ = os.RemoveAll(filepath.Dir(send))
				}
				fail(err)
			}
		}()
	}
	return nil
}

// cleanCopy returns what to send for path: for a photo or a video, a copy without its hidden details (where and
// when it was taken, the camera: package scrub) in SentDir/<contact>/<random>/, under the same name; the copy stays,
// since the conversation shows it and a retry sends it again. Other files go as they are. A photo that can't be
// cleaned isn't sent.
func (s *Service) cleanCopy(short, path string) (string, error) {
	if s.SentDir == "" || !scrub.MediaName(path) {
		return path, nil
	}
	rnd := make([]byte, 8)
	if _, err := rand.Read(rnd); err != nil {
		return "", err
	}
	dir := filepath.Join(s.SentDir, short, hex.EncodeToString(rnd))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", errors.New("couldn't prepare the photo for sending: " + err.Error())
	}
	dst := filepath.Join(dir, filepath.Base(path))
	if _, err := scrub.CopyClean(path, dst); err != nil {
		_ = os.RemoveAll(dir)
		if errors.Is(err, scrub.ErrFormat) {
			return "", errors.New("this photo or video looks damaged, so it wasn't sent: its hidden details (like where it was taken) couldn't be removed")
		}
		return "", errors.New("couldn't prepare the photo for sending: " + err.Error())
	}
	return dst, nil
}

// AcceptFile answers a file.offer.
func (s *Service) AcceptFile(transfer string, accept bool) error {
	if !transferRe.MatchString(transfer) {
		return errors.New("not a transfer ID")
	}
	return s.API.Call("file.accept", map[string]any{"transfer": transfer, "accept": accept}, nil)
}

// ShowDownload opens the folder holding a received file, with the file selected. It never opens the file itself.
func (s *Service) ShowDownload(transfer string) error {
	if !transferRe.MatchString(transfer) {
		return errors.New("not a transfer ID")
	}
	p, ok := s.downloads.get(transfer)
	if !ok {
		return errors.New("that file isn't known (it arrived before the app started?)")
	}
	if s.OpenFolder == nil {
		return errors.New("can't open folders here")
	}
	return s.OpenFolder(p)
}

// Wait blocks until every file.send started by SendFiles has returned (tests; shutdown).
func (s *Service) Wait() { s.wg.Wait() }
