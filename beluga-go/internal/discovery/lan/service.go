package lan

import (
	"context"
	"log/slog"
	"net"
	"time"
)

// Interval is how often a node announces itself.
const Interval = 15 * time.Second

// Found reports a contact heard on the LAN: its public key, the sender's IP and the beacon's port.
type Found func(pub []byte, ip net.IP, port int)

// Config wires the service to the node. OwnKeys gives the keys for this node's tags (one per contact) and
// ContactKeys each contact's key for its own tags, by public key; both are called every round.
type Config struct {
	Port        uint64
	OwnKeys     func() [][]byte
	ContactKeys func() map[string][]byte
	Found       Found
}

// Service announces this node to its contacts and reports beacons from them.
type Service struct {
	recv *net.UDPConn
	send *net.UDPConn
	stop context.CancelFunc
	done chan struct{}
}

// Start joins the group and announces at once and every Interval until Close.
func Start(cfg Config) (*Service, error) {
	group := &net.UDPAddr{IP: net.ParseIP(Group), Port: Port}
	recv, err := net.ListenMulticastUDP("udp4", nil, group) // SO_REUSEADDR: several nodes on one host
	if err != nil {
		return nil, err
	}
	send, err := net.DialUDP("udp4", nil, group)
	if err != nil {
		_ = recv.Close()
		return nil, err
	}
	setMulticastTTL1(send) // never routed off the LAN (also the kernel default)
	ctx, stop := context.WithCancel(context.Background())
	s := &Service{recv: recv, send: send, stop: stop, done: make(chan struct{})}
	go s.listen(cfg)
	go s.announce(ctx, cfg)
	return s, nil
}

func (s *Service) announce(ctx context.Context, cfg Config) {
	tick := time.NewTicker(Interval)
	defer tick.Stop()
	for {
		msgs, err := Make(cfg.OwnKeys(), cfg.Port, TransportLibp2p, nil)
		if err == nil {
			for _, m := range msgs {
				_, _ = s.send.Write(m) // no route (offline): try again next round
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) listen(cfg Config) {
	defer close(s.done)
	buf := make([]byte, MaxLen+1)
	for {
		n, from, err := s.recv.ReadFromUDP(buf)
		if err != nil {
			return // closed
		}
		b, err := Decode(buf[:n])
		if err != nil || b.Transport != TransportLibp2p {
			continue // garbage, or a Python node: its port speaks another transport (ADR 0004)
		}
		if pub, ok := Recognise(b, cfg.ContactKeys()); ok {
			slog.Debug("contact beacon heard on the LAN") // never the address or key
			cfg.Found(pub, from.IP, int(b.Port))          //nolint:gosec // checked to be 1-65535
		}
	}
}

// Close stops announcing and listening.
func (s *Service) Close() error {
	s.stop()
	_ = s.send.Close()
	err := s.recv.Close()
	<-s.done
	return err
}
