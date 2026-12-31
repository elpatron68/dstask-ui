package main

import (
	"net"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/elpatron68/dstask-ui/internal/config"
)

func TestListen(t *testing.T) {
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(other.Addr().String())
	addrs := []string{":" + port, "0.0.0.0:" + port, "127.0.0.1:" + port}
	for _, addr := range addrs {
		if l, err := listen(addr); err == nil {
			l.Close()
			t.Errorf("listen(%q) succeeded although the port is in use", addr)
		}
	}
	other.Close()
	for _, addr := range append(addrs, "127.0.0.1:0") {
		l, err := listen(addr)
		if err != nil {
			t.Errorf("listen(%q) on a free port: %v", addr, err)
			continue
		}
		l.Close()
	}
	if _, err := listen("8080"); err == nil {
		t.Error("address without colon accepted")
	}
}

func TestIsLocal(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:8080": true, "[::1]:8080": true, "localhost:8080": true,
		":8080": false, "0.0.0.0:8080": false, "[::]:8080": false, "192.168.1.2:8080": false, "example.com:8080": false, "8080": false,
	} {
		if got := config.IsLocalAddress(addr); got != want {
			t.Errorf("config.IsLocalAddress(%q) = %v", addr, got)
		}
	}
}

func TestUsesDefaultPassword(t *testing.T) {
	user := func(password string) config.UserConfig {
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		return config.UserConfig{Username: "u", PasswordHash: string(h)}
	}
	for _, tc := range []struct {
		name     string
		users    []config.UserConfig
		password string
		want     bool
	}{
		{"nothing configured", nil, defaultPassword, true},
		{"own password from environment", nil, "secret", false},
		{"own user, environment ignored", []config.UserConfig{user("secret")}, defaultPassword, false},
		{"one user with default password", []config.UserConfig{user("secret"), user(defaultPassword)}, "secret", true},
	} {
		if got := usesDefaultPassword(&config.Config{Users: tc.users}, tc.password); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}
