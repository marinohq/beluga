package client

import (
	"os"
	"syscall"
)

// childAttr puts belugad in its own process group (a Ctrl-C in the app's terminal reaches the app, which stops the
// node itself) and has the kernel stop it if the app dies without doing so (a crash, SIGKILL).
func childAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
}

// terminate asks the node to shut down cleanly.
func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
