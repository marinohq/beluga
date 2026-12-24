// Package mobile is the Go core of the Android app (beluga-android), bound with gomobile. The node runs inside the
// app; the app drives it with the local API's methods (spec/local-api.md) through Call, in-process, and gets the
// same events through a Listener. Keys never leave this package: Call returns only what the socket API returns.
//
// gomobile binds only simple signatures, so everything crosses as JSON strings.
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"

	"rsc.io/qr"

	"github.com/marinohq/beluga/beluga-go/internal/api"
	"github.com/marinohq/beluga/beluga-go/internal/keyring"
	"github.com/marinohq/beluga/beluga-go/internal/node"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/version"
)

// Listener receives node events as JSON objects (the local API's Event shapes). OnEvent runs on a Go thread.
type Listener interface {
	OnEvent(event string)
}

// listen is where the node accepts connections; tests use loopback.
var listen = p2p.DefaultListen

// Node is a running Beluga node inside the app.
type Node struct {
	n   *node.Node
	api api.Node

	mu     sync.Mutex
	cancel func() // guarded by mu; stops the event forwarder
}

// SetVersion tells the core the app's version (its versionName), before Start: gomobile builds carry no version of
// their own, and update.check compares it with the latest release.
func SetVersion(v string) {
	if v != "" {
		version.Version = v
	}
}

// Start opens (or creates) the node in dataDir. passphrase encrypts the identity at rest; the app keeps it in the
// Android Keystore, so the user never types one. downloads is where received files go. tor is the tor program for
// the onion route (ADR 0018), shipped as libTor.so in the app's native library folder; "" is none.
func Start(dataDir, downloads, passphrase, tor string) (*Node, error) {
	if dataDir == "" || passphrase == "" {
		return nil, errors.New("mobile: data directory and passphrase are required")
	}
	// The mobile profile: the defaults belugad uses, minus router port mapping (phones sit behind carrier NAT), tor only
	// while it is needed, and fixed limits for connections.
	n, err := node.New(node.Config{ //nolint:contextcheck // the node has its own lifetime, ended by Close
		DataDir: dataDir, Listen: listen, Downloads: downloads, Passphrase: []byte(passphrase),
		Protection: keyring.FromKeyring,                                                               // the Android Keystore wraps it
		LAN:        true, DHT: true, RelayService: p2p.RelayContacts, Tor: tor, OnionWhenNeeded: true, // battery
		SmallDevice: true,
	})
	if err != nil {
		return nil, err
	}
	return &Node{n: n, api: api.Adapt(n)}, nil
}

// Call runs one local-API method with params as a JSON object ("" for none) and returns the result as JSON. A
// failure returns an error whose text is the local API's code and message, "<code> <message>": gomobile passes only
// the text on. The message is safe to show (it never holds keys, invites or addresses).
func (m *Node) Call(method, params string) (string, error) {
	var raw json.RawMessage
	if params != "" {
		raw = json.RawMessage(params)
	}
	res, err := api.Dispatch(context.Background(), m.api, method, raw)
	if err != nil {
		return "", callError(err)
	}
	out, err := json.Marshal(res)
	if err != nil {
		return "", fmt.Errorf("mobile: %w", err)
	}
	return string(out), nil
}

func callError(err error) error {
	rpc := &api.Error{Code: api.CodeNode, Message: "internal error"}
	_ = errors.As(err, &rpc) // Dispatch always returns one
	return fmt.Errorf("%d %s", rpc.Code, rpc.Message)
}

// SetLocalAddrs gives the node the phone's IP addresses, one per line, from Android's ConnectivityManager: libp2p
// can't list them on Android 11+, and without them an invite holds only loopback and the onion address. Lines that
// aren't IP addresses are skipped; an IPv6 zone ("%wlan0") is dropped.
func (m *Node) SetLocalAddrs(lines string) {
	var ips []net.IP
	for line := range strings.Lines(lines) {
		host, _, _ := strings.Cut(strings.TrimSpace(line), "%")
		if ip := net.ParseIP(host); ip != nil {
			ips = append(ips, ip)
		}
	}
	m.n.SetLocalIPs(ips)
}

// SetListener sends every node event to l until Close or the next SetListener; nil stops forwarding.
func (m *Node) SetListener(l Listener) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if l == nil {
		return
	}
	events, unsubscribe := m.n.Subscribe()
	done := make(chan struct{})
	var once sync.Once
	m.cancel = func() { once.Do(func() { close(done); unsubscribe() }) }
	go func() {
		for {
			select {
			case <-done:
				return
			case ev, ok := <-events:
				if !ok {
					return
				}
				b, err := json.Marshal(ev)
				if err != nil {
					slog.Debug("mobile: event", "err", err)
					continue
				}
				l.OnEvent(string(b))
			}
		}
	}()
}

// Close stops the node.
func (m *Node) Close() error {
	m.SetListener(nil)
	return m.n.Close()
}

// QRCode draws text as a QR code PNG (8 px modules, quiet zone included), for invites and safety numbers.
func QRCode(text string) ([]byte, error) {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return nil, err
	}
	code.Scale = 8
	return code.PNG(), nil
}
