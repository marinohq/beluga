package identity

import (
	"errors"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/testvec"
)

type safetyVectors struct {
	Iterations int `json:"iterations"`
	Vectors    []struct {
		A      string `json:"a_public_key_hex"`
		B      string `json:"b_public_key_hex"`
		AHalf  string `json:"a_half"`
		BHalf  string `json:"b_half"`
		Number string `json:"safety_number"`
	} `json:"vectors"`
}

func TestSafetyVectors(t *testing.T) {
	t.Parallel()
	var vs safetyVectors
	testvec.Load(t, "safety.json", &vs)
	if vs.Iterations != SafetyIterations {
		t.Fatalf("iterations = %d, want %d", vs.Iterations, SafetyIterations)
	}
	for _, v := range vs.Vectors {
		a, b := testvec.Hex(t, v.A), testvec.Hex(t, v.B)
		for pub, want := range map[string]string{string(a): v.AHalf, string(b): v.BHalf} {
			if got, err := SafetyHalf([]byte(pub)); err != nil || got != want {
				t.Errorf("half = %q, %v; want %q", got, err, want)
			}
		}
		for _, pair := range [][2][]byte{{a, b}, {b, a}} {
			if got, err := SafetyNumber(pair[0], pair[1]); err != nil || got != v.Number {
				t.Errorf("number = %q, %v; want %q", got, err, v.Number)
			}
		}
	}
}

func TestSafetyBadKey(t *testing.T) {
	t.Parallel()
	if _, err := SafetyHalf(make([]byte, 31)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
}
