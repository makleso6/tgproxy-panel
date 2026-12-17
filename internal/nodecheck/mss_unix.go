//go:build linux || darwin

package nodecheck

import (
	"net"
	"syscall"

	"golang.org/x/sys/unix"
)

// TCP_MAXSEG is read on the already connected probe socket. It includes the
// effects of path MTU and TCP options, unlike the MSS option in a SYN-ACK.
func tcpSendMSS(conn net.Conn) int {
	socket, ok := conn.(syscall.Conn)
	if !ok {
		return 0
	}
	raw, err := socket.SyscallConn()
	if err != nil {
		return 0
	}
	var mss int
	err = raw.Control(func(fd uintptr) {
		if value, sockErr := unix.GetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_MAXSEG); sockErr == nil {
			mss = value
		}
	})
	if err != nil {
		return 0
	}
	return mss
}
