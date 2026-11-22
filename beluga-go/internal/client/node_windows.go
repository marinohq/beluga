//go:build windows

package client

import (
	"os"
	"syscall"
)

// childAttr starts belugad in its own process group, without a console window of its own.
func childAttr() *syscall.SysProcAttr {
	const createNoWindow = 0x08000000 // CREATE_NO_WINDOW
	return &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | createNoWindow, HideWindow: true}
}

// terminate stops the node. Windows has no SIGTERM for console programs started without a console, so this is
// TerminateProcess; the store is SQLite with a journal and survives it, and the next start replaces the socket.
func terminate(p *os.Process) error { return p.Kill() }
