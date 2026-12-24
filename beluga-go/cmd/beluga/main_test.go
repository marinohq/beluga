package main

import (
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// Whatever a contact's clock said, the history can be printed.
func TestClock(t *testing.T) {
	t.Parallel()
	last := time.UnixMilli(client.MaxSentAtMS).Format("15:04:05")
	for in, want := range map[float64]string{
		0: time.UnixMilli(0).Format("15:04:05"), -5: time.UnixMilli(0).Format("15:04:05"), 9e15: last, 1 << 63: last, 1e300: last,
		1763400000000: time.UnixMilli(1763400000000).Format("15:04:05"),
	} {
		if got := clock(in); got != want {
			t.Errorf("%g: %s, want %s", in, got, want)
		}
	}
}

func TestCall(t *testing.T) {
	method, params, show, err := parse("call", []string{"chat.react", `{"contact":"bob","id":"x","emoji":"🐋"}`})
	if err != nil || method != "chat.react" || params["emoji"] != "🐋" || show == nil {
		t.Fatalf("%q %v %v", method, params, err)
	}
	if m, p, _, err := parse("call", []string{"receipts.get"}); err != nil || m != "receipts.get" || p != nil {
		t.Fatalf("%q %v %v", m, p, err)
	}
	for _, bad := range [][]string{{}, {"x", "[1]"}, {"x", "null"}, {"x", "{"}} {
		if _, _, _, err := parse("call", bad); err == nil {
			t.Errorf("call %q accepted", bad)
		}
	}
}

// A photo loses where and when it was taken unless the user says otherwise.
func TestFileCleansByDefault(t *testing.T) {
	for _, c := range []struct {
		args  []string
		clean bool
	}{{[]string{"bob", "a.jpg"}, true}, {[]string{"bob", "a.jpg", "--original"}, false}} {
		method, params, _, err := parse("file", c.args)
		if err != nil || method != "file.send" || params["clean"] != c.clean {
			t.Errorf("%v: %q %v %v", c.args, method, params, err)
		}
	}
	if _, _, _, err := parse("file", []string{"bob", "a.jpg", "b.jpg"}); err == nil {
		t.Error("a second file was dropped without a word")
	}
}
