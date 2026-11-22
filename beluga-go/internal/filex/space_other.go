//go:build !linux && !darwin

package filex

// FreeSpace is unknown on this platform; callers skip the check.
func FreeSpace(string) (uint64, bool) { return 0, false }
