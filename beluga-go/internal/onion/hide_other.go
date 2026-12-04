//go:build !windows

package onion

import "os/exec"

func hideWindow(*exec.Cmd) {}
