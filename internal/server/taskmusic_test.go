package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elpatron68/dstask-ui/internal/music"
	"gopkg.in/yaml.v3"
)

func TestSaveTaskMusic(t *testing.T) {
	s := newTestServerWithStub(t, "dstask", t.TempDir())
	save := func(id, form string) {
		t.Helper()
		v, err := url.ParseQuery(form)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.saveTaskMusic("admin", id, v); err != nil {
			t.Fatal(err)
		}
	}
	station := func(id string) music.TaskMusic {
		t.Helper()
		m, _, err := music.LoadForUser(s.cfg, "admin")
		if err != nil {
			t.Fatal(err)
		}
		return m.Tasks[id]
	}
	const u1, u2 = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	const radio = "music_name=A|B&music_url=https://example.com/a"

	save(u1, radio)
	if got := station(u1); got.URL != "https://example.com/a" || got.Volume != defaultMusicVolume {
		t.Fatalf("station not saved with a volume: %+v", got)
	}
	if got, want := s.musicToken("admin", "start", u1), "__MUSIC_START__A/B|https://example.com/a|id="+u1+"|vol=0.80|muted=0"; got != want {
		t.Errorf("start token %q, want %q", got, want)
	}
	if got, want := s.musicToken("admin", "done", u1, u2), "__MUSIC_STOP__|id="+u1; got != want {
		t.Errorf("stop token %q, want %q", got, want)
	}
	if got := s.musicToken("admin", "note", u1) + s.musicToken("admin", "start", u2); got != "" {
		t.Errorf("unexpected token %q", got)
	}

	// Editing keeps volume and mute
	m, _, _ := music.LoadForUser(s.cfg, "admin")
	m.Tasks[u1] = music.TaskMusic{Type: "radio", URL: "https://example.com/a", Volume: 0.3, Muted: true}
	if _, err := music.SaveForUser(s.cfg, "admin", m); err != nil {
		t.Fatal(err)
	}
	save(u1, "music_url=https://example.com/b")
	if got := station(u1); got.URL != "https://example.com/b" || got.Volume != 0.3 || !got.Muted {
		t.Errorf("edit lost settings: %+v", got)
	}
	// Without the field nothing changes, an empty address removes the station
	save(u1, "summary=x")
	if got := station(u1); got.URL != "https://example.com/b" {
		t.Errorf("station lost: %+v", got)
	}
	save(u1, "music_name=x&music_url=")
	if got := station(u1); got.URL != "" {
		t.Errorf("station not removed: %+v", got)
	}
}

func TestDstask_NewTaskWithMusic(t *testing.T) {
	h, post, run := newDstaskServer(t)
	post("/tasks", url.Values{"summary": {"TaskA"}})
	post("/tasks", url.Values{"summary": {"TaskB"}, "music_name": {"Radio"}, "music_url": {"https://example.com/a"}})

	req := httptest.NewRequest(http.MethodPost, "/tasks/2/start", nil)
	req.SetBasicAuth("admin", "admin")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	flash, _ := url.QueryUnescape(rr.Header().Get("Set-Cookie"))
	if !strings.Contains(flash, "__MUSIC_START__Radio|https://example.com/a|id="+uuidOf(t, run, "TaskB")+"|") {
		t.Errorf("starting the task does not start the station: %s", flash)
	}
}

func TestDstask_CreateAndStart(t *testing.T) {
	h, post, run := newDstaskServer(t)
	post("/tasks", url.Values{"summary": {"TaskA"}})
	form := url.Values{"summary": {"TaskB"}, "music_name": {"Radio"}, "music_url": {"https://example.com/a"}, "start": {"1"}}
	req := httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(form.Encode()))
	req.SetBasicAuth("admin", "admin")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	flash, _ := url.QueryUnescape(rr.Header().Get("Set-Cookie"))
	if !strings.Contains(flash, "__MUSIC_START__Radio|https://example.com/a|id="+uuidOf(t, run, "TaskB")+"|") || !strings.Contains(flash, "Task created and started: TaskB") {
		t.Errorf("unexpected message: %s", flash)
	}
	if got := visibleTasks(getAsAdmin(h, "/active?html=1").Body.String(), []string{"TaskA", "TaskB"}); len(got) != 1 || got[0] != "TaskB" {
		t.Errorf("active: %v, want only TaskB", got)
	}
}

func TestDstask_StationOfRunningTask(t *testing.T) {
	h, _, run := newDstaskServer(t)
	run("add", "TaskA")
	uuid := uuidOf(t, run, "TaskA")
	edit := func(form string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/tasks/1/edit", strings.NewReader("summary=TaskA&"+form))
		req.SetBasicAuth("admin", "admin")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		flash, _ := url.QueryUnescape(rr.Header().Get("Set-Cookie"))
		if !strings.Contains(flash, "Task updated: ") {
			t.Fatalf("edit failed: %d %s", rr.Code, flash)
		}
		return flash
	}
	const a, b = "music_url=https://example.com/a", "music_url=https://example.com/b"
	if f := edit(a); strings.Contains(f, "__MUSIC") {
		t.Errorf("station of a pending task must not start: %s", f)
	}
	if rr := getAsAdmin(h, "/music/active"); rr.Code != http.StatusNoContent {
		t.Errorf("pending task offered: %d %s", rr.Code, rr.Body)
	}
	run("1", "start")
	if rr := getAsAdmin(h, "/music/active"); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"url":"https://example.com/a"`) {
		t.Errorf("running task not offered: %d %s", rr.Code, rr.Body)
	}
	if f := edit(a); strings.Contains(f, "__MUSIC") {
		t.Errorf("unchanged station must not restart: %s", f)
	}
	if f := edit(b); !strings.Contains(f, "__MUSIC_START__|https://example.com/b|id="+uuid+"|") {
		t.Errorf("changed station does not start: %s", f)
	}
	if body := getAsAdmin(h, "/open?html=1").Body.String(); !strings.Contains(body, `data-url="https://example.com/b" data-vol="0.8"`) {
		t.Error("list has no play button for the station")
	}
	if f := edit("music_url="); !strings.Contains(f, "__MUSIC_STOP__|id="+uuid) {
		t.Errorf("removed station does not stop: %s", f)
	}
}

// uuidOf returns the UUID of the open task with the given summary.
func uuidOf(t *testing.T, run func(args ...string) string, summary string) string {
	t.Helper()
	tasks, _ := decodeTasksJSONFlexible(run("show-open", "--"))
	for _, task := range tasks {
		if str(task["summary"]) == summary {
			return str(task["uuid"])
		}
	}
	t.Fatalf("task %q not found", summary)
	return ""
}

func TestDstask_ConvertStationsByNumber(t *testing.T) {
	home := t.TempDir()
	h, post, run := newDstaskServerIn(t, home)
	run("add", "TaskA", "+x")
	run("add", "TaskB")
	run("template", "TemplateC")
	a, b := uuidOf(t, run, "TaskA"), uuidOf(t, run, "TaskB")
	file := filepath.Join(home, ".dstask", "music-map.yaml")
	old := `version: 1
tasks:
  "1": {type: radio, name: A, url: "https://example.com/a", volume: 0.3}
  "2": {type: radio, name: B, url: "https://example.com/b"}
  "3": {type: radio, name: C, url: "https://example.com/c"}
  "9": {type: radio, name: Gone, url: "https://example.com/gone"}
`
	if err := os.WriteFile(file, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	// The context hides TaskB, but its station must be kept
	run("context", "+x")
	getAsAdmin(h, "/open?html=1")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var m music.Map
	if err := yaml.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != music.Version || len(m.Tasks) != 3 || m.Tasks[a].Name != "A" || m.Tasks[a].Volume != 0.3 || m.Tasks[b].Name != "B" {
		t.Fatalf("stations not converted: %s", data)
	}

	// A completed task has no number anymore, but its music must stop. The next
	// task gets the number, but not the station.
	run("context", "none")
	run("1", "start")
	req := httptest.NewRequest(http.MethodPost, "/tasks/1/done", nil)
	req.SetBasicAuth("admin", "admin")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if flash, _ := url.QueryUnescape(rr.Header().Get("Set-Cookie")); !strings.Contains(flash, "__MUSIC_STOP__|id="+a) {
		t.Errorf("completing the task does not stop its music: %s", flash)
	}
	post("/tasks", url.Values{"summary": {"TaskD"}})
	if rr := getAsAdmin(h, "/music/tasks/1"); rr.Code != http.StatusNotFound {
		t.Errorf("new task inherited a station: %d %s", rr.Code, rr.Body)
	}
	if rr := getAsAdmin(h, "/music/tasks/2"); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"name":"B"`) {
		t.Errorf("station not found by number: %d %s", rr.Code, rr.Body)
	}
}

func TestDstask_PreviousStations(t *testing.T) {
	h, post, _ := newDstaskServer(t)
	post("/tasks", url.Values{"summary": {"TaskA"}, "music_name": {"One <b>"}, "music_url": {"https://example.com/one?a=1&b=2"}})
	post("/tasks/1/edit", url.Values{"summary": {"TaskA"}, "music_name": {"Two"}, "music_url": {"https://example.com/two"}})
	post("/tasks/1/edit", url.Values{"summary": {"TaskA"}, "music_name": {""}, "music_url": {""}})
	const one = `data-url="https://example.com/one?a=1&amp;b=2" data-name="One &lt;b&gt;" title="https://example.com/one?a=1&amp;b=2">One &lt;b&gt;</button>`
	const two = `data-url="https://example.com/two" data-name="Two"`
	for _, page := range []string{"/tasks/new", "/tasks/1/edit"} {
		if body := getAsAdmin(h, page).Body.String(); !strings.Contains(body, one) || !strings.Contains(body, two) {
			t.Errorf("%s does not offer both stations", page)
		}
	}
	forget := func(method, address string) int {
		req := httptest.NewRequest(method, "/music/stations/forget", strings.NewReader(url.Values{"url": {address}}.Encode()))
		req.SetBasicAuth("admin", "admin")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr.Code
	}
	for _, tc := range []struct {
		method, url string
		want        int
	}{{"GET", "https://example.com/two", 405}, {"POST", "https://example.com/x", 404}, {"POST", "https://example.com/two", 204}, {"POST", "https://example.com/two", 404}} {
		if got := forget(tc.method, tc.url); got != tc.want {
			t.Errorf("forget %s %s: %d, want %d", tc.method, tc.url, got, tc.want)
		}
	}
	if body := getAsAdmin(h, "/tasks/new").Body.String(); !strings.Contains(body, one) || strings.Contains(body, two) {
		t.Error("removed station is still offered, or the other one is not")
	}
}
