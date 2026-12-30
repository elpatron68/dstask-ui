package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestTaskActionArgs(t *testing.T) {
	cases := []struct {
		action, id, note string
		want             []string // nil: error
	}{
		{"start", "1", "ignored", []string{"start", "1"}},
		{"done", "1", " ", []string{"done", "1"}},
		{"done", "1", "2", []string{"done", "1", " 2"}},
		{"note", "1", "+tag", []string{"note", "1", " +tag"}},
		{"note", "1", "", nil},
		{"done", "", "", nil},
		{"done", "+tag", "", nil},
		{"sync", "1", "", nil},
	}
	for _, tc := range cases {
		got, err := taskActionArgs(tc.action, tc.id, tc.note)
		if (err != nil) != (tc.want == nil) || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s %q %q: got %q %v, want %q", tc.action, tc.id, tc.note, got, err, tc.want)
		}
	}
}

func TestDstask_ClosingNote(t *testing.T) {
	_, post, run := newDstaskServer(t)
	run("add", "TaskA")
	run("add", "TaskB")
	run("add", "TaskC")
	post("/tasks/1/note", url.Values{"note": {"+first"}})
	post("/tasks/1/done", url.Values{"note": {"2"}}) // must not complete task 2
	post("/tasks/submit", url.Values{"id": {"3"}, "action": {"done"}, "note": {"project:x done"}})

	if open := run("show-open"); !strings.Contains(open, "TaskB") || strings.Contains(open, "TaskA") || strings.Contains(open, "TaskC") {
		t.Fatalf("wrong tasks completed: %s", open)
	}
	resolved := run("show-resolved")
	for _, want := range []string{"+first", ` 2"`, "project:x done"} {
		if !strings.Contains(resolved, want) {
			t.Errorf("note %q missing: %s", want, resolved)
		}
	}
}

func TestDstask_Unorganised(t *testing.T) {
	h, _, run := newDstaskServer(t)
	run("add", "TaskA", "+tag")
	run("add", "TaskB", "project:x")
	run("add", "TaskC", "P1")
	run("add", "TaskD")
	run("context", "+tag")
	all := []string{"TaskA", "TaskB", "TaskC", "TaskD"}
	for query, want := range map[string][]string{
		"": {"TaskC", "TaskD"}, "&priority=P1": {"TaskC"}, "&q=taskd": {"TaskD"}, "&dueFilterType=none": {"TaskC", "TaskD"},
	} {
		rr := getAsAdmin(h, "/unorganised?html=1"+query)
		if got := visibleTasks(rr.Body.String(), all); rr.Code != 200 || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: status %d, got %v, want %v", query, rr.Code, got, want)
		}
	}
}

// undo posts to /undo and returns the flash cookie.
func undo(h http.Handler, steps, head string) string {
	form := url.Values{"steps": {steps}, "head": {head}}
	req := httptest.NewRequest(http.MethodPost, "/undo", strings.NewReader(form.Encode()))
	req.SetBasicAuth("admin", "admin")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	for _, c := range rr.Result().Cookies() {
		if c.Name == "flash" {
			v, _ := url.QueryUnescape(c.Value)
			return v
		}
	}
	return ""
}

func TestDstask_UndoSeveral(t *testing.T) {
	h, _, run := newDstaskServer(t)
	headRe := regexp.MustCompile(`name="head" value="(\w+)"`)
	head := func() string {
		t.Helper()
		m := headRe.FindStringSubmatch(getAsAdmin(h, "/history").Body.String())
		if m == nil {
			t.Fatal("no undoable change on the history page")
		}
		return m[1]
	}
	if body := getAsAdmin(h, "/history").Body.String(); !strings.Contains(body, "No changes yet") {
		t.Fatal("empty history not handled")
	}
	run("add", "TaskA")
	if f := undo(h, "1", ""); !strings.HasPrefix(f, "error") {
		t.Fatalf("undo of the first change must fail: %q", f)
	}
	run("add", "TaskB")
	run("add", "TaskC")
	seen := head()
	run("add", "TaskD")
	if f := undo(h, "2", seen); !strings.HasPrefix(f, "error") {
		t.Fatalf("undo with outdated history must fail: %q", f)
	}
	if f := undo(h, "2", head()); !strings.HasPrefix(f, "success") {
		t.Fatalf("undo failed: %q", f)
	}
	names := func() []string {
		return visibleTasks(getAsAdmin(h, "/open?html=1").Body.String(), []string{"TaskA", "TaskB", "TaskC", "TaskD"})
	}
	if got := names(); !reflect.DeepEqual(got, []string{"TaskA", "TaskB"}) {
		t.Fatalf("after undo: %v", got)
	}
	// The undo itself can be undone
	if f := undo(h, "2", head()); !strings.HasPrefix(f, "success") || len(names()) != 4 {
		t.Fatalf("undo of the undo failed: %q %v", f, names())
	}

	// An undo that fails halfway is rolled back and keeps local changes
	repo := strings.TrimSpace(run("git", "rev-parse", "--show-toplevel"))
	file := filepath.Join(repo, "music-map.yaml")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("a: 1\n")
	run("add", "TaskE") // commits the file as well
	run("add", "TaskF")
	write("a: 2\n")
	before := head()
	if f := undo(h, "2", before); !strings.HasPrefix(f, "error") {
		t.Fatalf("expected failure because of local changes: %q", f)
	}
	if head() != before {
		t.Error("partial undo was not rolled back")
	}
	if b, _ := os.ReadFile(file); string(b) != "a: 2\n" {
		t.Errorf("local change lost: %q", b)
	}

	// Nothing before a merge can be undone
	run("git", "checkout", "-q", "-b", "other", "HEAD~1")
	if out, err := exec.Command("git", "-C", repo, "commit", "-q", "--allow-empty", "-m", "other").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	run("git", "merge", "-q", "--no-edit", "-")
	run("add", "TaskG")
	if f := undo(h, "2", head()); !strings.HasPrefix(f, "error") {
		t.Fatalf("undo of a merge must fail: %q", f)
	}
	if f := undo(h, "1", head()); !strings.HasPrefix(f, "success") {
		t.Fatalf("undo after a merge failed: %q", f)
	}
}
