package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elpatron68/dstask-ui/internal/dstask"
	"github.com/elpatron68/dstask-ui/internal/music"
)

// During a sync, Git calls the running program to merge stations. In tests that
// is the test binary.
func TestMain(m *testing.M) {
	if len(os.Args) == 5 && os.Args[1] == dstask.MergeStationsCommand {
		if err := music.MergeFiles(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestDstask_SyncStationsOfTwoComputers(t *testing.T) {
	remote := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	homeA := t.TempDir()
	a, postA, runA := newDstaskServerIn(t, homeA)
	b, postB, runB := newDstaskServer(t)
	request := func(h http.Handler, method, path, body string) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.SetBasicAuth("admin", "admin")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, rr.Code, rr.Body)
		}
		return rr.Body.String()
	}
	sync := func(name string, h http.Handler) {
		t.Helper()
		if body := request(h, http.MethodPost, "/sync", ""); !strings.Contains(body, "Sync: successful") {
			t.Fatalf("sync of %s failed: %s", name, body[strings.Index(body, "<h2>Sync"):])
		}
	}
	set := func(h http.Handler, uuid, station string, volume float64) {
		t.Helper()
		request(h, http.MethodPut, "/music/tasks/"+uuid, fmt.Sprintf(`{"type":"radio","name":%q,"url":"https://example.com/%s","volume":%g}`, station, station, volume))
	}
	check := func(uuid, station string, volume float64) {
		t.Helper()
		for name, h := range map[string]http.Handler{"A": a, "B": b} {
			body := request(h, http.MethodGet, "/music/tasks/"+uuid, "")
			if !strings.Contains(body, fmt.Sprintf(`"name":%q`, station)) || !strings.Contains(body, fmt.Sprintf(`"volume":%g}`, volume)) {
				t.Errorf("computer %s: %s, want %s with volume %g", name, body, station, volume)
			}
		}
	}

	postA("/tasks", url.Values{"summary": {"TaskA"}, "music_type": {"radio"}, "music_name": {"one"}, "music_url": {"https://example.com/one"}})
	runA("add", "TaskB")
	first, second := uuidOf(t, runA, "TaskA"), uuidOf(t, runA, "TaskB")
	postA("/sync/set-remote", url.Values{"url": {remote}})
	postB("/sync/set-remote", url.Values{"url": {remote}})
	sync("A", a)
	sync("B", b)
	check(first, "one", 0.8)

	// Only a station changed, no task
	set(a, first, "one", 0.5)
	sync("A", a)
	sync("B", b)
	check(first, "one", 0.5)

	// Both computers change the same station, and one of them another one
	set(a, first, "two", 0.5)
	set(b, first, "one", 0.3)
	set(b, second, "three", 0.7)
	runB("add", "TaskC")
	sync("A", a)
	sync("B", b)
	sync("A", a)
	check(first, "two", 0.3)
	check(second, "three", 0.7)
	uuidOf(t, runA, "TaskC")
	if out, err := exec.Command("git", "-C", filepath.Join(homeA, ".dstask"), "status", "--porcelain").CombinedOutput(); err != nil || len(out) > 0 {
		t.Errorf("repository not clean: %v: %s", err, out)
	}
}

func TestDstask_UndoKeepsStations(t *testing.T) {
	home := t.TempDir()
	h, post, run := newDstaskServerIn(t, home)
	run("add", "TaskA")
	run("add", "TaskB")
	uuid := uuidOf(t, run, "TaskA")
	volume := func(v string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/music/tasks/"+uuid, strings.NewReader(`{"type":"radio","name":"one","url":"https://example.com/one","volume":`+v+`}`))
		req.SetBasicAuth("admin", "admin")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("PUT: %d %s", rr.Code, rr.Body)
		}
	}
	volume("0.5")
	run("add", "TaskC") // dstask records the station with this task
	volume("0.4")       // not recorded yet
	// The second undo reverts the first one
	for i, wantTaskC := range []bool{false, true} {
		post("/undo", url.Values{"steps": {"1"}})
		out := run("show-open", "--")
		if strings.Contains(out, "TaskC") != wantTaskC || !strings.Contains(out, "TaskB") {
			t.Fatalf("undo %d: %s", i+1, out)
		}
		if body := getAsAdmin(h, "/music/tasks/"+uuid).Body.String(); !strings.Contains(body, `"volume":0.4}`) {
			t.Fatalf("undo %d changed the station: %s", i+1, body)
		}
	}
	if body := getAsAdmin(h, "/history").Body.String(); strings.Contains(body, "Save radio stations") {
		t.Error("history shows station commits")
	}
}
