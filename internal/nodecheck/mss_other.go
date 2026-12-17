//go:build !linux && !darwin

package nodecheck

import "net"

func tcpSendMSS(net.Conn) int { return 0 }
