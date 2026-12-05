// Package update asks the project's GitHub releases whether a newer Beluga is out, and what changed in it.
//
// It reads the releases feed (Atom) and the newest release's NOTES.md (its CHANGELOG section, attached by the
// release workflow): two GETs with no cookie, no identifier and a fixed User-Agent. GitHub's REST API is not used: it
// refuses requests from Tor exits (its per-address limit is shared by everyone behind one), and the node sends these
// through Tor when it can. Nothing is downloaded or installed here: the apps show the notes and a link, and the person
// decides. An Android phone installs only an APK signed with the same key as the app it replaces, so a swapped
// download can't install.
package update

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FeedURL lists the project's releases, newest first (pre-releases included: every release so far is one).
const FeedURL = "https://github.com/marinohq/beluga/releases.atom"

// PagePrefix is where a release's page is: PagePrefix + tag.
const PagePrefix = "https://github.com/marinohq/beluga/releases/tag/"

// DownloadPrefix is where a release's files are: DownloadPrefix + tag + "/" + name.
const DownloadPrefix = "https://github.com/marinohq/beluga/releases/download/"

// NotesAsset is the release file with what changed: the version's CHANGELOG section, Markdown.
const NotesAsset = "NOTES.md"

const (
	maxFeed  = 1 << 20 // about 30 KiB today
	maxNotes = 8 << 10 // the notes shown for one release
)

// ErrCheck means the release feed couldn't be fetched or read.
var ErrCheck = errors.New("update: check failed")

// Result is what a check found. Newer is false for a build without a release version ("dev").
type Result struct {
	Current  string `json:"current"`
	Latest   string `json:"latest"`
	Newer    bool   `json:"newer"`
	URL      string `json:"url"`      // the release page
	Download string `json:"download"` // the release's files: Download + name (beluga-android-<latest>-arm64.apk, …)
	Notes    string `json:"notes"`    // what changed, plain Markdown, at most 8 KiB; "" when the release has none
}

// Check reads the release feed with client, compares the newest release with current (this build's version, with or
// without a leading "v"), and fetches that release's notes when it is newer.
func Check(ctx context.Context, client *http.Client, current string) (Result, error) {
	feed, err := get(ctx, client, FeedURL, maxFeed)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrCheck, err)
	}
	tags, err := feedTags(feed)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrCheck, err)
	}
	res := pick(tags, current)
	if res.Newer {
		// Notes are a nicety: a release without them (older ones) or a failed fetch still says it is out.
		if b, err := get(ctx, client, res.Download+NotesAsset, maxNotes+1); err == nil {
			res.Notes = notes(string(b))
		}
	}
	return res, nil
}

func get(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "beluga") // it names no version or platform
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// feedTags returns the release tags in an Atom feed of releases, from each entry's link to its release page.
func feedTags(b []byte) ([]string, error) {
	var feed struct {
		Entries []struct {
			Links []struct {
				Rel  string `xml:"rel,attr"`
				Href string `xml:"href,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(b, &feed); err != nil {
		return nil, err
	}
	var tags []string
	for _, e := range feed.Entries {
		for _, l := range e.Links {
			if tag, ok := strings.CutPrefix(l.Href, PagePrefix); ok && (l.Rel == "" || l.Rel == "alternate") {
				tags = append(tags, tag)
			}
		}
	}
	return tags, nil
}

// pick finds the newest release tag and compares it with current.
func pick(tags []string, current string) Result {
	cur := strings.TrimPrefix(current, "v")
	res := Result{Current: cur}
	var best string
	var bestV version
	for _, tag := range tags {
		v, ok := parse(tag)
		if !ok || !strings.HasPrefix(tag, "v") {
			continue
		}
		if best == "" || bestV.less(v) {
			best, bestV = tag, v
		}
	}
	if best == "" {
		return res
	}
	res.Latest = strings.TrimPrefix(best, "v")
	res.URL = PagePrefix + best
	res.Download = DownloadPrefix + best + "/"
	if cv, ok := parse(cur); ok {
		res.Newer = cv.less(bestV)
	}
	return res
}

// notes cleans a NOTES.md for showing: Unix line ends, trimmed, at most maxNotes bytes of valid UTF-8.
func notes(body string) string {
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if len(body) > maxNotes {
		body = body[:maxNotes]
		for !utf8.ValidString(body) {
			body = body[:len(body)-1]
		}
		body += "…"
	}
	return body
}

// version is a release version: MAJOR.MINOR.PATCH with an optional pre-release ("alpha.6").
type version struct {
	core [3]int
	pre  []string // empty for a final release, which sorts after all its pre-releases
}

func parse(s string) (version, bool) {
	s = strings.TrimPrefix(s, "v")
	s, _, _ = strings.Cut(s, "+") // build metadata ("+onionfix") doesn't order versions (SemVer §10)
	core, pre, hasPre := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return version{}, false
	}
	var v version
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p == "" || strings.HasPrefix(p, "+") {
			return version{}, false
		}
		v.core[i] = n
	}
	if hasPre {
		v.pre = strings.Split(pre, ".")
		for _, id := range v.pre {
			if id == "" || strings.ContainsAny(id, "/?#%") {
				return version{}, false
			}
		}
	}
	return v, true
}

// less orders versions as Semantic Versioning does (§11).
func (a version) less(b version) bool {
	for i := range a.core {
		if a.core[i] != b.core[i] {
			return a.core[i] < b.core[i]
		}
	}
	switch {
	case len(a.pre) == 0:
		return false
	case len(b.pre) == 0:
		return true
	}
	for i := 0; i < len(a.pre) && i < len(b.pre); i++ {
		x, y := a.pre[i], b.pre[i]
		xn, xerr := strconv.Atoi(x)
		yn, yerr := strconv.Atoi(y)
		switch {
		case xerr == nil && yerr == nil:
			if xn != yn {
				return xn < yn
			}
		case xerr == nil:
			return true // numbers sort before words
		case yerr == nil:
			return false
		case x != y:
			return x < y
		}
	}
	return len(a.pre) < len(b.pre)
}
