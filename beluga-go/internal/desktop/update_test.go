package desktop

import "testing"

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
