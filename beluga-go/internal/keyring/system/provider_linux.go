package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/godbus/dbus/v5"

	"github.com/marinohq/beluga/beluga-go/internal/keyring"
)

// The programs whose permanent collections are known to survive a logout, by their executable.
var products = map[string]string{
	"gnome-keyring-daemon": "GNOME Keyring",
	"kwalletd5":            "KWallet",
	"kwalletd6":            "KWallet",
	"ksecretd":             "KWallet",
	"keepassxc":            "KeePassXC",
}

const (
	gnomeName = "org.gnome.keyring"
	gnomeComm = "gnome-keyring-d" // the kernel keeps 15 characters
)

// provider says which known program is behind the bus connection owner, which holds org.freedesktop.secrets.
//
// Any program of the user can take a bus name, so the name says nothing. The bus daemon knows which process the
// connection belongs to (from the socket, not from the process), and the kernel knows which file that process runs: it
// has to be one of products, and a file that only root can have put there, so a program of that name in a home directory
// or a test is not it. GNOME Keyring has a file capability on some systems (Debian, Ubuntu), which hides its executable
// from its own user. There the evidence is indirect: the kernel treats the process as privileged (its /proc files
// belong to root), its command name fits, and the same connection holds GNOME Keyring's own name.
//
// What this can't know: whether a program of the same user has taken the process over (no defence against that, ADR
// 0017); whether the collection's file is on a disk that lasts (a guest session, a home in memory); whether KeePassXC's
// database was ever saved; whether the user will delete or lose it. A backup covers those. Packages that run elsewhere
// (AppImage, Flatpak, a wrapper script) aren't recognised: the install starts unprotected then.
func provider(ctx context.Context, conn *dbus.Conn, owner, proc string) (string, error) {
	var pid, uid uint32
	if err := conn.BusObject().CallWithContext(ctx, busCall+"GetConnectionUnixProcessID", 0, owner).Store(&pid); err != nil {
		return "", unavailable("no process", err)
	}
	if err := conn.BusObject().CallWithContext(ctx, busCall+"GetConnectionUnixUser", 0, owner).Store(&uid); err != nil {
		return "", unavailable("no user", err)
	}
	if int64(uid) != int64(os.Getuid()) {
		return "", unavailable("another user's", nil)
	}
	holdsGnome := func() bool {
		var o string
		err := conn.BusObject().CallWithContext(ctx, busCall+"GetNameOwner", 0, gnomeName).Store(&o)
		return err == nil && o == owner
	}
	return product(filepath.Join(proc, strconv.FormatUint(uint64(pid), 10)), holdsGnome)
}

// product names the program of the process in dir (/proc/PID).
func product(dir string, holdsGnome func() bool) (string, error) {
	exe := filepath.Join(dir, "exe")
	path, err := os.Readlink(exe)
	if errors.Is(err, os.ErrPermission) {
		file := filepath.Join(dir, "comm")
		comm, cerr := os.ReadFile(file) //nolint:gosec // /proc
		if cerr == nil && strings.TrimSpace(string(comm)) == gnomeComm && rootOwned(file) && holdsGnome() {
			return products["gnome-keyring-daemon"], nil
		}
	}
	if err != nil {
		return "", unavailable("unknown program", err)
	}
	name, ok := products[filepath.Base(strings.TrimSuffix(path, " (deleted)"))] // replaced by an update while it runs
	if !ok {
		return "", unavailable("unknown program", nil)
	}
	if !rootOwned(exe) {
		return "", unavailable("not installed by the system", nil)
	}
	return name, nil
}

// rootOwned: path (the target, if it is a link) belongs to root and nobody else can write it.
func rootOwned(path string) bool {
	fi, err := os.Stat(path)
	if err != nil {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0 && fi.Mode().Perm()&0o022 == 0
}

func unavailable(why string, err error) error {
	if err != nil {
		return fmt.Errorf("%w: %s: %w", keyring.ErrUnavailable, why, err)
	}
	return fmt.Errorf("%w: %s", keyring.ErrUnavailable, why)
}
