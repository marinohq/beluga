package p2p

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/transport"
	"github.com/libp2p/go-libp2p/p2p/net/swarm"
	ma "github.com/multiformats/go-multiaddr"
	manet "github.com/multiformats/go-multiaddr/net"
)

// OnionPort is the virtual port of a node's onion service.
const OnionPort = 7401

// onionDelay is how long the swarm waits before dialing an onion address, so a direct route or a contact's relay,
// both much faster, wins whenever there is one (ADR 0018: Tor is the last route).
const onionDelay = 3 * time.Second

// ErrNoOnion means no onion route is up: no tor here, or not started yet.
var ErrNoOnion = errors.New("p2p: no onion route")

// OnionRoute is what the onion transport needs from a running tor: a way out to onion services, and the local
// listener its own onion service forwards to.
type OnionRoute struct {
	// Dial connects to an onion service (56-character ID, without ".onion") through tor.
	Dial func(ctx context.Context, id string, port int) (net.Conn, error)
	// ID is this node's own onion service; Listener receives what tor forwards to it.
	ID       string
	Listener net.Listener
}

// Onion carries libp2p connections over Tor onion services (/onion3/<id>:<port>). It is built with the host and
// does nothing until the node gives it a route (SetRoute), once tor is up. Its connections are ordinary,
// unlimited ones: Tor has no data cap, only latency.
type Onion struct {
	mu    sync.Mutex
	route *OnionRoute         // guarded by mu
	warm  map[string]warmConn // guarded by mu; by "<id>:<port>", streams Warm opened for the next Dial
}

// NewOnion returns the transport, unconnected; libp2p.Transport(o.constructor) adds it to a host.
func NewOnion() *Onion { return &Onion{} }

// onionTransport is the Onion as one host's transport, with that host's upgrader. libp2p builds more than one host
// from a node's transports (its NAT service dials back from hosts with throwaway keys), so each gets its own: one
// upgrader shared by all of them would make the node's onion address answer under whichever key came last.
type onionTransport struct {
	*Onion
	up    transport.Upgrader
	rcmgr network.ResourceManager
}

func (o *Onion) constructor(up transport.Upgrader, rcmgr network.ResourceManager) *onionTransport {
	return &onionTransport{Onion: o, up: up, rcmgr: rcmgr}
}

// SetRoute makes the transport usable (nil: unusable again, when tor stopped).
func (o *Onion) SetRoute(r *OnionRoute) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.route = r
	if r == nil {
		for k, w := range o.warm {
			_ = w.c.Close()
			delete(o.warm, k)
		}
	}
}

// warmConn is a stream to an onion service that tor has already set up, waiting for the swarm's dial.
type warmConn struct {
	c     net.Conn
	route *OnionRoute
}

// WarmFor bounds how long a stream from Warm waits for the dial it was made for. The other side's node is waiting
// too: its upgrader gives an incoming connection 15 s to finish the handshake.
const WarmFor = 10 * time.Second

// Warm reaches the onion service at a through tor and keeps the stream for the next Dial to it, for at most WarmFor.
// The first connection to an onion service fetches its descriptor and builds introduction and rendezvous circuits,
// which often takes longer than the 15 s the swarm gives one address; Warm runs under ctx alone, so the caller gives
// it the time that takes, then dials at once.
func (o *Onion) Warm(ctx context.Context, a ma.Multiaddr) error {
	r := o.current()
	if r == nil {
		return ErrNoOnion
	}
	id, port, err := onionTarget(a)
	if err != nil {
		return err
	}
	c, err := r.Dial(ctx, id, port)
	if err != nil {
		return err
	}
	key := id + ":" + strconv.Itoa(port)
	o.mu.Lock()
	if o.route != r { // tor stopped meanwhile
		o.mu.Unlock()
		_ = c.Close()
		return ErrNoOnion
	}
	if o.warm == nil {
		o.warm = map[string]warmConn{}
	}
	if old, ok := o.warm[key]; ok {
		_ = old.c.Close()
	}
	o.warm[key] = warmConn{c: c, route: r}
	o.mu.Unlock()
	time.AfterFunc(WarmFor, func() { o.dropWarm(key, c) })
	return nil
}

// takeWarm returns the stream Warm kept for key on route r, if there is one.
func (o *Onion) takeWarm(key string, r *OnionRoute) net.Conn {
	o.mu.Lock()
	defer o.mu.Unlock()
	w, ok := o.warm[key]
	if !ok || w.route != r {
		return nil
	}
	delete(o.warm, key)
	return w.c
}

// dropWarm closes c if no Dial took it.
func (o *Onion) dropWarm(key string, c net.Conn) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if w, ok := o.warm[key]; ok && w.c == c {
		delete(o.warm, key)
		_ = c.Close()
	}
}

func (o *Onion) current() *OnionRoute {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.route
}

// Up reports whether a route is set: tor runs and this node's onion service is published.
func (o *Onion) Up() bool { return o.current() != nil }

// IsOnion reports whether a is an onion address.
func IsOnion(a ma.Multiaddr) bool {
	_, err := a.ValueForProtocol(ma.P_ONION3)
	return err == nil
}

// OnionAddr is a node's onion multiaddr.
func OnionAddr(id string, port int) (ma.Multiaddr, error) {
	return ma.NewMultiaddr(fmt.Sprintf("/onion3/%s:%d", id, port))
}

func onionTarget(a ma.Multiaddr) (string, int, error) {
	v, err := a.ValueForProtocol(ma.P_ONION3)
	if err != nil {
		return "", 0, err
	}
	id, port, ok := strings.Cut(v, ":")
	p, perr := strconv.Atoi(port)
	if !ok || perr != nil || len(id) != 56 {
		return "", 0, fmt.Errorf("p2p: bad onion address %q", v)
	}
	return id, p, nil
}

// Dial reaches p's onion service through tor, then runs the usual Noise and yamux upgrade: the peer is
// authenticated by its key as on any other transport.
func (o *onionTransport) Dial(ctx context.Context, raddr ma.Multiaddr, p peer.ID) (transport.CapableConn, error) {
	r := o.current()
	if r == nil {
		return nil, ErrNoOnion
	}
	id, port, err := onionTarget(raddr)
	if err != nil {
		return nil, err
	}
	scope, err := o.rcmgr.OpenConnection(network.DirOutbound, false, raddr)
	if err != nil {
		return nil, err
	}
	if err := scope.SetPeer(p); err != nil {
		scope.Done()
		return nil, err
	}
	c := o.takeWarm(id+":"+strconv.Itoa(port), r)
	if c == nil {
		if c, err = r.Dial(ctx, id, port); err != nil {
			scope.Done()
			return nil, err
		}
	}
	local, _ := OnionAddr(r.ID, OnionPort)
	cc, err := o.up.Upgrade(ctx, o, &onionConn{Conn: c, local: local, remote: raddr}, network.DirOutbound, p, scope)
	if err != nil {
		scope.Done()
		return nil, err
	}
	return cc, nil
}

// CanDial is true for onion addresses while a route is up.
func (o *onionTransport) CanDial(a ma.Multiaddr) bool {
	if o.current() == nil {
		return false
	}
	_, _, err := onionTarget(a)
	return err == nil
}

// Listen accepts what tor forwards to this node's own onion service; laddr must be that service's address.
func (o *onionTransport) Listen(laddr ma.Multiaddr) (transport.Listener, error) {
	r := o.current()
	if r == nil {
		return nil, ErrNoOnion
	}
	if id, _, err := onionTarget(laddr); err != nil || id != r.ID {
		return nil, fmt.Errorf("p2p: not this node's onion service: %s", laddr)
	}
	ml := &onionListener{l: r.Listener, addr: laddr}
	return o.up.UpgradeGatedMaListener(o, o.up.GateMaListener(ml)), nil
}

// Protocols is the multiaddr protocol this transport handles.
func (o *onionTransport) Protocols() []int { return []int{ma.P_ONION3} }

// Proxy is true: tor carries the connection.
func (o *onionTransport) Proxy() bool { return true }

// onionConn is a stream through tor seen as a multiaddr connection. Who is on the other side of an inbound one,
// tor doesn't say: its remote address is this node's own onion address, which no contact's address book keeps
// (Announced drops it, AddrsFor takes hints only).
type onionConn struct {
	net.Conn
	local, remote ma.Multiaddr
}

func (c *onionConn) LocalMultiaddr() ma.Multiaddr  { return c.local }
func (c *onionConn) RemoteMultiaddr() ma.Multiaddr { return c.remote }

type onionListener struct {
	l    net.Listener
	addr ma.Multiaddr
}

func (l *onionListener) Accept() (manet.Conn, error) {
	c, err := l.l.Accept()
	if err != nil {
		return nil, err
	}
	return &onionConn{Conn: c, local: l.addr, remote: l.addr}, nil
}

func (l *onionListener) Close() error            { return l.l.Close() }
func (l *onionListener) Addr() net.Addr          { return l.l.Addr() }
func (l *onionListener) Multiaddr() ma.Multiaddr { return l.addr }

// onionLast is libp2p's dial ranking with onion addresses after everything else: a direct route or a relay is
// tried first, and Tor only once they had onionDelay to answer.
func onionLast(addrs []ma.Multiaddr) []network.AddrDelay {
	var rest, onions []ma.Multiaddr
	for _, a := range addrs {
		if _, err := a.ValueForProtocol(ma.P_ONION3); err == nil {
			onions = append(onions, a)
		} else {
			rest = append(rest, a)
		}
	}
	out := swarm.DefaultDialRanker(rest)
	var last time.Duration
	for _, d := range out {
		last = max(last, d.Delay)
	}
	for _, a := range onions {
		out = append(out, network.AddrDelay{Addr: a, Delay: last + onionDelay})
	}
	return out
}

var _ transport.Transport = (*onionTransport)(nil)
