package filex

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func writePart(t *testing.T, dir, body string) string {
	t.Helper()
	f, err := os.CreateTemp(dir, ".*.part")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(body); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return f.Name()
}

// QA H2: a name at the file system's limit leaves no room for " (1)". The second file must be saved under a shorter
// name, not looked for forever.
func TestSaveLongNameTwice(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		strings.Repeat("a", 255), strings.Repeat("a", 251) + ".txt", strings.Repeat("語", 83) + ".pdf",
		strings.Repeat("🐋", 63) + "xyz", "." + strings.Repeat("a", 254), "a." + strings.Repeat("b", 253),
	} {
		dir := t.TempDir()
		done := make(chan error, 1)
		go func() {
			seen := map[string]bool{}
			for i := range 3 {
				p, err := save(writePart(t, dir, fmt.Sprint(i)), dir, name)
				if err != nil {
					done <- err
					return
				}
				base := filepath.Base(p)
				if len(base) > 255 || !utf8.ValidString(base) || seen[base] {
					done <- fmt.Errorf("saved as %q (%d bytes)", base, len(base))
					return
				}
				seen[base] = true
			}
			done <- nil
		}()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("%.10s…: %v", name, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%.10s…: still looking for a name", name)
		}
	}
}

// A file system with a lower limit than 255 bytes (encrypted homes, some Android storage) gets a shorter name too.
func TestCandidateName(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		i     int
		limit int
		want  string
	}{
		{"a.txt", 0, 255, "a.txt"},
		{"a.txt", 2, 255, "a (2).txt"},
		{"a.tar.gz", 1, 255, "a.tar (1).gz"},
		{"noext", 1, 255, "noext (1)"},
		{".hidden", 1, 255, ".hidden (1)"},
		{"éééé.txt", 0, 10, "ééé.txt"},
		{"éééé.txt", 0, 9, "éé.txt"}, // never half an é
		{"aaaaaaaa.txt", 1, 12, "aaaa (1).txt"},
	} {
		if got := candidateName(c.name, c.i, c.limit); got != c.want {
			t.Errorf("candidateName(%q, %d, %d) = %q, want %q", c.name, c.i, c.limit, got, c.want)
		}
	}
}

// A folder that isn't there, or that nothing can be created in, is an error at once.
func TestSaveGivesUp(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	part := writePart(t, dir, "x")
	if _, err := save(part, filepath.Join(dir, "gone"), "a.txt"); err == nil {
		t.Fatal("saved into a folder that isn't there")
	}
	if _, err := save(filepath.Join(dir, "no.part"), dir, "a.txt"); err == nil {
		t.Fatal("saved a part that isn't there")
	}
	if _, err := os.Lstat(filepath.Join(dir, "a.txt")); err == nil {
		t.Fatal("an empty file was left under the name")
	}
}

// QA H4: files with one name arriving together all survive, each under its own name.
func TestSaveSameNameInParallel(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const n = 150
	parts := make([]string, n)
	for i := range n {
		parts[i] = writePart(t, dir, fmt.Sprint(i))
	}
	paths := make([]string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			p, err := save(parts[i], dir, "image.jpg")
			if err != nil {
				t.Error(err)
			}
			paths[i] = p
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	for i, p := range paths {
		b, err := os.ReadFile(p) //nolint:gosec // test temp file
		if err != nil || string(b) != fmt.Sprint(i) || seen[p] {
			t.Fatalf("file %d at %s: %q %v", i, p, b, err)
		}
		seen[p] = true
	}
	left, _ := os.ReadDir(dir)
	if len(left) != n {
		t.Fatalf("%d files for %d transfers", len(left), n)
	}
}

// A file system that takes fewer bytes than 255 (encrypted homes: 143): the name is cut further, and a save that fails
// for another reason still ends.
func TestSaveOnAShorterFileSystem(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tries := 0
	short := func(path string) error {
		tries++
		if len(filepath.Base(path)) > 143 {
			return &os.PathError{Op: "open", Path: path, Err: errors.New("file name too long")}
		}
		return createNew(path)
	}
	seen := map[string]bool{}
	for i := range 3 {
		p, err := saveWith(short, writePart(t, dir, fmt.Sprint(i)), dir, strings.Repeat("語", 80)+".pdf")
		if err != nil {
			t.Fatal(err)
		}
		base := filepath.Base(p)
		if len(base) > 143 || len(base) < 64 || !utf8.ValidString(base) || filepath.Ext(base) != ".pdf" || seen[base] {
			t.Fatalf("%q (%d bytes)", base, len(base))
		}
		seen[base] = true
	}
	tries = 0
	if _, err := saveWith(func(string) error { tries++; return os.ErrPermission }, writePart(t, dir, "x"), dir, strings.Repeat("a", 255)); err == nil || tries > 10 {
		t.Fatalf("%v after %d tries", err, tries)
	}
}
