package desktop

import (
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/update"
)

// busyNode is a node whose shared connection must stay free: a slow call has to come through CallLong.
type busyNode struct {
	fakeNode
	long []string
}

func (n *busyNode) CallLong(method string, _, out any) error {
	n.long = append(n.long, method)
	*out.(*update.Result) = update.Result{Latest: "0.2.0", Newer: true}
	return nil
}

// The check waits for the network, up to a minute through a slow Tor. On the shared connection it held up everything
// else: a name typed at the first start wasn't saved until GitHub had answered.
func TestUpdateCheckLeavesTheSharedConnectionFree(t *testing.T) {
	t.Parallel()
	n := &busyNode{}
	r, err := (&Service{API: n}).CheckUpdate()
	if err != nil || !r.Newer || r.Latest != "0.2.0" {
		t.Fatalf("%+v, %v", r, err)
	}
	if len(n.long) != 1 || len(n.calls) != 0 {
		t.Fatalf("own connection: %v, shared connection: %v", n.long, n.calls)
	}
}

func TestReleaseURL(t *testing.T) {
	t.Parallel()
	for url, ok := range map[string]bool{
		"https://github.com/marinohq/beluga/releases/tag/v0.1.0-alpha.7":                                       true,
		"https://github.com/marinohq/beluga/releases/download/v0.1.0-alpha.7/beluga-desktop-0.1.0-alpha.7.deb": true,
		"https://github.com/marinohq/beluga/pulls":                                                             false,
		"https://github.com/other/beluga/releases/tag/v1.0.0":                                                  false,
		"https://github.com/marinohq/beluga/releases/tag/v1 javascript:x":                                      false,
		"file:///etc/passwd": false,
	} {
		if got := ReleaseURL(url) != ""; got != ok {
			t.Errorf("%s: %v", url, got)
		}
	}
}

// The dismissed version is kept only when it looks like one.
func TestUpdateSettings(t *testing.T) {
	t.Parallel()
	if s := (Settings{UpdateDismissed: "0.1.0-alpha.7"}).normalize(); s.UpdateDismissed != "0.1.0-alpha.7" {
		t.Fatalf("%q", s.UpdateDismissed)
	}
	if s := (Settings{UpdateDismissed: "<script>"}).normalize(); s.UpdateDismissed != "" {
		t.Fatalf("%q", s.UpdateDismissed)
	}
}
