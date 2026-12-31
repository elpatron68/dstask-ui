package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestBatchArgs(t *testing.T) {
	for query, want := range map[string][]string{
		"addTags=Work,+%2Burgent&removeTags=old":    {"+work", "+urgent", "-old"},
		"project=my+project&priority=P1&due=friday": {"project:my project", "P1", "due:friday"},
		"project=None":            nil,
		"due=none&priority=other": {"due:none"},
	} {
		form, _ := url.ParseQuery(query)
		args, noProject, err := batchArgs(form)
		if err != nil || !reflect.DeepEqual(args, want) || noProject != strings.Contains(query, "None") {
			t.Errorf("%s: %q %v %v, want %q", query, args, noProject, err, want)
		}
	}
	for _, query := range []string{"", "addTags=+,&priority=--", "addTags=a&removeTags=%2BA"} {
		form, _ := url.ParseQuery(query)
		if args, _, err := batchArgs(form); err == nil {
			t.Errorf("%q accepted: %q", query, args)
		}
	}
}

func TestDstask_BatchEdit(t *testing.T) {
	s, _, run := newDstaskTestServer(t, t.TempDir())
	run("add", "TaskA", "+old", "project:one", "due:2099-01-01")
	run("add", "TaskB", "project:two words", "P1")
	run("add", "TaskC", "+old")
	batch := func(form url.Values, ids ...string) (flash, location string) {
		t.Helper()
		form["ids"] = ids
		form.Set("csrf_token", "x")
		if !form.Has("action") {
			form.Set("action", "edit")
		}
		req := httptest.NewRequest(http.MethodPost, "/tasks/batch", strings.NewReader(form.Encode()))
		req.SetBasicAuth("admin", "admin")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Referer", "http://"+req.Host+"/next?html=1&q=Task")
		req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "x"})
		rr := httptest.NewRecorder()
		s.Handler().ServeHTTP(rr, req)
		for _, c := range rr.Result().Cookies() {
			if c.Name == "flash" {
				flash, _ = url.QueryUnescape(c.Value)
			}
		}
		if rr.Code != http.StatusSeeOther && rr.Code != http.StatusBadRequest {
			t.Errorf("status %d", rr.Code)
		}
		return flash, rr.Header().Get("Location")
	}
	check := func(id, tags, project, priority, due string) {
		t.Helper()
		task := s.findTask("admin", id, id)
		date, _ := taskDue(task)
		if got := []string{strings.Join(taskTags(task), ","), str(task["project"]), str(task["priority"]), date}; !reflect.DeepEqual(got, []string{tags, project, priority, due}) {
			t.Errorf("task %s: %q", id, got)
		}
	}

	// The active context neither hides tasks nor changes them
	run("context", "+ctx", "project:ctx")
	flash, location := batch(url.Values{"addTags": {"new"}, "removeTags": {"old"}, "project": {"both sides"}, "due": {"2099-02-03"}}, "1", "2")
	if !strings.HasPrefix(flash, "success") || !strings.Contains(flash, "2 of 2 tasks changed") || location != "/next?html=1&q=Task" {
		t.Errorf("%q %q", flash, location)
	}
	run("context", "none")
	check("1", "new", "both sides", "P2", "2099-02-03")
	check("2", "new", "both sides", "P1", "2099-02-03")
	check("3", "old", "", "P2", "")

	if flash, _ := batch(url.Values{"project": {"none"}, "due": {"none"}, "priority": {"P0"}}, "1", "2", "3"); !strings.Contains(flash, "3 of 3") {
		t.Error(flash)
	}
	check("1", "new", "", "P0", "")
	check("3", "old", "", "P0", "")
	if flash, _ := batch(url.Values{"addTags": {"old"}}, "1", "3", "3"); !strings.Contains(flash, "1 of 2 tasks changed, 1 already as requested") {
		t.Error(flash)
	}
	if flash, _ := batch(url.Values{"project": {"none"}}, "1"); !strings.Contains(flash, "0 of 1 tasks changed, 1 already") {
		t.Error(flash)
	}

	before := run("show-open", "--")
	for want, form := range map[string]url.Values{
		"not a valid due date": {"due": {"nonsense"}, "addTags": {"no"}}, "enter what to change": {}, "at the same time": {"addTags": {"x"}, "removeTags": {"x"}},
	} {
		if flash, _ := batch(form, "1", "2", "3"); !strings.HasPrefix(flash, "error") || !strings.Contains(flash, want) {
			t.Errorf("%s: %q", want, flash)
		}
	}
	if flash, _ := batch(url.Values{"addTags": {"no"}}); !strings.Contains(flash, "Select at least one") {
		t.Error(flash)
	}
	if _, location := batch(url.Values{"addTags": {"no"}}, "1", "+old"); location != "" {
		t.Error("an operator was accepted as ID")
	}
	if run("show-open", "--") != before {
		t.Error("a refused request has changed tasks")
	}
	if flash, _ := batch(url.Values{"addTags": {"yes"}}, "99", "1"); !strings.HasPrefix(flash, "error") || !strings.Contains(flash, "1 of 2 tasks changed") || !strings.Contains(flash, "task 99") {
		t.Error(flash)
	}
	if flash, _ := batch(url.Values{"action": {"start"}}, "1", "2"); !strings.Contains(flash, "2 tasks started") {
		t.Error(flash)
	}
	body := getAsAdmin(s.Handler(), "/open?html=1&q=TaskC").Body.String()
	if !strings.Contains(body, `<option value="yes">`) || !strings.Contains(body, `name="removeTags"`) {
		t.Error("the form does not offer the existing tags")
	}
}
