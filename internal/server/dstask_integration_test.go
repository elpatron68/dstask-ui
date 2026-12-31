package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// newDstaskServer runs the server against the real dstask binary and an empty
// repository. A stub accepts any command and cannot detect wrong arguments.
func newDstaskServer(t *testing.T) (h http.Handler, post func(path string, form url.Values), run func(args ...string) string) {
	t.Helper()
	return newDstaskServerIn(t, t.TempDir())
}

func newDstaskServerIn(t *testing.T, home string) (h http.Handler, post func(path string, form url.Values), run func(args ...string) string) {
	t.Helper()
	s, post, run := newDstaskTestServer(t, home)
	return s.Handler(), post, run
}

func newDstaskTestServer(t *testing.T, home string) (s *Server, post func(path string, form url.Values), run func(args ...string) string) {
	t.Helper()
	bin := os.Getenv("DSTWEB_DSTASK_BIN")
	if bin == "" {
		bin = "dstask"
	}
	bin, err := exec.LookPath(bin)
	if err != nil {
		t.Skip("dstask not installed")
	}
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "Test")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "test@example.com")
	}
	t.Setenv("DSTASK_GIT_REPO", "")
	os.Unsetenv("DSTASK_GIT_REPO")
	t.Setenv("DSTASK_CONTEXT", "")
	os.Unsetenv("DSTASK_CONTEXT")

	repo := filepath.Join(home, ".dstask")
	if out, err := exec.Command("git", "init", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	s = newTestServerWithStub(t, bin, home)
	h := s.Handler()
	post = func(path string, form url.Values) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.SetBasicAuth("admin", "admin")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("POST %s: status %d: %s", path, rr.Code, rr.Body.String())
		}
		for _, c := range rr.Result().Cookies() {
			if c.Name == "flash" && strings.HasPrefix(c.Value, "error") {
				t.Fatalf("POST %s: %s", path, c.Value)
			}
		}
	}
	run = func(args ...string) string {
		t.Helper()
		res := s.runner.Run("admin", 10*time.Second, args...)
		if res.Err != nil {
			t.Fatalf("dstask %v: %v: %s", args, res.Err, res.Stderr)
		}
		return res.Stdout
	}
	return s, post, run
}

func getAsAdmin(h http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.SetBasicAuth("admin", "admin")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

// visibleTasks returns the names that occur in the table of a list page.
func visibleTasks(body string, names []string) []string {
	_, body, _ = strings.Cut(body, "<tbody>")
	body, _, _ = strings.Cut(body, "</tbody>")
	var found []string
	for _, n := range names {
		if strings.Contains(body, n) {
			found = append(found, n)
		}
	}
	return found
}

func TestDstask_EditTask(t *testing.T) {
	_, post, run := newDstaskServer(t)
	post("/tasks", url.Values{"summary": {"Alpha"}, "tags": {"work,home"}, "project": {"my project"}, "due": {"2027-01-01"}})

	task := findByID(run("1"), "1")
	if task == nil || str(task["project"]) != "my project" {
		t.Fatalf("unexpected task after creation: %v", task)
	}

	post("/tasks/1/edit", url.Values{"summary": {"Beta and/or +gamma"}, "tagsExisting": {"work"}, "tags": {""},
		"projectSelect": {""}, "project": {""}, "dueDate": {""}, "due": {""}, "notes": {"line 1\r\nline 2: \"x\""}})
	task = findByID(run("1"), "1")
	date, text := taskDue(task)
	if str(task["summary"]) != "Beta and/or +gamma" || !reflect.DeepEqual(taskTags(task), []string{"work"}) ||
		str(task["project"]) != "" || date+text != "" || str(task["notes"]) != "line 1\nline 2: \"x\"" {
		t.Fatalf("edit not applied: %v", task)
	}

	post("/tasks/1/edit", url.Values{"summary": {"Beta and/or +gamma"}, "notes": {""}})
	task = findByID(run("1"), "1")
	if str(task["notes"]) != "" || !reflect.DeepEqual(taskTags(task), []string{"work"}) {
		t.Fatalf("notes not cleared or tags changed: %v", task)
	}
	if status := run("git", "status", "--porcelain"); strings.TrimSpace(status) != "" {
		t.Fatalf("uncommitted changes: %s", status)
	}
}

func TestDstask_EditAndDeleteTemplate(t *testing.T) {
	_, post, run := newDstaskServer(t)
	post("/templates", url.Values{"summary": {"Old"}, "tags": {"x"}})
	post("/templates/1/edit", url.Values{"summary": {"New"}, "tags": {"y"}, "project": {"demo"}, "due": {""}})

	tasks, _ := decodeTasksJSONFlexible(run("show-templates"))
	if len(tasks) != 1 || str(tasks[0]["summary"]) != "New" || str(tasks[0]["project"]) != "demo" ||
		!reflect.DeepEqual(taskTags(tasks[0]), []string{"y"}) {
		t.Fatalf("unexpected templates: %v", tasks)
	}
	post("/templates/1/delete", nil)
	if tasks, _ := decodeTasksJSONFlexible(run("show-templates")); len(tasks) != 0 {
		t.Fatalf("template not deleted: %v", tasks)
	}
}

func TestDstask_ContextWithSeveralOperators(t *testing.T) {
	_, post, run := newDstaskServer(t)
	run("add", "Alpha", "+work", "project:demo")
	run("add", "Beta", "+work")
	post("/context", url.Values{"value": {"+work project:demo"}})
	tasks, _ := decodeTasksJSONFlexible(run("next"))
	if len(tasks) != 1 || str(tasks[0]["summary"]) != "Alpha" {
		t.Fatalf("context not applied: %v", tasks)
	}
}

func TestDstask_Lists(t *testing.T) {
	h, _, run := newDstaskServer(t)
	get := func(path string) string {
		t.Helper()
		rr := getAsAdmin(h, path)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s: status %d", path, rr.Code)
		}
		return rr.Body.String()
	}
	// "export" is no dstask command but a text filter
	run("add", "Plan the export")
	run("add", "Buy milk", "https://example.com/milk")
	run("add", "Paint wall")
	run("add", "Old thing")
	run("start", "3")
	run("done", "4")

	cases := []struct {
		path      string
		want, not []string
	}{
		{"/open?html=1", []string{"Plan the export", "Buy milk", "Paint wall"}, []string{"Old thing"}},
		{"/next?html=1", []string{"Plan the export", "Buy milk", "Paint wall"}, []string{"Old thing"}},
		{"/open?html=1&q=milk", []string{"Buy milk"}, []string{"Plan the export", "Paint wall"}},
		{"/open?html=1&q=nothing", []string{"<table"}, []string{"Plan the export", "&#34;uuid&#34;"}},
		{"/active?html=1", []string{"Paint wall"}, []string{"Buy milk"}},
		{"/paused?html=1", []string{"<table"}, []string{"Buy milk"}},
		{"/resolved?html=1", []string{"Old thing"}, []string{"Buy milk"}},
		{"/tasks/2/open", []string{`href="https://example.com/milk"`}, nil},
		{"/tasks/2/edit", []string{`value="Buy milk https://example.com/milk"`}, nil},
	}
	for _, tc := range cases {
		body := get(tc.path)
		// The command log repeats task texts
		body, _, _ = strings.Cut(body, `<div class="cmdlog">`)
		for _, s := range tc.want {
			if !strings.Contains(body, s) {
				t.Errorf("%s: missing %q", tc.path, s)
			}
		}
		for _, s := range tc.not {
			if strings.Contains(body, s) {
				t.Errorf("%s: unexpected %q", tc.path, s)
			}
		}
	}
}

func TestDstask_NewTaskPriorityAndNotes(t *testing.T) {
	_, post, run := newDstaskServer(t)
	post("/tasks", url.Values{"summary": {"TaskA"}, "priority": {"P1"}, "tags": {"work"}, "notes": {"2 lines\r\n- +tag project:x P0 / template:1"}})
	post("/tasks", url.Values{"summary": {"TaskB"}, "priority": {"done"}, "notes": {" "}})
	post("/tasks", url.Values{"summary": {"TaskC"}, "notes": {"1"}})

	for id, want := range map[string][2]string{
		"1": {"P1", "2 lines\n- +tag project:x P0 / template:1"},
		"2": {"P2", ""},
		"3": {"P2", "1"},
	} {
		task := findByID(run(id), id)
		if task == nil || str(task["priority"]) != want[0] || strings.TrimSpace(str(task["notes"])) != want[1] || str(task["project"]) != "" {
			t.Errorf("task %s: want %v, got %v", id, want, task)
		}
	}
	if tags := taskTags(findByID(run("1"), "1")); !reflect.DeepEqual(tags, []string{"work"}) {
		t.Errorf("tags %v", tags)
	}
}

func TestDstask_NewTaskFromTemplate(t *testing.T) {
	_, post, run := newDstaskServer(t)
	run("template", "Tpl", "P3", "/", "tplnote")
	post("/tasks", url.Values{"summary": {"TaskA"}, "template": {"1"}, "notes": {"own"}})
	post("/tasks", url.Values{"summary": {"TaskB"}, "template": {"1"}, "priority": {"P0"}})
	a, b := findByID(run("2"), "2"), findByID(run("3"), "3")
	if str(a["priority"]) != "P3" || !strings.Contains(str(a["notes"]), "own") {
		t.Errorf("unexpected task: %v", a)
	}
	if str(b["priority"]) != "P0" || !strings.Contains(str(b["notes"]), "tplnote") {
		t.Errorf("unexpected task: %v", b)
	}
}

func TestDstask_MissingGitIdentity(t *testing.T) {
	h, _, _ := newDstaskServer(t)
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL", "EMAIL"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	// Without this, Git may derive an identity from the user and host name
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, []byte("[user]\n\tuseConfigOnly = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	for _, path := range []string{"/tasks", "/tasks/1/start"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("summary=TaskA&music_type=radio&music_url=https://example.com/a"))
		req.SetBasicAuth("admin", "admin")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if flash, _ := url.QueryUnescape(rr.Header().Get("Set-Cookie")); !strings.Contains(flash, "git config --global user.name") {
			t.Errorf("%s: cause not explained: %s", path, flash)
		}
		if path == "/tasks" { // the page after the failure must show the message
			page := httptest.NewRequest(http.MethodGet, rr.Header().Get("Location"), nil)
			page.SetBasicAuth("admin", "admin")
			page.AddCookie(rr.Result().Cookies()[0])
			rr = httptest.NewRecorder()
			h.ServeHTTP(rr, page)
			if !strings.Contains(rr.Body.String(), "Task created, but the change could not be recorded: your name and email are not set in Git") {
				t.Error("message not shown after the redirect")
			}
			// dstask created the task although it could not commit
			if body := rr.Body.String(); !strings.Contains(body, "TaskA") || !strings.Contains(body, `data-url="https://example.com/a"`) {
				t.Error("task or its station missing in the list")
			}
		}
	}
}

func TestDstask_FirstSyncToEmptyRemote(t *testing.T) {
	h, post, run := newDstaskServer(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	run("add", "TaskA")
	post("/sync/set-remote", url.Values{"url": {remote}})
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/sync", nil)
		req.SetBasicAuth("admin", "admin")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if !strings.Contains(rr.Body.String(), "Sync: successful") {
			t.Fatalf("sync %d failed: %s", i+1, rr.Body.String())
		}
	}
	out, err := exec.Command("git", "-C", remote, "log", "--all", "--format=%s").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "TaskA") {
		t.Errorf("task not pushed: %v: %s", err, out)
	}
}
