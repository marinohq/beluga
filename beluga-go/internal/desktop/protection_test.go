package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/api"
	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// protectNode answers identity.protect and backup.export.
type protectNode struct {
	err       error
	passed    any
	exportErr error
	exported  bool
}

func (p *protectNode) Call(method string, params, out any) error {
	m := params.(map[string]any)
	switch method {
	case "identity.protect":
		p.passed = m["passphrase"]
		if p.err != nil {
			return p.err
		}
		out.(*struct {
			Protection string `json:"protection"`
		}).Protection = "keyring"
	case "backup.export":
		p.exported = true
		path := m["path"].(string)
		if p.exportErr != nil {
			return p.exportErr
		}
		if err := os.WriteFile(path, []byte("sealed"), 0o600); err != nil {
			return err
		}
		out.(*struct {
			Code string `json:"recovery_code"`
		}).Code = "ABCD-EFGH"
	}
	return nil
}

func TestProtect(t *testing.T) {
	for _, c := range []struct {
		err  error
		want ProtectResult
	}{
		{nil, ProtectResult{OK: true, Protection: "keyring"}},
		{&api.Error{Code: api.CodeNoKeyring, Message: "no keyring"}, ProtectResult{NeedsPassphrase: true, Unchanged: true, Message: "no keyring"}},
		{&api.Error{Code: api.CodeNode, Message: "already"}, ProtectResult{Unchanged: true, Message: "already"}},
		{&api.Error{Code: api.CodeMethodNotFound, Message: "unknown method"}, ProtectResult{Unchanged: true, Message: "This node can't be protected from here."}},
		{errors.New("api: read: cut"), ProtectResult{Message: "The answer got lost. Open Settings again to see whether this computer is protected."}},
	} {
		n := &protectNode{err: c.err}
		got := (&Service{API: n}).Protect("sesame open")
		if got != c.want || n.passed != "sesame open" {
			t.Errorf("%v: %+v", c.err, got)
		}
	}
}

func TestSaveRecovery(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "beluga-recovery")
	s := &Service{API: &protectNode{}}
	for range 2 { // the second replaces the first: the user confirmed that in the system's dialog
		r, err := s.SaveRecovery(path)
		if err != nil || r.Code != "ABCD-EFGH" {
			t.Fatalf("%+v %v", r, err)
		}
	}
	if des, _ := os.ReadDir(dir); len(des) != 1 {
		t.Fatalf("left behind %v", des)
	}
	if err := os.WriteFile(path, []byte("good"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.API = &protectNode{exportErr: errors.New("disk full")}
	if _, err := s.SaveRecovery(path); err == nil {
		t.Fatal("a failed export reported success")
	}
	if b, _ := os.ReadFile(path); string(b) != "good" { //nolint:gosec // test file
		t.Fatal("a failed export destroyed the old file")
	}
}

// SaveRecovery refuses non-absolute paths before calling the node or touching disk.
func TestSaveRecoveryRejectsRelativePath(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sub")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	for _, bad := range []string{"", "relative", "sub/recovery", filepath.Join("..", "escape")} {
		n := &protectNode{}
		s := &Service{API: n}
		if _, err := s.SaveRecovery(bad); err == nil {
			t.Errorf("SaveRecovery(%q) succeeded, want error", bad)
		}
		if n.exported {
			t.Errorf("SaveRecovery(%q) called backup.export", bad)
		}
		if des, _ := os.ReadDir(dir); len(des) != 0 {
			t.Errorf("SaveRecovery(%q) created %v", bad, des)
		}
		if des, _ := os.ReadDir(root); len(des) != 1 {
			t.Errorf("SaveRecovery(%q) escaped to %v", bad, des)
		}
	}
}

// The node can't open its data: the app still starts and says so; everything works once it is unlocked.
func TestLockedNode(t *testing.T) {
	g := &client.Gate{}
	s := &Service{API: g}
	info, err := s.Info()
	if err != nil || info.Protection != "key_missing" {
		t.Fatalf("%+v %v", info, err)
	}
	if _, err := s.Contacts(); !errors.Is(err, client.ErrKey) || strings.Contains(err.Error(), "/") {
		t.Fatalf("%v", err)
	}
	g.Open(&fakeNode{})
	if info, err := s.Info(); err != nil || info.Name == "" {
		t.Fatalf("%+v %v", info, err)
	}
}

// infoNode answers node.info.
type infoNode struct{ impl string }

func (n infoNode) Call(_ string, _, out any) error {
	*out.(*Info) = Info{Name: "Ana", Impl: n.impl, Protection: "passphrase", KeyringAvailable: true, BackupMade: true}
	return nil
}

// Only the Go node encrypts what the app says is locked, and exports backups: nothing is claimed or offered for another.
func TestProtectionIsClaimedOnlyForTheGoNode(t *testing.T) {
	for impl, want := range map[string]string{"beluga-go": "passphrase", "beluga-py": "", "": "", "other": ""} {
		i, err := (&Service{API: infoNode{impl}}).Info()
		if err != nil || i.Name != "Ana" || i.Protection != want || i.BackupMade != (want != "") || i.KeyringAvailable != (want != "") {
			t.Errorf("%q: %+v %v", impl, i, err)
		}
	}
}

// A wrong passphrase is a flag, not a sentence the page has to recognise (R13).
func TestUnlocked(t *testing.T) {
	t.Parallel()
	if r := Unlocked(nil); !r.OK || r.Locked {
		t.Fatalf("%+v", r)
	}
	if r := Unlocked(fmt.Errorf("start: %w", client.ErrKey)); r.OK || !r.Locked {
		t.Fatalf("%+v", r)
	}
	if r := Unlocked(errors.New("the node didn't start" + string(rune(0x202e)))); r.OK || r.Locked || r.Message != "the node didn't start" {
		t.Fatalf("%+v", r)
	}
}
