package main

import (
	"fmt"
	"net"
	"time"
)

// listen opens the listen address, or fails if another program uses the port.
//
// The operating system alone does not detect that reliably: Windows and macOS
// allow ":8080" while another program listens on "127.0.0.1:8080". Browsers on
// this computer would then reach the other program.
func listen(addr string) (net.Listener, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	hosts := []string{host}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		hosts = []string{"127.0.0.1", "::1"}
	}
	if port != "" && port != "0" { // otherwise the system chooses a free port
		for _, h := range hosts {
			target := net.JoinHostPort(h, port)
			if conn, err := net.DialTimeout("tcp", target, 500*time.Millisecond); err == nil {
				conn.Close()
				return nil, fmt.Errorf("another program already uses %s", target)
			}
		}
	}
	return net.Listen("tcp", addr)
}
