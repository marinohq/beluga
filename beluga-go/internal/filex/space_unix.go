//go:build linux || darwin

package filex

import "golang.org/x/sys/unix"

// FreeSpace reports the bytes available to this user on the volume holding dir.
func FreeSpace(dir string) (uint64, bool) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return st.Bavail * uint64(st.Bsize), true //nolint:gosec // block size is positive
}
