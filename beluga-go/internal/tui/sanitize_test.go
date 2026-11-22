package tui

import "testing"

func TestCleanNeutralisesTerminalControl(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"hello":                   "hello",
		"\x1b[2J\x1b]0;title\x07": "\uFFFD[2J\uFFFD]0;title\uFFFD",
		"a\u009b31mb":             "a\uFFFD31mb",
		"evil\u202Egnp.exe":       "evilgnp.exe",
		"tab\there":               "tab    here",
		"line1\nline2":            "line1\nline2",
		"cr\r":                    "cr ",
	} {
		if got := clean(in, true); got != want {
			t.Errorf("clean(%q) = %q, want %q", in, got, want)
		}
	}
	if got := clean("two\nlines", false); got != "two lines" {
		t.Errorf("single-line clean kept a newline: %q", got)
	}
}
