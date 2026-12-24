package p2p

import (
	"testing"

	"github.com/libp2p/go-libp2p/core/network"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

// On a small device all connections together get 128 MiB, whatever the machine has.
func TestSmallDeviceLimits(t *testing.T) {
	t.Parallel()
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHost(id, Config{Listen: []string{"/ip4/127.0.0.1/tcp/0"}, SmallDevice: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	err = h.Network().ResourceManager().ViewSystem(func(s network.ResourceScope) error {
		span, err := s.BeginSpan()
		if err != nil {
			return err
		}
		defer span.Done()
		if err := span.ReserveMemory(100<<20, network.ReservationPriorityAlways); err != nil {
			t.Errorf("100 MiB refused: %v", err)
		}
		if err := span.ReserveMemory(100<<20, network.ReservationPriorityAlways); err == nil {
			t.Error("200 MiB granted")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
