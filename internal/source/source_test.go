package source

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNormalizeServer(t *testing.T) {
	for in, want := range map[string]string{
		"":                         "",
		"codeberg.org":             "https://codeberg.org",
		" https://Git.Example/x/ ": "https://git.example/x",
		"http://localhost:3000":    "http://localhost:3000",
		"http://127.0.0.1:3000":    "http://127.0.0.1:3000",
		"http://git.example":       "error",
		"http://localhost.evil":    "error",
		"ftp://git.example":        "error",
		"https://u:p@git.example":  "error",
		"https://git.example/?a=b": "error",
		"https://":                 "error",
	} {
		got, err := NormalizeServer(in)
		if err != nil {
			got = "error"
		}
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// Another UUID for the same item would import everything twice.
func TestTaskUUIDIsStable(t *testing.T) {
	a := Config{ID: "a", Type: "github", Token: "x"}
	b := Config{ID: "b", Type: "github", Token: "y", Close: true}
	const want = "7b48b3d8-4b9b-5c53-89a2-b4555c7b80e1"
	if got := a.TaskUUID("1"); got != want || b.TaskUUID("1") != want {
		t.Errorf("UUID %s, want %s", got, want)
	}
	c := Config{Type: "gitea", Server: "https://codeberg.org"}
	if c.TaskUUID("1") == want || a.TaskUUID("2") == want {
		t.Error("UUID not unique")
	}
}

func TestClean(t *testing.T) {
	it := Item{Title: " a\n\tb\x00 ", Project: "My Repo!", URL: "https://e.example/1",
		Body: "- [ ] one\r\n  * [x] two\n1. [ ] three\n> - [ ] quoted\ntext [ ] stays\x1b"}.clean()
	if it.Title != "a b" || it.Project != "my-repo" {
		t.Errorf("%q %q", it.Title, it.Project)
	}
	if want := "https://e.example/1\n\n- ☐ one\n  * ☑ two\n1. ☐ three\n> - ☐ quoted\ntext [ ] stays"; it.notes() != want {
		t.Errorf("notes %q", it.notes())
	}
	it = Item{Title: strings.Repeat("ä", 600), Body: strings.Repeat("x", 30000)}.clean()
	if len([]rune(it.Title)) != maxTitle+1 || len([]rune(it.Body)) != maxBody+1 {
		t.Error("long texts not shortened")
	}
	if (Item{}).clean().Title == "" {
		t.Error("empty title")
	}
}

func TestStoreIsPrivate(t *testing.T) {
	s := NewStore(t.TempDir())
	add := func(c []Config) ([]Config, error) {
		return append(c, Config{ID: "1", Type: "github", Token: "secret"}), nil
	}
	if err := s.Change("admin", add); err != nil {
		t.Fatal(err)
	}
	c, err := s.Sources("admin")
	if err != nil || len(c) != 1 || c[0].Token != "secret" {
		t.Fatalf("%v %v", c, err)
	}
	if other, _ := s.Sources("other"); len(other) != 0 {
		t.Error("sources of another user")
	}
	if err := s.SaveEntries("admin", c[0], map[string]Entry{"1": {Title: "x"}}); err != nil {
		t.Fatal(err)
	}
	if e, err := s.Entries("admin", c[0]); err != nil || e["1"].Title != "x" {
		t.Errorf("%v %v", e, err)
	}
	if data, _ := os.ReadFile(s.statePath()); strings.Contains(string(data), "secret") {
		t.Error("token in the state")
	}
	if info, err := os.Stat(s.configPath()); err != nil || os.PathSeparator == '/' && info.Mode().Perm() != 0o600 {
		t.Errorf("permissions %v %v", info.Mode(), err)
	}
}

func TestForge(t *testing.T) {
	for _, typ := range []string{"github", "gitea"} {
		t.Run(typ, func(t *testing.T) {
			fail, patched := 0, ""
			prefix, token := "/api/v3", "Bearer tok"
			list := prefix + "/issues"
			if typ == "gitea" {
				prefix, token = "/api/v1", "token tok"
				list = prefix + "/repos/issues/search"
			}
			issue := func(id int, state string) string {
				return fmt.Sprintf(`{"id":%d,"number":%d,"title":"T%d","body":null,"state":%q,"html_url":"https://e.example/%d","created_at":"2026-01-02T03:04:05Z","due_date":"2026-05-06T23:59:59Z","pull_request":null,"repository":{"full_name":"me/Repo"}}`, id, id, id, state, id)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != token {
					t.Errorf("authorization %q", r.Header.Get("Authorization"))
				}
				page := r.URL.Query().Get("page")
				switch {
				case fail != 0 && (page == "2" || page == ""):
					w.WriteHeader(fail)
					fmt.Fprint(w, `{"message":"sorry"}`)
				case r.URL.Path == list && r.URL.Query().Get("state") == "open":
					switch page {
					case "1":
						fmt.Fprintf(w, `[%s,{"id":9,"number":9,"title":"PR","state":"open","pull_request":{"url":"x"}}]`, issue(1, "open"))
					case "2":
						fmt.Fprintf(w, `[%s,%s]`, issue(1, "open"), issue(2, "open"))
					default:
						fmt.Fprint(w, `[]`)
					}
				case strings.HasPrefix(r.URL.Path, prefix+"/repos/me/All/issues") && r.URL.Query().Get("state") == "open":
					if page == "1" { // without repository, like GitHub
						fmt.Fprintf(w, `[%s,{"id":7,"number":70,"title":"Unassigned","state":"open"},{"id":8,"number":8,"state":"open","pull_request":{}}]`, issue(1, "open"))
					} else {
						fmt.Fprint(w, `[]`)
					}
				case r.Method == http.MethodPatch && r.URL.Path == prefix+"/repos/me/Repo/issues/1":
					var change map[string]string
					_ = json.NewDecoder(r.Body).Decode(&change)
					patched = change["state"]
					fmt.Fprint(w, issue(1, patched))
				case r.URL.Path == prefix+"/repos/me/Repo/issues/3":
					fmt.Fprint(w, issue(3, "closed"))
				case r.URL.Path == prefix+"/repos/me/Repo/issues/4": // moved
					fmt.Fprint(w, issue(44, "open"))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()
			p, err := Config{Type: typ, Server: srv.URL, Token: "tok"}.Open()
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			items, err := p.List(ctx)
			if err != nil || len(items) != 2 {
				t.Fatalf("list: %v %v", items, err)
			}
			it := items[0]
			if it.ID != "1" || it.Ref != "me/Repo#1" || it.Project != "Repo" || it.Done || !it.Due.Equal(time.Date(2026, 5, 6, 0, 0, 0, 0, time.Local)) {
				t.Errorf("item %+v", it)
			}
			got, err := p.Get(ctx, []Item{{ID: "3", Ref: "me/Repo#3"}, {ID: "4", Ref: "me/Repo#4"}, {ID: "5", Ref: "me/Repo#5"}})
			if err != nil || len(got) != 1 || !got[0].Done {
				t.Errorf("get: %+v %v", got, err)
			}
			for _, done := range []bool{true, false} {
				if err := p.SetDone(ctx, it, done); err != nil || (patched == "closed") != done {
					t.Errorf("set done %v: %q %v", done, patched, err)
				}
			}
			if err := p.SetDone(ctx, Item{Ref: "../../x#1"}, true); err == nil {
				t.Error("invalid reference accepted")
			}
			p, _ = Config{Type: typ, Server: srv.URL, Token: "tok", Repos: []string{"me/All"}}.Open()
			if items, err := p.List(ctx); err != nil || len(items) != 3 || items[2].Ref != "me/All#70" || items[2].Project != "All" {
				t.Errorf("repository: %+v %v", items, err)
			}
			p, _ = Config{Type: typ, Server: srv.URL, Token: "tok", Repos: []string{"me/Missing"}}.Open()
			if items, err := p.List(ctx); err == nil || items != nil || !strings.Contains(err.Error(), "me/Missing") {
				t.Errorf("missing repository: %v %v", items, err)
			}
			for _, code := range []int{401, 403, 429, 500} {
				fail = code
				if items, err := p.List(ctx); err == nil || items != nil || !strings.Contains(err.Error(), "sorry") || strings.Contains(err.Error(), "tok ") {
					t.Errorf("%d on the second page: %v %v", code, items, err)
				}
			}
		})
	}
	// A page that is not an API
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>") }))
	defer srv.Close()
	p, _ := Config{Type: "gitea", Server: srv.URL, Token: "tok"}.Open()
	if _, err := p.List(context.Background()); err == nil {
		t.Error("HTML accepted")
	}
}

func TestParseRepos(t *testing.T) {
	c := Config{Type: "github"}
	got, err := c.ParseRepos(" a/b, https://github.com/c/d.e/issues\nA/B;https://github.com/f/g.git ")
	if err != nil || strings.Join(got, " ") != "a/b c/d.e f/g" {
		t.Errorf("%v %v", got, err)
	}
	for _, text := range []string{"a", "a/b/c", "../x", "a/..", "a/b?x=1", "https://evil.example/a/b", "a/b#1", strings.Repeat("x", 9) + "/"} {
		if got, err := c.ParseRepos(text); err == nil {
			t.Errorf("%q accepted: %v", text, got)
		}
	}
	if got, err := c.ParseRepos(""); err != nil || got != nil {
		t.Errorf("empty: %v %v", got, err)
	}
}
