package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// waitFor waits until the condition holds and no automatic sync is pending.
func waitFor(t *testing.T, s *Server, what string, condition func() bool) {
	t.Helper()
	idle := func() bool {
		s.syncMu.Lock()
		defer s.syncMu.Unlock()
		st := s.syncs["admin"]
		return st == nil || st.timer == nil && !st.running
	}
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if idle() && condition() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func TestDstask_AutoSync(t *testing.T) {
	remote := filepath.Join(t.TempDir(), "remote.git")
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	git("init", "-q", "--bare", remote)
	home := t.TempDir()
	s, post, run := newDstaskTestServer(t, home)
	s.cfg.AutoSync = true
	s.syncDelay = 50 * time.Millisecond
	repo := filepath.Join(home, ".dstask")
	inRemote := func(text string) func() bool {
		return func() bool {
			out, _ := exec.Command("git", "-C", remote, "log", "--all", "-p").CombinedOutput()
			return strings.Contains(string(out), text)
		}
	}
	always := func() bool { return true }

	// Without a remote there is nothing to do and nothing to complain about
	post("/tasks", url.Values{"summary": {"TaskA"}})
	waitFor(t, s, "no remote", always)
	if msg := s.takeSyncFailure("admin"); msg != "" || len(s.cmdStore.List("admin", 0)) != 1 {
		t.Fatalf("sync without remote: %q", msg)
	}

	git("-C", repo, "remote", "add", "origin", remote)
	post("/tasks", url.Values{"summary": {"TaskB"}})
	waitFor(t, s, "first sync", inRemote("TaskB"))
	post("/templates", url.Values{"summary": {"TemplateC"}})
	waitFor(t, s, "template", inRemote("TemplateC"))

	put := func() {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/music/tasks/1", strings.NewReader(`{"type":"radio","name":"one","url":"https://example.com/one","volume":0.5}`))
		req.SetBasicAuth("admin", "admin")
		rr := httptest.NewRecorder()
		s.Handler().ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("PUT: %d %s", rr.Code, rr.Body)
		}
	}
	put()
	waitFor(t, s, "station", inRemote("https://example.com/one"))
	head := git("-C", remote, "rev-parse", "--all")
	put()
	waitFor(t, s, "unchanged station", always)
	if git("-C", remote, "rev-parse", "--all") != head {
		t.Error("unchanged station was committed")
	}

	// News from another computer, while this one keeps changing tasks
	other := filepath.Join(t.TempDir(), "other")
	git("clone", "-q", remote, other)
	if err := os.WriteFile(filepath.Join(other, "other.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("-C", other, "add", ".")
	git("-C", other, "commit", "-q", "-m", "from another computer")
	git("-C", other, "push", "-q")
	s.syncDelay = time.Millisecond
	var wg sync.WaitGroup
	for _, name := range []string{"Busy1", "Busy2", "Busy3", "Busy4"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			form := url.Values{"summary": {name}}
			req := httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(form.Encode()))
			req.SetBasicAuth("admin", "admin")
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rr := httptest.NewRecorder()
			s.Handler().ServeHTTP(rr, req)
			if flash, _ := url.QueryUnescape(rr.Header().Get("Set-Cookie")); !strings.Contains(flash, "success|Task created") {
				t.Errorf("creating %s during a sync: %s", name, flash)
			}
		}(name)
	}
	wg.Wait()
	waitFor(t, s, "merge", func() bool {
		return strings.TrimSpace(git("-C", remote, "rev-parse", "--all")) == strings.TrimSpace(git("-C", repo, "rev-parse", "HEAD"))
	})
	if _, err := os.Stat(filepath.Join(repo, "other.txt")); err != nil {
		t.Errorf("changes of the other computer missing: %v", err)
	}
	if out := run("show-open", "--"); strings.Count(out, `"summary": "Busy`) != 4 {
		t.Errorf("tasks missing: %s", out)
	}
	if out := git("-C", repo, "status", "--porcelain"); out != "" {
		t.Errorf("repository not clean: %s", out)
	}

	// A failure is shown once, until a sync succeeds again
	git("-C", repo, "remote", "set-url", "origin", remote+".missing")
	shown := func() bool {
		return strings.Contains(getAsAdmin(s.Handler(), "/open?html=1").Body.String(), "Automatic sync failed")
	}
	post("/tasks", url.Values{"summary": {"Offline1"}})
	waitFor(t, s, "failure", always)
	if !shown() || shown() {
		t.Error("failure not shown exactly once")
	}
	post("/tasks", url.Values{"summary": {"Offline2"}})
	waitFor(t, s, "second failure", always)
	if shown() {
		t.Error("failure repeated")
	}
	git("-C", repo, "remote", "set-url", "origin", remote)
	post("/tasks", url.Values{"summary": {"Online"}})
	waitFor(t, s, "sync after failure", inRemote("Offline1"))
}
