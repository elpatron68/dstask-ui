package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestDstask_LiveFilter(t *testing.T) {
	s, _, run := newDstaskTestServer(t, t.TempDir())
	run("add", "TaskA", "+one")
	run("add", "TaskB")
	live := func(query string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/open?html=1&"+query, nil)
		req.SetBasicAuth("admin", "admin")
		req.Header.Set("X-Live-Filter", "1")
		rr := httptest.NewRecorder()
		s.Handler().ServeHTTP(rr, req)
		return rr
	}
	rr := live("q=taska")
	body := rr.Body.String()
	if got := visibleTasks(body, []string{"TaskA", "TaskB"}); !reflect.DeepEqual(got, []string{"TaskA"}) {
		t.Errorf("got %v", got)
	}
	if !strings.HasPrefix(strings.TrimSpace(body), `<div id="results">`) || strings.Contains(body, "<nav") || rr.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("not only the results, or they may be cached: %.200s", body)
	}
	if rr := live("dueFilterType=on&dueFilterDate=nonsense"); rr.Code != 400 || !strings.Contains(rr.Body.String(), `role="alert"`) {
		t.Errorf("invalid filter: %d", rr.Code)
	}
	if n := len(s.cmdStore.List("admin", 0)); n != 0 {
		t.Errorf("%d commands logged while typing", n)
	}
	// The form keeps the order of the list
	if body := getAsAdmin(s.Handler(), "/open?html=1&sort=summary&dir=desc").Body.String(); !strings.Contains(body, `name="sort" value="summary"`) || !strings.Contains(body, `name="dir" value="desc"`) || strings.Contains(body, `name="source"`) {
		t.Error("sort order missing in the form, or a source filter without sources")
	}
}

func TestDstask_SourceFilter(t *testing.T) {
	a, b := newFakeForge(t), newFakeForge(t)
	s, post, _ := newDstaskTestServer(t, t.TempDir())
	s.UseDataDir(t.TempDir())
	setReportDelay(s, 0)
	a.set(1, func(i *fakeIssue) { i.Title = "TaskA" })
	b.set(1, func(i *fakeIssue) { i.Title = "TaskB" })
	post("/tasks", url.Values{"summary": {"TaskOwn"}})
	ids := map[string]string{}
	for name, forge := range map[string]*fakeForge{"a": a, "b": b} {
		post("/sources", url.Values{"type": {"gitea"}, "server": {forge.URL}, "token": {fakeToken}})
		configs, _ := s.sources.store.Sources("admin")
		for _, c := range configs {
			if c.Server == forge.URL {
				ids[name] = c.ID
			}
		}
		post("/sources/"+ids[name]+"/confirm", nil)
	}
	check := func(query string, want ...string) string {
		t.Helper()
		body := getAsAdmin(s.Handler(), query).Body.String()
		if got := visibleTasks(body, []string{"TaskA", "TaskB", "TaskOwn"}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", query, got, want)
		}
		return body
	}
	check("/open?html=1", "TaskA", "TaskB", "TaskOwn")
	body := check("/open?html=1&source="+ids["a"], "TaskA")
	if !strings.Contains(body, `<option value="`+ids["a"]+`" selected>`) || !strings.Contains(body, `<option value="`+ids["b"]+`" >`) {
		t.Error("the form does not offer both sources")
	}
	check("/open?html=1&source="+ids["b"]+"&q=%2Bgitea", "TaskB")
	check("/open?html=1&source=none", "TaskOwn")
	check("/open?html=1&source=removed", "TaskA", "TaskB", "TaskOwn")
	// Also for completed tasks
	post("/tasks/1/done", nil)
	post("/tasks/2/done", nil)
	post("/tasks/3/done", nil)
	check("/resolved?html=1&source="+ids["b"], "TaskB")
}
