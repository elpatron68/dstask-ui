package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/elpatron68/dstask-ui/internal/music"
)

func TestSaveTaskMusic(t *testing.T) {
	s := newTestServerWithStub(t, "dstask", t.TempDir())
	save := func(id, form string, isNew bool) {
		t.Helper()
		v, err := url.ParseQuery(form)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.saveTaskMusic("admin", id, v, isNew); err != nil {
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
	const radio = "music_type=radio&music_name=A|B&music_url=https://example.com/a"

	save("1", radio, true)
	if got := station("1"); got.URL != "https://example.com/a" || got.Volume != defaultMusicVolume {
		t.Fatalf("station not saved with a volume: %+v", got)
	}
	if got, want := s.musicToken("admin", "start", "1"), "__MUSIC_START__A/B|https://example.com/a|id=1|vol=0.80|muted=0"; got != want {
		t.Errorf("start token %q, want %q", got, want)
	}
	if got, want := s.musicToken("admin", "done", "1", "2"), "__MUSIC_STOP__|id=1"; got != want {
		t.Errorf("stop token %q, want %q", got, want)
	}
	if got := s.musicToken("admin", "note", "1") + s.musicToken("admin", "start", "2"); got != "" {
		t.Errorf("unexpected token %q", got)
	}

	// Editing keeps volume and mute
	m, _, _ := music.LoadForUser(s.cfg, "admin")
	m.Tasks["1"] = music.TaskMusic{Type: "radio", URL: "https://example.com/a", Volume: 0.3, Muted: true}
	if _, err := music.SaveForUser(s.cfg, "admin", m); err != nil {
		t.Fatal(err)
	}
	save("1", "music_type=radio&music_url=https://example.com/b", false)
	if got := station("1"); got.URL != "https://example.com/b" || got.Volume != 0.3 || !got.Muted {
		t.Errorf("edit lost settings: %+v", got)
	}
	// Selecting "(none)" removes the station
	save("1", "music_type=&music_url=https://example.com/b", false)
	if got := station("1"); got.URL != "" {
		t.Errorf("station not removed: %+v", got)
	}
	// A new task must not inherit the station of an earlier task with this ID
	save("1", radio, true)
	save("1", "music_type=", true)
	if got := station("1"); got.URL != "" {
		t.Errorf("station inherited: %+v", got)
	}
}

func TestDstask_NewTaskWithMusic(t *testing.T) {
	h, post, _ := newDstaskServer(t)
	post("/tasks", url.Values{"summary": {"TaskA"}})
	post("/tasks", url.Values{"summary": {"TaskB"}, "music_type": {"radio"}, "music_name": {"Radio"}, "music_url": {"https://example.com/a"}})

	req := httptest.NewRequest(http.MethodPost, "/tasks/2/start", nil)
	req.SetBasicAuth("admin", "admin")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	flash, _ := url.QueryUnescape(rr.Header().Get("Set-Cookie"))
	if !strings.Contains(flash, "__MUSIC_START__Radio|https://example.com/a|id=2|") {
		t.Errorf("starting the task does not start the station: %s", flash)
	}
}

func TestDstask_StationOfRunningTask(t *testing.T) {
	h, _, run := newDstaskServer(t)
	run("add", "TaskA")
	edit := func(form string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/tasks/1/edit", strings.NewReader("summary=TaskA&"+form))
		req.SetBasicAuth("admin", "admin")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		flash, _ := url.QueryUnescape(rr.Header().Get("Set-Cookie"))
		if !strings.Contains(flash, "Task updated successfully") {
			t.Fatalf("edit failed: %d %s", rr.Code, flash)
		}
		return flash
	}
	const a, b = "music_type=radio&music_url=https://example.com/a", "music_type=radio&music_url=https://example.com/b"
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
	if f := edit(b); !strings.Contains(f, "__MUSIC_START__|https://example.com/b|id=1|") {
		t.Errorf("changed station does not start: %s", f)
	}
	if body := getAsAdmin(h, "/open?html=1").Body.String(); !strings.Contains(body, `data-url="https://example.com/b" data-vol="0.8"`) {
		t.Error("list has no play button for the station")
	}
	if f := edit("music_type="); !strings.Contains(f, "__MUSIC_STOP__|id=1") {
		t.Errorf("removed station does not stop: %s", f)
	}
}
