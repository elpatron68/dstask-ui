package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/elpatron68/dstask-ui/internal/config"
	"golang.org/x/crypto/bcrypt"
)

func TestServiceCommand_Usage(t *testing.T) {
	for _, args := range [][]string{nil, {"other"}, {"install", "now"}} {
		var out strings.Builder
		if code := serviceCommand(args, &out); code != 2 || !strings.HasPrefix(out.String(), "Usage:") {
			t.Errorf("%q: %d %s", args, code, out.String())
		}
	}
}

func TestServiceCommand_Help(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}, {"help"}, {"install", "-h"}} {
		var out strings.Builder
		if code := serviceCommand(args, &out); code != 0 || out.String() != serviceUsage {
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

func TestSaveLogin(t *testing.T) {
	for _, c := range []struct {
		name, env string
		answers   []string
		want      string // password, "" if none was saved
		fails     bool
	}{
		{"variable", "p1", nil, "p1", false},
		{"entered", "", []string{"p2", "p2"}, "p2", false},
		{"typing error", "", []string{"p2", "p3", "p4", "p4"}, "p4", false},
		{"always different", "", []string{"a", "b", "a", "b", "a", "b"}, "", true},
		{"default kept", "", []string{""}, "", false},
		{"too long", strings.Repeat("x", 73), nil, "", true},
	} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		if _, err := config.Load(""); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		saved, err := saveLogin(login{"anna", c.env}, func(string, io.Writer) (string, error) {
			answer := c.answers[0]
			c.answers = c.answers[1:]
			return answer, nil
		}, &out)
		if (err != nil) != c.fails || saved != (c.want != "") {
			t.Errorf("%s: %v %v", c.name, saved, err)
		}
		cfg, err := config.Load("")
		if err != nil {
			t.Fatal(err)
		}
		if c.want == "" {
			if len(cfg.Users) != 0 {
				t.Errorf("%s: a user was saved", c.name)
			}
			continue
		}
		if len(cfg.Users) != 1 || cfg.Users[0].Username != "anna" || bcrypt.CompareHashAndPassword([]byte(cfg.Users[0].PasswordHash), []byte(c.want)) != nil {
			t.Errorf("%s: %+v", c.name, cfg.Users)
		}
		if strings.Contains(out.String(), c.want) {
			t.Errorf("%s: the password was shown", c.name)
		}
	}
}
