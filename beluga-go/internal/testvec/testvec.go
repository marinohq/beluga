// Package testvec loads golden vectors from spec/vectors for tests.
package testvec

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Load decodes spec/vectors/<name> into v, searching upward from the test's directory.
func Load(t *testing.T, name string, v any) {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		p := filepath.Join(dir, "spec", "vectors", name)
		if data, err := os.ReadFile(p); err == nil { //nolint:gosec // test-only read of spec/vectors
			if err := json.Unmarshal(data, v); err != nil {
				t.Fatalf("parse %s: %v", p, err)
			}
			return
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("spec/vectors/%s not found above the test directory", name)
		}
		dir = parent
	}
}

// Hex decodes a hex string or fails the test.
func Hex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("bad hex in vector: %v", err)
	}
	return b
}
