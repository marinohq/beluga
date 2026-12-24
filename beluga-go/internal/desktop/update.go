package desktop

import (
	"strings"

	"github.com/marinohq/beluga/beluga-go/internal/client"
	"github.com/marinohq/beluga/beluga-go/internal/update"
)

// CheckUpdate asks the node whether a newer Beluga is out (update.check). The page asks at start and once a day,
// unless Settings turned it off. It waits for the network, so it gets a connection of its own: calls on the shared one
// run one at a time, and the whole app would wait with it.
func (s *Service) CheckUpdate() (update.Result, error) {
	var r update.Result
	err := client.LongCall(s.API, "update.check", nil, &r)
	return r, err
}

// ReleaseURL is url when it is one of this project's release pages or files, else "": the page may only open those.
func ReleaseURL(url string) string {
	if strings.ContainsAny(url, " \t\r\n\"'<>\\") {
		return ""
	}
	if strings.HasPrefix(url, update.PagePrefix) || strings.HasPrefix(url, update.DownloadPrefix) {
		return url
	}
	return ""
}
