// Package scrub removes what a photo or a video says about where and when it was taken, and on what, before it is
// sent: EXIF (GPS, camera, dates), XMP, IPTC and comments in JPEG, PNG and WebP, and the metadata boxes of MP4 and
// QuickTime files. The picture and the sound are copied as they are, never decoded again: no quality is lost, and
// no image decoder runs on a file someone else made. A JPEG keeps its orientation (a minimal EXIF with that one
// tag) and its colour profile.
package scrub

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ErrFormat is a file that isn't the format its first bytes claim, or is cut off.
var ErrFormat = errors.New("scrub: malformed file")

// Kind is a format this package cleans.
type Kind string

const (
	JPEG Kind = "jpeg"
	PNG  Kind = "png"
	WebP Kind = "webp"
	MP4  Kind = "mp4" // MP4, MOV, M4V, 3GP: ISO base media files
)

// Detect names the format of a file from its first bytes (at least 12), "" for one this package leaves alone.
func Detect(head []byte) Kind {
	switch {
	case len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF:
		return JPEG
	case bytes.HasPrefix(head, pngSig):
		return PNG
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		return WebP
	case len(head) >= 12 && string(head[4:8]) == "ftyp" && !heif(head[8:12]):
		return MP4
	}
	return ""
}

// HEIF photos are ISO base media files too, but their metadata lives elsewhere: they go as they are.
func heif(brand []byte) bool {
	switch string(brand) {
	case "heic", "heix", "hevc", "heim", "heis", "mif1", "msf1", "avif", "avis":
		return true
	}
	return false
}

// CopyClean writes a cleaned copy of the file at src to a new file at dst (mode 0600) and reports its kind; a file of
// another kind is copied as it is (kind ""). On any error dst is removed.
func CopyClean(src, dst string) (kind Kind, err error) {
	in, err := os.Open(src) //nolint:gosec // a file the user chose to send
	if err != nil {
		return "", err
	}
	defer func() { _ = in.Close() }()
	head := make([]byte, 16)
	n, _ := io.ReadFull(in, head)
	kind = Detect(head[:n])
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	out, err := os.OpenFile(dst, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // our own folder
	if err != nil {
		return "", err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(dst)
		}
	}()
	switch kind {
	case JPEG:
		err = cleanJPEG(out, in)
	case PNG:
		err = cleanPNG(out, in)
	case WebP:
		err = cleanWebP(out, in)
	case MP4:
		// Copy first (on Btrfs, XFS and APFS a copy shares the data until written), then blank the metadata boxes.
		if _, err = io.Copy(out, in); err == nil {
			_, err = blankMP4(out)
		}
	default:
		_, err = io.Copy(out, in)
	}
	return kind, err
}

// MediaName reports whether a file name looks like a photo or a video, so a caller can skip opening other files.
func MediaName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".jfif", ".png", ".webp", ".mp4", ".m4v", ".mov", ".3gp":
		return true
	}
	return false
}

func wrapErr(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: cut off", ErrFormat)
	}
	return err
}

func be16(b []byte) int { return int(binary.BigEndian.Uint16(b)) }
