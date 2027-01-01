package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func getStatus(t *testing.T, s *Server, fresh bool) (int, appStatus, string) {
	t.Helper()
	if fresh {
		s.status.latest = appStatus{}
	}
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/status", nil)) // no login
	var status appStatus
	if err := json.Unmarshal(rr.Body.Bytes(), &status); err != nil {
		t.Fatalf("%v: %s", err, rr.Body.String())
	}
	return rr.Code, status, rr.Body.String()
}

func TestDstask_Status(t *testing.T) {
	s, post, _ := newDstaskTestServer(t, t.TempDir())
	s.Users = []string{"admin"}
	check := func(step string, code int, status string, checks statusChecks) {
		t.Helper()
		gotCode, got, _ := getStatus(t, s, true)
		if gotCode != code || got.Status != status || got.Checks != checks {
			t.Errorf("%s: %d %+v", step, gotCode, got)
		}
	}
	s.cfg.AutoSync = false
	check("no sync, no sources", 200, "ok", statusChecks{"ok", "ok", "off", "off"})

	s.cfg.AutoSync = true
	s.UseDataDir(t.TempDir())
	forge := newFakeForge(t)
	id, _ := forge.addSource(t, s, post)
	check("source", 200, "ok", statusChecks{"ok", "ok", "ok", "ok"})
	s.setSyncResult("admin", errors.New("secret message"))
	forge.mu.Lock()
	forge.down = true
	forge.mu.Unlock()
	s.syncSources("admin", false)
	check("failures of other servers", 200, "degraded", statusChecks{"ok", "ok", "failed", "failed"})
	if _, _, body := getStatus(t, s, true); strings.Contains(body, "secret") || strings.Contains(body, "admin") || strings.Contains(body, "127.0.0.1") {
		t.Errorf("private data without login: %s", body)
	}
	s.setSyncResult("admin", nil)
	post("/sources/"+id+"/pause", url.Values{})
	check("source paused", 200, "ok", statusChecks{"ok", "ok", "ok", "off"})

	repo, err := s.runner.RepoDirForUser("admin")
	if err != nil {
		t.Fatal(err)
	}
	bin := s.cfg.DstaskBin
	s.cfg.DstaskBin = filepath.Join(t.TempDir(), "missing")
	if code, _, _ := getStatus(t, s, false); code != 200 {
		t.Error("the status was checked again at once")
	}
	s.status.latest.Checked = time.Now().Add(-time.Minute)
	if code, _, _ := getStatus(t, s, false); code != 503 {
		t.Error("the status is never checked again")
	}
	check("without dstask", 503, "error", statusChecks{"failed", "ok", "ok", "off"})
	s.cfg.DstaskBin = bin
	if err := os.Remove(filepath.Join(repo, ".git", "HEAD")); err != nil {
		t.Fatal(err)
	}
	check("damaged repository", 503, "error", statusChecks{"ok", "failed", "ok", "off"})
}

func TestStatus_Methods(t *testing.T) {
	rr := httptest.NewRecorder()
	newTestServer(t).Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/status", nil))
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", rr.Code)
	}
}
