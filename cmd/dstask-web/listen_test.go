package main

import (
	"net"
	"testing"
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
