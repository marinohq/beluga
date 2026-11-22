//go:build !unix

package lan

import "net"

func setMulticastTTL1(*net.UDPConn) {} // the kernel default is 1 as well
