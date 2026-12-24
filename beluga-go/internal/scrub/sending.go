package scrub

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// ForSending returns what to send for the file at path. A photo or a video, by its name or by its first bytes, gives
// a cleaned copy in dir/<random>/ under the same name; the copy stays there, since the conversation shows it and a
// retry sends it again. Any other file gives path itself. A photo that can't be cleaned is an error, with a message
// for people: it must not go as it is.
func ForSending(dir, path string) (string, error) {
	if !MediaName(path) && !mediaContent(path) {
		return path, nil
	}
	rnd := make([]byte, 8)
	if _, err := rand.Read(rnd); err != nil {
		return "", err
	}
	dir = filepath.Join(dir, hex.EncodeToString(rnd))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", errors.New("couldn't prepare the photo for sending: " + err.Error())
	}
	dst := filepath.Join(dir, filepath.Base(path))
	if _, err := CopyClean(path, dst); err != nil {
		_ = os.RemoveAll(dir)
		if errors.Is(err, ErrFormat) {
			return "", errors.New("this photo or video looks damaged, so it wasn't sent: its hidden details (like where it was taken) couldn't be removed")
		}
		return "", errors.New("couldn't prepare the photo for sending: " + err.Error())
	}
	return dst, nil
}

// Drop removes a copy that ForSending made for path and nobody needs any more; path itself is never touched.
func Drop(sent, path string) {
	if sent != path {
		_ = os.RemoveAll(filepath.Dir(sent))
	}
}

// mediaContent finds the photo without an extension, or with a wrong one. A file that can't be read is left to the
// sender, which reports it.
func mediaContent(path string) bool {
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() { // opening a pipe would wait for its writer
		return false
	}
	f, err := os.Open(path) //nolint:gosec // a file the user chose to send
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 16)
	n, _ := io.ReadFull(f, head)
	return Detect(head[:n]) != ""
}
