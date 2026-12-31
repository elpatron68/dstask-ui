package server

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/elpatron68/dstask-ui/internal/source/davtest"
)

func TestDstask_SourcesCalDAV(t *testing.T) {
	srv := davtest.New(t)
	due := time.Now().AddDate(0, 0, 3)
	home, weekly, shared := davtest.Home+"1.ics", davtest.Home+"2.ics", davtest.Shared+"3.ics"
	srv.Set(home, davtest.Todo("one", "Milk", "DUE;VALUE=DATE:"+due.Format("20060102"), `DESCRIPTION:- [ ] fresh`, "X-KEEP:1"))
	srv.Set(weekly, davtest.Todo("two", "Weekly", "RRULE:FREQ=WEEKLY"))
	srv.Set(shared, davtest.Todo("three", "Not mine"))

	s, post, _ := newDstaskTestServer(t, t.TempDir())
	s.UseDataDir(t.TempDir())
	setReportDelay(s, 0)
	form := url.Values{"type": {"caldav"}, "server": {srv.URL}, "user": {davtest.User}, "token": {davtest.Password}, "close": {"1"}, "repos": {"ignored for this type"}}
	post("/sources", form)
	configs, _ := s.sources.store.Sources("admin")
	if len(configs) != 1 || configs[0].Repos != nil {
		t.Fatalf("source: %+v", configs)
	}
	id := configs[0].ID
	form.Set("server", srv.URL+"/dav")
	r := httptest.NewRequest("POST", "/sources", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetBasicAuth("admin", "admin")
	s.Handler().ServeHTTP(httptest.NewRecorder(), r)
	if configs, _ := s.sources.store.Sources("admin"); len(configs) != 1 {
		t.Error("the same server was added twice")
	}
	preview := getAsAdmin(s.Handler(), "/sources/"+id+"/preview").Body.String()
	for _, want := range []string{"3 tasks will be added", "Milk (My Home)", "Not mine (Shared)", "repeating tasks"} {
		if !strings.Contains(preview, want) {
			t.Errorf("%q missing in the preview", want)
		}
	}
	post("/sources/"+id+"/confirm", nil)

	task := func(title string) map[string]any {
		t.Helper()
		for _, command := range []string{"show-open", "show-resolved"} {
			tasks, _ := decodeTasksJSONFlexible(s.runner.Run("admin", 10*time.Second, command, "--").Stdout)
			for _, task := range tasks {
				if str(firstOf(task, "summary")) == title {
					return task
				}
			}
		}
		t.Fatalf("%s missing", title)
		return nil
	}
	status := func(title string) string { return str(firstOf(task(title), "status")) }
	if m := task("Milk"); str(firstOf(m, "project")) != "my-home" || !strings.HasPrefix(str(firstOf(m, "due")), due.Format("2006-01-02")) {
		t.Errorf("task: %v", m)
	}
	before := srv.Object(weekly) + srv.Object(shared)
	for _, title := range []string{"Milk", "Weekly", "Not mine"} {
		post("/tasks/"+str(firstOf(task(title), "id", "ID"))+"/done", nil)
	}
	post("/sources/"+id+"/sync", nil)
	if o := srv.Object(home); !strings.Contains(o, "STATUS:COMPLETED") || !strings.Contains(o, "X-KEEP:1") {
		t.Errorf("not completed: %s", o)
	}
	if srv.Object(weekly)+srv.Object(shared) != before {
		t.Error("repeating or read-only task changed")
	}
	if changed, err := s.syncer("admin", configs[0]).HasChanges(); changed || err != nil {
		t.Errorf("still changes to report: %v %v", changed, err)
	}
	if e := s.takeSourceFailure("admin"); e != "" {
		t.Error(e)
	}
	for _, title := range []string{"Milk", "Weekly", "Not mine"} {
		if st := status(title); st != "resolved" {
			t.Errorf("%s is %s", title, st)
		}
	}
	// Reopened by another program
	srv.Set(home, davtest.Todo("one", "Milk", "STATUS:NEEDS-ACTION"))
	post("/sources/"+id+"/sync", nil)
	if st := status("Milk"); st == "resolved" {
		t.Error("not reopened")
	}
	// The next occurrence reopens the task, but only once
	next := time.Now().AddDate(0, 0, 7)
	srv.Set(weekly, davtest.Todo("two", "Weekly", "RRULE:FREQ=WEEKLY", "DUE;VALUE=DATE:"+next.Format("20060102")))
	post("/sources/"+id+"/sync", nil)
	if m := task("Weekly"); str(firstOf(m, "status")) == "resolved" || !strings.HasPrefix(str(firstOf(m, "due")), next.Format("2006-01-02")) {
		t.Errorf("next occurrence: %v", m)
	}
	post("/tasks/"+str(firstOf(task("Weekly"), "id", "ID"))+"/done", nil)
	post("/sources/"+id+"/sync", nil)
	if st := status("Weekly"); st != "resolved" {
		t.Errorf("same occurrence reopened: %s", st)
	}
	// Moved to another list and completed
	srv.Set(home, "")
	srv.Set(davtest.Shared+"1.ics", davtest.Todo("one", "Milk", "STATUS:COMPLETED", "COMPLETED:20260101T000000Z"))
	post("/sources/"+id+"/sync", nil)
	if st := status("Milk"); st != "resolved" {
		t.Errorf("completed in another list, but %s", st)
	}
	pages := getAsAdmin(s.Handler(), "/sources").Body.String()
	if strings.Contains(pages+preview, davtest.Password) {
		t.Error("the password is shown")
	}
}
