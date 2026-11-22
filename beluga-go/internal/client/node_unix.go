//go:build unix && !linux

package client

import (
	"os"
	"syscall"
)

// childAttr puts belugad in its own process group; see node_linux.go. (macOS and the BSDs have no Pdeathsig: a
// crashed app leaves the node running, and the next start attaches to it.)
func childAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// terminate asks the node to shut down cleanly.
func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
