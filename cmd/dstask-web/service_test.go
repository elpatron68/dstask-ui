package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestServiceCommand_Usage(t *testing.T) {
	for _, args := range [][]string{nil, {"other"}, {"install", "now"}} {
		var out strings.Builder
		if code := serviceCommand(args, &out); code != 2 || !strings.HasPrefix(out.String(), "Usage:") {
			t.Errorf("%q: %d %s", args, code, out.String())
		}
	}
}

func TestClearSettings(t *testing.T) {
	t.Setenv("DSTWEB_PASS", "secret")
	if got := strings.Join(clearSettings(), " "); !strings.Contains(got, "DSTWEB_PASS") || strings.Contains(got, "secret") || os.Getenv("DSTWEB_PASS") != "" {
		t.Errorf("%q", got)
	}
}

func TestAppURL(t *testing.T) {
	for addr, want := range map[string]string{":8080": "http://localhost:8080/", "0.0.0.0:1": "http://localhost:1/", "127.0.0.1:2": "http://127.0.0.1:2/", "[::1]:3": "http://[::1]:3/"} {
		if got := appURL(addr); got != want {
			t.Errorf("%s: %s", addr, got)
		}
	}
}

func TestWaitForApp(t *testing.T) {
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	addr := h.Listener.Addr().String()
	if !waitForApp(addr, 0) {
		t.Error("running app not found")
	}
	h.Close()
	if waitForApp(addr, 0) {
		t.Error("ended app found")
	}
}
