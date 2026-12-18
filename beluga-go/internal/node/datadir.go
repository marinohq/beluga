package node

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// ErrInUse means another process runs a node on this data folder.
var ErrInUse = errors.New("another Beluga node is already running on this data folder")

// lockFile is held, exclusively, by the node that runs on a data folder. The system releases it when the process ends,
// however it ends, so the file itself may stay.
const lockFile = "node.lock"

// LockDataDir takes the data folder (made if it isn't there) for this process. Closing the result releases it. A caller
// that does something in the folder before New (finding its key, restoring a backup) locks it first and passes the lock
// on (Config.Lock).
func LockDataDir(dir string) (io.Closer, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("node: data dir: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(dir, lockFile), os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // inside the node's own data dir
	if err != nil {
		return nil, fmt.Errorf("node: lock: %w", err)
	}
	if err := tryLock(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return dataLock{f}, nil
}

// dataLock releases the lock before it closes the file. Closing alone is not enough: the lock belongs to the open file,
// and a child process forked at that moment (tor, a browser, any os/exec in the same process) holds a copy of it until
// it execs, so the next node on this folder would be told one is still running.
type dataLock struct{ f *os.File }

func (l dataLock) Close() error {
	unlock(l.f)
	return l.f.Close()
}

// partName is what filex names a transfer that is running.
var partName = regexp.MustCompile(`^\.[0-9a-f]{16}\.part$`)

// partAge is how long a part in a folder that others may use has to be untouched before it counts as left over.
const partAge = time.Hour

// sweepParts removes what transfers left behind when the node was killed, except the partial files in keep, which a
// resume may finish. Best effort.
func sweepParts(downloads string, own bool, keep map[string]bool) {
	des, err := os.ReadDir(downloads)
	if err != nil {
		return
	}
	for _, d := range des {
		if !d.Type().IsRegular() || !partName.MatchString(d.Name()) || keep[filepath.Join(downloads, d.Name())] {
			continue
		}
		fi, err := d.Info()
		if err != nil || (!own && time.Since(fi.ModTime()) < partAge) {
			continue
		}
		if err := os.Remove(filepath.Join(downloads, d.Name())); err != nil {
			slog.Debug("a left-over part could not be removed", "err", err)
		}
	}
}
