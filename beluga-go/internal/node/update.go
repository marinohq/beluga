package node

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/onion"
	"github.com/marinohq/beluga/beluga-go/internal/update"
	"github.com/marinohq/beluga/beluga-go/internal/version"
)

// updateKeep is how long a check's answer is reused: the apps ask at start and once a day, and a person may ask more
// often (beluga update), but GitHub is asked at most once an hour.
const updateKeep = time.Hour

// updateTimeout bounds one check; through Tor a first connection takes a few seconds.
const updateTimeout = time.Minute

type updateCache struct {
	mu  sync.Mutex
	at  time.Time     // guarded by mu
	res update.Result // guarded by mu
}

// CheckUpdate says whether a newer Beluga is out and what changed in it. It asks through Tor while tor runs, so
// GitHub doesn't learn this device's address, and directly when there is no tor or GitHub turned the Tor exit away
// (it sometimes refuses them all): an update that never shows up would leave people on a broken version. It sends
// nothing about this node.
func (n *Node) CheckUpdate(ctx context.Context) (update.Result, error) {
	n.upd.mu.Lock()
	defer n.upd.mu.Unlock()
	if !n.upd.at.IsZero() && time.Since(n.upd.at) < updateKeep {
		return n.upd.res, nil
	}
	ctx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()
	var res update.Result
	err := errNoTor
	if tor := n.tor.Load(); tor != nil {
		res, err = update.Check(ctx, torClient(tor), version.Version)
	}
	if err != nil {
		if !errors.Is(err, errNoTor) {
			slog.Debug("update check through tor failed: asking directly", "err", err)
		}
		res, err = update.Check(ctx, directClient(), version.Version)
	}
	if err != nil {
		return update.Result{}, err
	}
	n.upd.at, n.upd.res = time.Now(), res
	return res, nil
}

var errNoTor = errors.New("node: no tor")

// directClient is an HTTP client that never uses an environment proxy: it would see the request.
func directClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return &http.Client{Transport: tr, Timeout: updateTimeout}
}

// torClient is an HTTP client that dials through tor's SOCKS port (tor resolves the name).
func torClient(tor *onion.Tor) *http.Client {
	c := directClient()
	c.Transport.(*http.Transport).DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		p, err := strconv.Atoi(port)
		if err != nil {
			return nil, err
		}
		return onion.DialSocks(ctx, tor.Socks(), host, p)
	}
	return c
}
