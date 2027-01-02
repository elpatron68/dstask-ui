package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestMessages(t *testing.T) {
	for _, c := range [][2]string{
		{actionMessage("done", "Buy  milk\n"), "Task completed: Buy milk"},
		{actionMessage("note", ""), "Note added"},
		{actionMessage("start", strings.Repeat("ü", 81)), "Task started: " + strings.Repeat("ü", 80) + "…"},
		{actionError("stop", errors.New("x")), "The task could not be paused: x"},
	} {
		if c[0] != c[1] {
			t.Errorf("%q, want %q", c[0], c[1])
		}
	}
	for in, want := range map[string]string{
		"invalid state transition: pending -> paused\n":     "its status is pending and cannot change to paused.",
		"Invalid due date format: x\nExpected format: YYYY": `"x" is not a valid due date. Use a date such as 2030-12-31, or words such as friday or next-monday.`,
		"something else": "something else",
	} {
		if got := explainDstask(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	for _, c := range []struct {
		action              string
		ok, skipped, failed int
		want                string
	}{
		{"start", 2, 0, 0, "success 2 tasks started"},
		{"done", 1, 0, 2, "warning 1 task completed, 2 failed"},
		{"note", 0, 2, 0, "warning Note added to 0 tasks, 2 skipped because the note is empty"},
		{"other", 0, 2, 0, "error Unknown batch action"},
	} {
		if kind, message := batchMessage(c.action, c.ok, c.skipped, c.failed); kind+" "+message != c.want {
			t.Errorf("%q %q, want %q", kind, message, c.want)
		}
	}
}

func TestDstask_ActionMessages(t *testing.T) {
	s, _, run := newDstaskTestServer(t, t.TempDir())
	run("add", "First")
	send := func(path string, form url.Values) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.SetBasicAuth("admin", "admin")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		s.Handler().ServeHTTP(rr, req)
		for _, c := range rr.Result().Cookies() {
			if c.Name == "flash" {
				text, _ := url.QueryUnescape(c.Value)
				return text
			}
		}
		return ""
	}
	for _, c := range []struct {
		path string
		form url.Values
		want string
	}{
		{"/tasks", url.Values{"summary": {"Buy <b>milk</b>"}}, "success#2|Task created: Buy <b>milk</b>"},
		{"/tasks/2/start", nil, "success|Task started: Buy <b>milk</b>"},
		{"/tasks/2/stop", nil, "success|Task paused: Buy <b>milk</b>"},
		{"/tasks/2/note", url.Values{"note": {"n"}}, "success|Note added: Buy <b>milk</b>"},
		{"/tasks/2/note", nil, "error|The note could not be added: note required"},
		{"/tasks/2/edit", url.Values{"summary": {"Buy bread"}}, "success|Task updated: Buy bread"},
		{"/tasks/submit", url.Values{"id": {"2"}, "action": {"done"}}, "success|Task completed: Buy bread"},
		{"/tasks/1/remove", nil, "success|Task removed: First"},
		{"/tasks", url.Values{"summary": {"Call Anna"}, "start": {"1"}}, "success|Task created and started: Call Anna"},
		{"/tasks/99/start", nil, "error|The task could not be started: "},
		{"/context", url.Values{"value": {"+work"}}, "success|Context set: +work"},
		{"/templates", url.Values{"summary": {"Weekly"}}, "success|Template created: Weekly"},
	} {
		if got := send(c.path, c.form); got != c.want && !(strings.HasSuffix(c.want, ": ") && strings.HasPrefix(got, c.want)) {
			t.Errorf("%s: %q, want %q", c.path, got, c.want)
		}
	}
	// Errors tell what to do
	run("context", "none")
	run("add", "Open list", "/", "- [ ] item")
	tasks, err := s.openTasks("admin")
	if err != nil {
		t.Fatal(err)
	}
	id := ""
	for _, task := range tasks {
		if str(task["summary"]) == "Open list" {
			id = str(task["id"])
		}
	}
	for _, c := range []struct {
		path string
		form url.Values
		want string
	}{
		{"/tasks/" + id + "/done", nil, "error|The task could not be completed: its notes contain open checkboxes"},
		{"/tasks/99/start", nil, "error|The task could not be started: there is no open task with the number 99."},
		{"/tasks/99/edit", url.Values{"summary": {"x"}}, "warning|This task is no longer open."},
		{"/tasks/" + id + "/edit", url.Values{"summary": {"Open list"}, "due": {"nonsense"}}, `error|The task could not be changed: "nonsense" is not a valid due date.`},
		{"/tasks", url.Values{"summary": {"x"}, "due": {"nonsense"}}, `error|The task could not be created: "nonsense" is not a valid due date.`},
		{"/templates", url.Values{"summary": {"x"}, "due": {"nonsense"}}, `error|The template could not be created: "nonsense" is not a valid due date.`},
		{"/context", url.Values{"value": {"some words"}}, "error|The context could not be set: it can only contain tags"},
	} {
		if got := send(c.path, c.form); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: %q, want %q", c.path, got, c.want)
		}
	}
	if rr := getAsAdmin(s.Handler(), "/tasks/99/edit"); rr.Code != http.StatusSeeOther {
		t.Errorf("page of a missing task: status %d", rr.Code)
	}

	// Undo names the change that it takes back
	run("context", "none")
	run("add", "Last")
	if got := send("/undo", nil); !strings.HasPrefix(got, "success|Undone: ") || !strings.Contains(got, "Last") {
		t.Errorf("undo: %q", got)
	}
}
