package update

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestVersionOrder(t *testing.T) {
	t.Parallel()
	// Ascending, as Semantic Versioning orders them.
	order := []string{"0.1.0-alpha.2", "0.1.0-alpha.6", "0.1.0-alpha.10", "0.1.0-beta", "0.1.0-beta.2", "0.1.0", "0.1.1", "0.2.0", "1.0.0"}
	for i, x := range order {
		for j, y := range order {
			a, _ := parse(x)
			b, _ := parse(y)
			if got := a.less(b); got != (i < j) {
				t.Errorf("%s < %s: %v", x, y, got)
			}
		}
	}
	a, _ := parse("0.1.0-alpha.6+debuglog")
	b, _ := parse("0.1.0-alpha.6")
	if a.less(b) || b.less(a) {
		t.Error("build metadata changed the order")
	}
	for _, bad := range []string{"dev", "", "1.2", "1.2.x", "1.2.3-", "v1..3", "1.2.3-a/../x", "1.2.3-a..b"} {
		if _, ok := parse(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}

const feed = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry><link rel="alternate" type="text/html" href="https://github.com/marinohq/beluga/releases/tag/v0.1.0-alpha.6"/></entry>
  <entry><link rel="alternate" type="text/html" href="https://github.com/marinohq/beluga/releases/tag/v0.1.0-alpha.7"/></entry>
  <entry><link rel="alternate" type="text/html" href="https://evil.example/releases/tag/v9.0.0"/></entry>
  <entry><link rel="alternate" type="text/html" href="https://github.com/marinohq/beluga/releases/tag/nightly"/></entry>
</feed>`

// serve answers like GitHub: the feed, and NOTES.md for alpha.7 only. It records what was asked.
func serve(t *testing.T, asked *[]string) *http.Client {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.URL.Path)
		if r.Header.Get("User-Agent") != "beluga" || r.Header.Get("Cookie") != "" {
			http.Error(w, "unexpected headers", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/marinohq/beluga/releases.atom":
			_, _ = w.Write([]byte(feed))
		case "/marinohq/beluga/releases/download/v0.1.0-alpha.7/NOTES.md":
			_, _ = w.Write([]byte("### Fixed\r\n\r\n- **Tor works.**\r\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := srv.Client()
	tr := c.Transport.(*http.Transport).Clone()
	addr := srv.Listener.Addr().String()
	dial := tr.DialContext
	tr.TLSClientConfig.ServerName = "example.com" // httptest's certificate; the request still says github.com
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) { return dial(ctx, network, addr) }
	c.Transport = tr
	return c
}

// The newest release wins whatever the feed's order, and links that leave this project's releases are ignored.
// Notes are fetched only when there is something newer.
func TestCheck(t *testing.T) {
	t.Parallel()
	var asked []string
	c := serve(t, &asked)
	res, err := Check(context.Background(), c, "v0.1.0-alpha.6")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Newer || res.Current != "0.1.0-alpha.6" || res.Latest != "0.1.0-alpha.7" ||
		res.URL != PagePrefix+"v0.1.0-alpha.7" || res.Download != DownloadPrefix+"v0.1.0-alpha.7/" {
		t.Fatalf("%+v", res)
	}
	if res.Notes != "### Fixed\n\n- **Tor works.**" {
		t.Fatalf("notes %q", res.Notes)
	}
	asked = nil
	if res, _ := Check(context.Background(), c, "0.1.0-alpha.7"); res.Newer || res.Notes != "" || len(asked) != 1 {
		t.Fatalf("up to date: %+v, asked %v", res, asked)
	}
	if res, _ := Check(context.Background(), c, "dev"); res.Newer || res.Latest != "0.1.0-alpha.7" {
		t.Fatalf("dev build: %+v", res)
	}
}

func TestNotesCut(t *testing.T) {
	t.Parallel()
	got := notes(strings.Repeat("é", maxNotes))
	if len(got) > maxNotes+len("…") || !strings.HasSuffix(got, "…") || !utf8.ValidString(got) {
		t.Fatalf("len %d", len(got))
	}
}
