package source

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGitLab(t *testing.T) {
	fail, event, stuck := 0, "", false
	issue := func(id int, state string) string {
		return fmt.Sprintf(`{"id":%d,"iid":%d,"title":"T%d","description":null,"state":%q,"web_url":"https://e.example/%d","created_at":"2026-01-02T03:04:05.678Z","due_date":"2026-05-06","references":{"short":"#%d","full":"group/sub/Proj#%d"}}`,
			id, id, id, state, id, id, id)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "tok" {
			t.Errorf("token %q", r.Header.Get("PRIVATE-TOKEN"))
		}
		q, project := r.URL.Query(), "/api/v4/projects/group%2Fsub%2FProj"
		path := r.URL.EscapedPath()
		switch {
		case fail != 0 && (q.Get("page") == "2" || q.Get("page") == ""):
			w.WriteHeader(fail)
			fmt.Fprint(w, `{"error":"insufficient_scope","error_description":"needs more rights"}`)
		case path == "/api/v4/issues" && q.Get("scope") == "assigned_to_me" && q.Get("state") == "opened":
			fmt.Fprint(w, map[string]string{"1": "[" + issue(1, "opened") + "]", "2": "[" + issue(1, "opened") + "," + issue(2, "opened") + "]"}[q.Get("page")])
			if q.Get("page") > "2" {
				fmt.Fprint(w, "[]")
			}
		case path == project+"/issues" && q.Get("state") == "opened":
			if q.Get("page") == "1" {
				fmt.Fprint(w, "["+issue(2, "opened")+","+issue(7, "opened")+"]")
			} else {
				fmt.Fprint(w, "[]")
			}
		case path == project+"/issues/1" && r.Method == http.MethodPut:
			var change map[string]string
			_ = json.NewDecoder(r.Body).Decode(&change)
			event = change["state_event"]
			state := map[string]string{"close": "closed", "reopen": "opened"}[event]
			if stuck {
				state = "opened"
			}
			fmt.Fprint(w, issue(1, state))
		case path == project+"/issues/3":
			fmt.Fprint(w, issue(3, "closed"))
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"message":"404 Project Not Found"}`)
		}
	}))
	defer srv.Close()
	open := func(repos ...string) Provider {
		p, err := Config{Type: "gitlab", Server: srv.URL, Token: "tok", Repos: repos}.Open()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	ctx, p := context.Background(), open()
	items, err := p.List(ctx)
	if err != nil || len(items) != 2 {
		t.Fatalf("list: %v %v", items, err)
	}
	it := items[0]
	if it.ID != "1" || it.Ref != "group/sub/Proj#1" || it.Project != "Proj" || it.Done || it.URL != "https://e.example/1" ||
		!it.Due.Equal(time.Date(2026, 5, 6, 0, 0, 0, 0, time.Local)) || it.Created.IsZero() {
		t.Errorf("item %+v", it)
	}
	if items, err := open("group/sub/Proj").List(ctx); err != nil || len(items) != 3 {
		t.Errorf("project: %v %v", items, err)
	}
	if items, err := open("group/missing").List(ctx); err == nil || items != nil || !strings.Contains(err.Error(), "group/missing") || !strings.Contains(err.Error(), "404 Project Not Found") {
		t.Errorf("missing project: %v %v", items, err)
	}
	got, err := p.Get(ctx, []Item{{ID: "3", Ref: "group/sub/Proj#3"}, {ID: "44", Ref: "group/sub/Proj#3"}, {ID: "5", Ref: "group/sub/Proj#5"}})
	if err != nil || len(got) != 1 || !got[0].Done {
		t.Errorf("get: %+v %v", got, err)
	}
	for _, done := range []bool{true, false} {
		if err := p.SetDone(ctx, it, done); err != nil || (event == "close") != done {
			t.Errorf("set done %v: %q %v", done, event, err)
		}
	}
	stuck = true
	if err := p.SetDone(ctx, it, true); err == nil {
		t.Error("unchanged state not noticed")
	}
	for _, ref := range []string{"x#1", "a/b", "a/b#x", "a/b#-1", ""} {
		if err := p.SetDone(ctx, Item{Ref: ref}, true); err == nil {
			t.Errorf("invalid reference %q accepted", ref)
		}
	}
	for _, code := range []int{401, 403, 429, 500} {
		fail = code
		if items, err := p.List(ctx); err == nil || items != nil || !strings.Contains(err.Error(), "needs more rights") {
			t.Errorf("%d on the second page: %v %v", code, items, err)
		}
	}
}

func TestParseReposGitLab(t *testing.T) {
	c := Config{Type: "gitlab"}
	got, err := c.ParseRepos("a/b https://gitlab.com/g/sub/p/-/issues https://gitlab.com/g/q/-/work_items/5, a/b/c/d.git")
	if err != nil || strings.Join(got, " ") != "a/b g/sub/p g/q a/b/c/d" {
		t.Errorf("%v %v", got, err)
	}
	for _, text := range []string{"a", "a/../b", "a//b", "../x/y", "a/b/..", "https://evil.example/a/b", "a/b?x"} {
		if got, err := c.ParseRepos(text); err == nil {
			t.Errorf("%q accepted: %v", text, got)
		}
	}
}
