package scrub

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func photo(t *testing.T) []byte {
	t.Helper()
	var enc bytes.Buffer
	if err := jpeg.Encode(&enc, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	gps := []byte("\xFF\xE1\x00\x1BExif\x00\x00GPS 52.5200 N 13.40")
	return append(append(append([]byte{}, enc.Bytes()[:2]...), gps...), enc.Bytes()[2:]...)
}

// What a photo is decides, not only what it is called: one saved without an extension loses its location too.
func TestForSending(t *testing.T) {
	t.Parallel()
	home, sent := t.TempDir(), t.TempDir()
	write := func(name string, b []byte) string {
		p := filepath.Join(home, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, name := range []string{"holiday.JPG", "holiday", "holiday.txt"} {
		p := write(name, photo(t))
		got, err := ForSending(sent, p)
		if err != nil || got == p || filepath.Base(got) != name {
			t.Fatalf("%s: %q, %v", name, got, err)
		}
		if b, err := os.ReadFile(got); err != nil || bytes.Contains(b, []byte("52.52")) { //nolint:gosec // the test's own file
			t.Fatalf("%s: location still in the copy (%v)", name, err)
		}
		Drop(got, p)
		if _, err := os.Stat(filepath.Dir(got)); !os.IsNotExist(err) {
			t.Errorf("%s: the dropped copy is still there", name)
		}
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s: the original is gone", name)
		}
	}
	notes := write("notes.txt", []byte("GPS 52.52"))
	if got, err := ForSending(sent, notes); err != nil || got != notes {
		t.Fatalf("notes: %q, %v", got, err)
	}
	Drop(notes, notes)
	if _, err := os.Stat(notes); err != nil {
		t.Fatal("Drop removed a file that isn't a copy")
	}
	if got, err := ForSending(sent, write("broken.jpg", []byte("\xFF\xD8\xFF\xE1\x00\x40Exif"))); err == nil {
		t.Fatalf("a damaged photo gave %q", got)
	}
	if left, _ := os.ReadDir(sent); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}
