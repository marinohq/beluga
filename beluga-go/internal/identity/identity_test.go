package identity

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/testvec"
)

type identityVectors struct {
	Encrypted struct {
		SeedHex string `json:"seed_hex"`
		Valid   []struct {
			Name       string `json:"name"`
			Passphrase string `json:"passphrase"`
			SaltHex    string `json:"salt_hex"`
			NonceHex   string `json:"nonce_hex"`
			MemoryKiB  uint32 `json:"memory_kib"`
			Passes     uint32 `json:"passes"`
			Lanes      uint8  `json:"lanes"`
			FileHex    string `json:"file_hex"`
		} `json:"valid"`
		Reject []struct {
			Name       string `json:"name"`
			FileHex    string `json:"file_hex"`
			Passphrase string `json:"passphrase"`
			Error      string `json:"error"`
		} `json:"reject"`
	} `json:"encrypted"`
	Vectors []struct {
		Name      string `json:"name"`
		SeedHex   string `json:"seed_hex"`
		PubHex    string `json:"public_key_hex"`
		NodeIDHex string `json:"node_id_hex"`
		Short     string `json:"short"`
		FileHex   string `json:"file_hex"`
	} `json:"vectors"`
}

func TestVectors(t *testing.T) {
	t.Parallel()
	var vs identityVectors
	testvec.Load(t, "identity.json", &vs)
	for _, v := range vs.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			t.Parallel()
			id, err := FromSeed(testvec.Hex(t, v.SeedHex))
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(id.PublicKey()); got != v.PubHex {
				t.Errorf("public key = %s, want %s", got, v.PubHex)
			}
			nid := id.NodeID()
			if got := hex.EncodeToString(nid[:]); got != v.NodeIDHex {
				t.Errorf("node id = %s, want %s", got, v.NodeIDHex)
			}
			if got := Short(nid); got != v.Short {
				t.Errorf("short = %s, want %s", got, v.Short)
			}
			file, err := id.MarshalBinary()
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(file); got != v.FileHex {
				t.Errorf("file = %s, want %s", got, v.FileHex)
			}
			if strings.Contains(id.String(), v.SeedHex) {
				t.Error("String() leaks the seed")
			}
			back, err := Parse(file)
			if err != nil || hex.EncodeToString(back.PublicKey()) != v.PubHex {
				t.Fatalf("Parse round trip failed: %v", err)
			}
		})
	}
}

func TestSaveLoadMode(t *testing.T) {
	t.Parallel()
	id, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "identity.cbor")
	if err := id.Save(p); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 { // Windows: private through the folder's ACL
		t.Errorf("mode = %v, want 0600", st.Mode().Perm())
	}
	back, err := Load(p)
	if err != nil || !back.PublicKey().Equal(id.PublicKey()) {
		t.Fatalf("load: %v", err)
	}
}

func TestParseRejects(t *testing.T) {
	t.Parallel()
	for name, h := range map[string]string{
		"version_2":    "a2" + "0002" + "015820" + strings.Repeat("00", 32),
		"short_seed":   "a2" + "0001" + "01581f" + strings.Repeat("00", 31),
		"extra_key":    "a3" + "0001" + "015820" + strings.Repeat("00", 32) + "0200",
		"non_shortest": "a2" + "001801" + "015820" + strings.Repeat("00", 32),
	} {
		if _, err := Parse(testvec.Hex(t, h)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestEncryptedVectors(t *testing.T) {
	t.Parallel()
	var vs identityVectors
	testvec.Load(t, "identity.json", &vs)
	seed := testvec.Hex(t, vs.Encrypted.SeedHex)
	id, err := FromSeed(seed)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vs.Encrypted.Valid {
		t.Run(v.Name, func(t *testing.T) {
			t.Parallel()
			p := KDFParams{Salt: testvec.Hex(t, v.SaltHex), MemoryKiB: v.MemoryKiB, Passes: v.Passes, Lanes: v.Lanes}
			file, err := id.marshalEncrypted([]byte(v.Passphrase), p, testvec.Hex(t, v.NonceHex))
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(file); got != v.FileHex {
				t.Fatalf("file = %s\nwant   %s", got, v.FileHex)
			}
			back, err := ParseWith(file, []byte(v.Passphrase))
			if err != nil || string(back.PrivateKey().Seed()) != string(seed) {
				t.Fatalf("ParseWith round trip failed: %v", err)
			}
			if ver, _ := FileVersionOf(file); ver != FileVersionEncrypted {
				t.Errorf("version = %d", ver)
			}
		})
	}
	for _, v := range vs.Encrypted.Reject {
		t.Run(v.Name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseWith(testvec.Hex(t, v.FileHex), []byte(v.Passphrase))
			want := ErrInvalid
			if v.Error == "passphrase" {
				want = ErrPassphrase
			}
			if !errors.Is(err, want) {
				t.Fatalf("err = %v, want %v", err, want)
			}
		})
	}
}

func TestEncryptedFileOnDisk(t *testing.T) {
	t.Parallel()
	id, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "identity.cbor")
	fast := KDFParams{MemoryKiB: 64, Passes: 1, Lanes: 1}
	if err := id.SaveEncrypted(path, []byte("pw"), fast); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatalf("mode = %v, %v", st.Mode().Perm(), err)
	}
	data, _ := os.ReadFile(path) //nolint:gosec // a file this test just wrote in t.TempDir()
	if strings.Contains(string(data), string(id.PrivateKey().Seed())) {
		t.Fatal("seed stored in the clear")
	}
	if _, err := LoadWith(path, nil); !errors.Is(err, ErrPassphrase) {
		t.Fatalf("no passphrase: err = %v", err)
	}
	back, err := LoadWith(path, []byte("pw"))
	if err != nil || back.NodeID() != id.NodeID() {
		t.Fatalf("LoadWith: %v", err)
	}
}
