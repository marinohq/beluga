package linkclean

import (
	"net/url"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, in, want string }{
		{"all gone", "https://example.org/a?utm_source=x&utm_medium=y", "https://example.org/a"},
		{"first, middle, last", "https://example.org/?fbclid=1&a=1&gclid=2&b=2&msclkid=3", "https://example.org/?a=1&b=2"},
		{"order and spelling stay", "https://example.org/?z=%2f&utm_id=1&a=b+c&a=%7E&Z", "https://example.org/?z=%2f&a=b+c&a=%7E&Z"},
		{"fragment stays", "https://example.org/a?utm_source=x#top?utm_source=y", "https://example.org/a#top?utm_source=y"},
		{"upper case", "HTTPS://Example.org/A?UTM_Source=x&q=1", "HTTPS://Example.org/A?q=1"},
		{"escaped name", "https://example.org/?%75tm_source=x&q=1", "https://example.org/?q=1"},
		{"no value", "https://example.org/?fbclid&q", "https://example.org/?q"},
		{"empty parts stay", "https://example.org/?&a=1&&fbclid=1&", "https://example.org/?&a=1&&"},
		{"user, port, odd path", "http://u:p@example.org:8080/a%2Fb/../c;d?fbclid=1", "http://u:p@example.org:8080/a%2Fb/../c;d"},
		{"youtube keeps the video and time", "https://www.youtube.com/watch?v=abc&si=xyz&t=42", "https://www.youtube.com/watch?v=abc&t=42"},
		{"youtu.be", "https://youtu.be/abc?si=xyz&t=42", "https://youtu.be/abc?t=42"},
		{"x", "https://x.com/a/status/1?s=46&t=abc", "https://x.com/a/status/1"},
		{"spotify", "https://open.spotify.com/track/1?si=abc", "https://open.spotify.com/track/1"},
		{"instagram", "https://www.instagram.com/p/abc/?igsh=abc", "https://www.instagram.com/p/abc/"},

		{"nothing known", "https://example.org/?id=7&page=2", ""},
		{"a name that only starts like one", "https://example.org/?utm_sources=1&my_utm_source=2&utm=3", ""},
		{"another site's parameter", "https://example.org/?si=1&t=2&s=3&ref=4&feature=5", ""},
		{"a host that only ends like a site", "https://notx.com/?s=1&t=2", ""},
		{"a site inside another", "https://x.com.example.org/?s=1", ""},
		{"parameter in the path", "https://example.org/utm_source=x", ""},
		{"parameter in the fragment", "https://example.org/#/?utm_source=x", ""},
		{"parameter in a value", "https://example.org/?next=https%3A%2F%2Fa.b%2F%3Futm_source%3Dx", ""},
		{"semicolons", "https://example.org/?utm_source=x;id=7", ""},
		{"no query", "https://example.org/", ""},
		{"not the web", "mailto:a@b.c?utm_source=x", ""},
		{"invite", "beluga://invite/abc?utm_source=x", ""},
		{"script", "javascript:alert(1)?utm_source=x", ""},
		{"relative", "/a?utm_source=x", ""},
		{"no host", "https:///a?utm_source=x", ""},
		{"not a URL", "https://exa mple.org/?utm_source=x", ""},
		{"empty", "", ""},
	} {
		want, changes := c.want, true
		if want == "" {
			want, changes = c.in, false
		}
		if got, changed := Clean(c.in); got != want || changed != changes {
			t.Errorf("%s: %q, %v; want %q, %v", c.name, got, changed, want, changes)
		}
	}
}

// What stays is a part of what was there, in the same order; host, path and fragment are the same; and once is enough.
func FuzzClean(f *testing.F) {
	for _, s := range []string{
		"https://example.org/a?utm_source=x&b=1#c", "https://www.youtube.com/watch?v=a&si=b&t=4", "http://[::1]:80/?%66bclid=1&&",
		"https://x.com/?s=1;t=2&t=3", "HTTP://a/?#?fbclid", "https://a/?utm_source=%zz&fbclid=%zz", "mailto:a?fbclid=1", "https://a?fbclid",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out, changed := Clean(in)
		if changed != (out != in) {
			t.Fatalf("%q: changed %v, got %q", in, changed, out)
		}
		if again, more := Clean(out); more {
			t.Fatalf("%q: %q, and then %q", in, out, again)
		}
		if !changed {
			return
		}
		a, err := url.Parse(in)
		if err != nil {
			t.Fatalf("changed %q, which is no URL", in)
		}
		b, err := url.Parse(out)
		if err != nil {
			t.Fatalf("%q became %q: %v", in, out, err)
		}
		if a.Scheme != b.Scheme || a.Host != b.Host || a.EscapedPath() != b.EscapedPath() || a.EscapedFragment() != b.EscapedFragment() || a.User.String() != b.User.String() {
			t.Fatalf("%q became %q", in, out)
		}
		before := strings.Split(a.RawQuery, "&")
		if b.RawQuery == "" {
			return
		}
		for part := range strings.SplitSeq(b.RawQuery, "&") {
			for len(before) > 0 && before[0] != part {
				before = before[1:]
			}
			if len(before) == 0 {
				t.Fatalf("%q became %q: %q is new or moved", in, out, part)
			}
			before = before[1:]
		}
	})
}
