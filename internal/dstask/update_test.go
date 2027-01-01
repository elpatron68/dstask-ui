package dstask

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/elpatron68/dstask-ui/internal/config"
)

func TestParseVersion(t *testing.T) {
	cases := []struct {
		out  string
		want version
		ok   bool
	}{
		{"Version: v1.4.0\nGit commit: abc\n", version{1, 4}, true},
		{"Version: 1.0\nGit commit: abc\n", version{1, 0}, true},
		{"Version: 0.28\r\n", version{0, 28}, true},
		{"Version: Unknown\nGit commit: Unknown\n", version{}, false},
		{"", version{}, false},
	}
	for _, tc := range cases {
		if got, ok := parseVersion(versionOutputRe, tc.out); got != tc.want || ok != tc.ok {
			t.Errorf("%q: got %v %v", tc.out, got, ok)
		}
	}
	if !(version{1, 1}).less(minVersion) || !(version{0, 28}).less(minVersion) || (version{1, 2}).less(minVersion) || (version{2, 0}).less(minVersion) {
		t.Error("version comparison is wrong")
	}
	if v, ok := parseVersion(moduleVersionRe, updateVersion); !ok || v.less(minVersion) {
		t.Error("updateVersion is older than minVersion")
	}
}

func TestUpdateAsset(t *testing.T) {
	cases := map[[2]string]string{
		{"linux", "amd64"}:   "dstask-linux-amd64",
		{"linux", "arm"}:     "dstask-linux-arm5",
		{"linux", "arm64"}:   "dstask-linux-arm5",
		{"linux", "386"}:     "",
		{"windows", "arm64"}: "",
		{"darwin", "arm64"}:  "dstask-darwin-arm64",
		{"windows", "amd64"}: "dstask-windows-amd64.exe",
	}
	for platform, want := range cases {
		if got := updateAsset(platform[0], platform[1]); got != want {
			t.Errorf("%v: got %q, want %q", platform, got, want)
		}
	}
}

func TestCanStart(t *testing.T) {
	other := filepath.Join(t.TempDir(), "dstask.exe")
	if err := os.WriteFile(other, []byte("\x7fELF for another processor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if canStart(other) || canStart(other+"-missing") {
		t.Error("a program that cannot run counts as usable")
	}
}

func TestEnsureFile(t *testing.T) {
	const content = "binary"
	sum := sha256.Sum256([]byte(content))
	checksum := hex.EncodeToString(sum[:])
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/ok" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(content))
	}))
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "bin")
	target := filepath.Join(dir, "dstask")

	if err := ensureFile(target, srv.URL+"/missing", checksum); err == nil {
		t.Fatal("expected error for 404")
	}
	if err := ensureFile(target, srv.URL+"/ok", "wrong"); err == nil {
		t.Fatal("expected checksum error")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("failed download left files: %v", entries)
	}
	for i := 0; i < 2; i++ { // the second call must not download again
		if err := ensureFile(target, srv.URL+"/ok", checksum); err != nil {
			t.Fatal(err)
		}
	}
	if requests != 3 {
		t.Fatalf("expected 3 requests, got %d", requests)
	}
	// A manipulated file is replaced
	if err := os.WriteFile(target, []byte("other"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := ensureFile(target, srv.URL+"/ok", checksum); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != content {
		t.Fatalf("file not replaced: %q", b)
	}
}

func TestSelectBinary(t *testing.T) {
	old := func(string) (version, bool) { return version{1, 0}, true }
	current := func(string) (version, bool) { return version{1, 2}, true }
	unknown := func(string) (version, bool) { return version{}, false }
	installed := func() (string, error) { return "/managed", nil }
	failed := func() (string, error) { return "", errors.New("offline") }
	cases := []struct {
		name    string
		found   string
		auto    bool
		version func(string) (version, bool)
		install func() (string, error)
		want    string
	}{
		{"current version", "/usr/bin/dstask", true, current, failed, "/usr/bin/dstask"},
		{"unknown version", "/usr/bin/dstask", true, unknown, installed, "/usr/bin/dstask"},
		{"old version", "/usr/bin/dstask", true, old, installed, "/managed"},
		{"old version, update disabled", "/usr/bin/dstask", false, old, installed, "/usr/bin/dstask"},
		{"old version, update fails", "/usr/bin/dstask", true, old, failed, "/usr/bin/dstask"},
		{"missing", "", true, current, installed, "/managed"},
		{"missing, update disabled", "", false, current, installed, ""},
		{"missing, update fails", "", true, current, failed, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{DstaskAutoUpdate: tc.auto}
			if got := selectBinary(cfg, tc.found, tc.version, tc.install); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
