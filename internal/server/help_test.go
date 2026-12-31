package server

import (
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestHelpPage(t *testing.T) {
	h := newTestServer(t).Handler()
	rr := getAsAdmin(h, "/help")
	body := rr.Body.String()
	if rr.Code != http.StatusOK || !strings.Contains(body, `class="active">Help`) || !strings.Contains(body, "documentation on GitHub") {
		t.Fatalf("status %d: %s", rr.Code, body)
	}
	for _, m := range regexp.MustCompile(`href="#([^"]+)"`).FindAllStringSubmatch(body, -1) {
		if !strings.Contains(body, `<h3 id="`+m[1]+`">`) {
			t.Errorf("section %q is missing", m[1])
		}
	}
}

// The help must not promise anything that dstask does not do.
func TestDstask_HelpExamples(t *testing.T) {
	s, post, run := newDstaskTestServer(t, t.TempDir())
	names := []string{"TaskMilk", "TaskReport", "TaskTeam", "TaskHouse"}
	run("add", names[0], "project:garden", "due:2020-01-01")
	run("add", names[1], "+work", "P1", "due:today")
	run("add", names[2], "+team:a", "P3")
	run("add", names[3], "project:new house")
	milk, report, team, house := names[0], names[1], names[2], names[3]
	want := map[string][]string{
		"milk": {milk}, "+work": {report}, "-work": {milk, team, house}, "+team:*": {team}, "-*": {milk, house},
		"project:garden": {milk}, `project:"new house"`: {house}, "-project:garden": {report, team, house},
		"P1": {report}, "due:overdue": {milk, report}, "due:this-week": {report}, "+work P1 report": {report},
	}
	for _, e := range filterExamples {
		rr := getAsAdmin(s.Handler(), listURL(e.Filter))
		if got := visibleTasks(rr.Body.String(), names); rr.Code != http.StatusOK || !reflect.DeepEqual(got, want[e.Filter]) {
			t.Errorf("%s: status %d, %q, want %q", e.Filter, rr.Code, got, want[e.Filter])
		}
	}
	for _, due := range dueExamples {
		post("/tasks/1/edit", url.Values{"summary": {milk}, "due": {due}})
		if date, _ := taskDue(s.findTask("admin", "1", "1")); date == "" || date == "2020-01-01" {
			t.Errorf("due %q: %q", due, date)
		}
		post("/tasks/1/edit", url.Values{"summary": {milk}, "due": {""}})
	}
	// New tasks get priority P2 and the tags and project of the context
	run("context", "+ctx", "project:cp")
	post("/tasks", url.Values{"summary": {"TaskNew"}})
	if task := s.findTask("admin", "5", "5"); !reflect.DeepEqual(taskTags(task), []string{"ctx"}) || str(task["project"]) != "cp" || str(task["priority"]) != "P2" {
		t.Errorf("new task in a context: %v", task)
	}
	// Open checkboxes prevent completion
	run("context", "none")
	if err := s.runner.UpdateTaskFields("admin", str(s.findTask("admin", "4", "4")["uuid"]), map[string]string{"notes": "- [ ] call Anna"}); err != nil {
		t.Fatal(err)
	}
	if err := s.runTaskAction("admin", "done", "4", ""); err == nil {
		t.Error("a task with an open checkbox was completed")
	}
}
