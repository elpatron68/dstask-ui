package config

import (
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
)

// IsLocalAddress reports whether only this computer can reach a listen address.
func IsLocalAddress(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// DataDir returns ~/.dstask-ui, where this app stores its own files.
func DataDir() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".dstask-ui"), err
}

// SessionKey returns the key that signs sessions. It is created once, so that
// users stay logged in when the app restarts.
func SessionKey() ([]byte, error) {
	dir, err := DataDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "session.key")
	if key, err := os.ReadFile(path); err == nil && len(key) == 32 {
		return key, nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, os.WriteFile(path, key, 0o600)
}
