package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPageSize(t *testing.T) {
	for _, c := range []struct {
		query, cookie string
		want          int
	}{
		{"", "", 50}, {"", "100", 100}, {"per_page=7", "100", 7},
		{"per_page=0", "25", 25}, {"per_page=501", "-1", 50}, {"", "x", 50},
	} {
		r := httptest.NewRequest(http.MethodGet, "/open?html=1&"+c.query, nil)
		if c.cookie != "" {
			r.AddCookie(&http.Cookie{Name: "per_page", Value: c.cookie})
		}
		if got := pageSize(r); got != c.want {
			t.Errorf("%q with cookie %q: %d, want %d", c.query, c.cookie, got, c.want)
		}
	}
}

func TestDstask_PageSize(t *testing.T) {
	s, _, run := newDstaskTestServer(t, t.TempDir())
	for _, name := range []string{"TaskA", "TaskB", "TaskC"} {
		run("add", name)
	}
	req := httptest.NewRequest(http.MethodGet, "/open?html=1&page=2", nil)
	req.SetBasicAuth("admin", "admin")
	req.AddCookie(&http.Cookie{Name: "per_page", Value: "2"})
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	body := rr.Body.String()
	if got := visibleTasks(body, []string{"TaskA", "TaskB", "TaskC"}); len(got) != 1 || got[0] != "TaskC" {
		t.Errorf("second page shows %v", got)
	}
	if !strings.Contains(body, "<option selected>2</option><option >25</option>") {
		t.Error("the current size is not selected")
	}
}
