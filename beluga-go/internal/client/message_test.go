package client

import (
	"encoding/json"
	"testing"
)

// QA MF3: one number that doesn't fit must not take the whole conversation along (the node may be an older one).
func TestMessageOfAnyTime(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]int64{
		`1763400000000`: 1763400000000, `0`: 0, `-1`: 0, `253402300799999`: MaxSentAtMS, `253402300800000`: MaxSentAtMS,
		`9000000000000000`: MaxSentAtMS, `9223372036854775808`: MaxSentAtMS, `18446744073709551615`: MaxSentAtMS,
		`1e300`: MaxSentAtMS, `1e999`: MaxSentAtMS, `-1e999`: 0, `1.5`: 1,
	} {
		var m []Message
		err := json.Unmarshal([]byte(`[{"id":"aa","text":"hi","outgoing":true,"sent_at_ms":`+in+`,"file":{"name":"x","size":3}}]`), &m)
		if err != nil || len(m) != 1 || m[0].SentAtMS != want || m[0].ID != "aa" || !m[0].Outgoing || m[0].File.Size != 3 {
			t.Errorf("%s: %+v %v", in, m, err)
		}
	}
	var m Message
	if err := json.Unmarshal([]byte(`{"id":"aa"}`), &m); err != nil || m.SentAtMS != 0 {
		t.Errorf("%+v %v", m, err)
	}
	if err := json.Unmarshal([]byte(`{"id":5}`), &m); err == nil {
		t.Error("took a number for an id")
	}
}
