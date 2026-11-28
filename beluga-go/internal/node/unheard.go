package node

import (
	"bytes"
	"os"
	"sync"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

const (
	maxUnheard = 64
	unheardFor = time.Hour
)

// unheard remembers files that were received and recorded while the sender was already gone, so it will send them
// again: the second offer is answered without making a second copy. In memory, bounded and short-lived, since to the
// protocol the resend looks like a user sending the same file twice.
type unheard struct {
	mu   sync.Mutex
	list []unheardFile // guarded by mu, oldest first
}

type unheardFile struct {
	pub    []byte
	name   string
	digest []byte
	size   uint64
	path   string
	at     time.Time
}

func (u *unheard) add(pub []byte, o *wire.FileOffer, path string, now time.Time) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.list = append(u.list, unheardFile{pub: pub, name: o.Name, digest: o.BLAKE3, size: o.Size, path: path, at: now})
	if len(u.list) > maxUnheard {
		u.list = u.list[len(u.list)-maxUnheard:]
	}
}

// take reports whether o is a resend of a remembered file that is still on disk, and forgets it.
func (u *unheard) take(pub []byte, o *wire.FileOffer, now time.Time) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	for i, f := range u.list {
		if !bytes.Equal(f.pub, pub) || f.name != o.Name || f.size != o.Size || !bytes.Equal(f.digest, o.BLAKE3) {
			continue
		}
		u.list = append(u.list[:i:i], u.list[i+1:]...)
		fi, err := os.Stat(f.path)
		return err == nil && fi.Mode().IsRegular() && uint64(fi.Size()) == f.size && now.Sub(f.at) <= unheardFor //nolint:gosec // sizes are ≥ 0
	}
	return false
}
