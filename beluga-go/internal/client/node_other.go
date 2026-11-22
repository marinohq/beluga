//go:build !linux

package client

import "syscall"

// childAttr puts belugad in its own process group; see node_linux.go.
func childAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }
