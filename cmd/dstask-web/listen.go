package main

import (
	"fmt"
	"net"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/elpatron68/dstask-ui/internal/config"
)

const defaultPassword = "admin"

// isLocal reports whether only this computer can reach the listen address.
func isLocal(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// usesDefaultPassword reports whether a user can log in with the default
// password. The password from the environment only counts without users in the
// configuration.
func usesDefaultPassword(cfg *config.Config, password string) bool {
	if len(cfg.Users) == 0 {
		return password == defaultPassword
	}
	for _, u := range cfg.Users {
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(defaultPassword)) == nil {
			return true
		}
	}
	return false
}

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
