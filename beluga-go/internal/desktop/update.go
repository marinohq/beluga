package desktop

import (
	"strings"

	"github.com/marinohq/beluga/beluga-go/internal/update"
)

// CheckUpdate asks the node whether a newer Beluga is out (update.check). The page asks at start and once a day,
// unless Settings turned it off.
func (s *Service) CheckUpdate() (update.Result, error) {
	var r update.Result
	return r, s.API.Call("update.check", nil, &r)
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
