package filex

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf8"
)

// maxNameBytes is the longest file name of the usual file systems (and of the protocol, wire.MaxName).
const maxNameBytes = 255

// numbered is how many "name (i)" are tried before a random suffix: enough to read well, few enough that a folder
// full of image.jpg costs nothing.
const numbered = 100

// save moves a finished part into dest under name, or under "stem (i).ext" when the name is taken. It never replaces
// a file: the final name is created exclusively first (so parallel transfers can't agree on one), then the part is
// renamed over that empty file. Names too long for the file system are cut on a character boundary.
func save(part, dest, name string) (string, error) {
	return saveWith(createNew, part, dest, name, nil)
}

// createNew makes an empty file that wasn't there.
func createNew(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // one checked path element in dest
	if err != nil {
		return err
	}
	return f.Close()
}

// saveWith is save with its way to create a file, and saving (may be nil), which is told the final path before the file has it.
func saveWith(create func(path string) error, part, dest, name string, saving func(path string) error) (string, error) {
	limit := maxNameBytes
	for i := 0; i < numbered+16; {
		cand := candidateName(name, i, limit)
		if i > numbered {
			b := make([]byte, 4)
			if _, err := rand.Read(b); err != nil {
				return "", fmt.Errorf("filex: %w", err)
			}
			cand = withSuffix(name, " ("+hex.EncodeToString(b)+")", limit)
		}
		p := filepath.Join(dest, cand)
		err := create(p)
		switch {
		case errors.Is(err, os.ErrExist):
			i++
			continue
		case err != nil && len(cand) > 64 && limit > 64 && !errors.Is(err, os.ErrNotExist):
			limit = max(64, min(limit, len(cand))*3/4) // a file system with a lower limit
			continue
		case err != nil:
			return "", fmt.Errorf("filex: save: %w", err)
		}
		if saving != nil {
			if err := saving(p); err != nil {
				_ = os.Remove(p) // our own empty file
				return "", err
			}
		}
		if err := os.Rename(part, p); err != nil {
			_ = os.Remove(p) // our own empty file
			return "", fmt.Errorf("filex: save: %w", err)
		}
		return p, nil
	}
	return "", errors.New("filex: save: no free name")
}

// DropPlaceholder removes the empty file that a crash left at path, between creating it and moving the part over it.
// Nothing else is ever removed: no link, folder or file with something in it.
func DropPlaceholder(path string) {
	if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() && fi.Size() == 0 {
		_ = os.Remove(path)
	}
}

// candidateName is the i-th name to try for name, at most limit bytes.
func candidateName(name string, i, limit int) string {
	if i == 0 {
		return withSuffix(name, "", limit)
	}
	return withSuffix(name, fmt.Sprintf(" (%d)", i), limit)
}

// withSuffix puts suffix before name's extension and cuts the stem, on a character boundary, to fit limit bytes.
func withSuffix(name, suffix string, limit int) string {
	ext := filepath.Ext(name)
	if len(ext) == len(name) || len(ext) > 32 { // ".hidden", or no real extension
		ext = ""
	}
	stem := name[:len(name)-len(ext)]
	n := min(len(stem), limit-len(suffix)-len(ext))
	for n > 0 && n < len(stem) && !utf8.RuneStart(stem[n]) {
		n--
	}
	return stem[:n] + suffix + ext
}
