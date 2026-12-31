package server

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestDraftStore(t *testing.T) {
	var d draftStore
	first := d.add("anna", "/tasks/new", url.Values{"summary": {"a"}})
	if got := d.get("anna", "/tasks/new", first); got.Get("summary") != "a" {
		t.Errorf("draft not found: %v", got)
	}
	for _, c := range [][3]string{{"eve", "/tasks/new", first}, {"anna", "/templates/new", first}, {"anna", "/tasks/new", ""}, {"anna", "/tasks/new", "x"}} {
		if d.get(c[0], c[1], c[2]) != nil {
			t.Errorf("draft returned for %v", c)
		}
	}
	for range maxDrafts {
		d.add("anna", "/tasks/new", nil)
	}
	if len(d.byUser["anna"]) != maxDrafts || d.get("anna", "/tasks/new", first) != nil {
		t.Error("old drafts were not dropped")
	}
	last := d.add("anna", "/tasks/new", url.Values{})
	d.byUser["anna"][maxDrafts-1].created = time.Now().Add(-2 * draftLifetime)
	if d.get("anna", "/tasks/new", last) != nil {
		t.Error("an expired draft was returned")
	}
}

func TestDstask_FailedFormsKeepInput(t *testing.T) {
	s, _, run := newDstaskTestServer(t, t.TempDir())
	run("add", "Known", "+home", "+work", "project:garden")
	run("template", "Pattern", "+home")
	id := addedTemplateID(t, s)
	// send returns the page after the redirect
	send := func(path string, form url.Values) (string, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.SetBasicAuth("admin", "admin")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		s.Handler().ServeHTTP(rr, req)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("%s: status %d: %s", path, rr.Code, rr.Body)
		}
		page := httptest.NewRequest(http.MethodGet, rr.Header().Get("Location"), nil)
		page.SetBasicAuth("admin", "admin")
		for _, c := range rr.Result().Cookies() {
			page.AddCookie(c)
		}
		out := httptest.NewRecorder()
		s.Handler().ServeHTTP(out, page)
		return rr.Header().Get("Location"), out.Body.String()
	}
	common := url.Values{
		"summary": {`Say "hi" <b>`}, "projectSelect": {"garden"}, "tagsExisting": {"work"}, "tags": {"new1, new2"}, "due": {"nonsense"},
	}
	task := url.Values{"priority": {"P1"}, "notes": {"line 1\n</textarea><b>"}, "music_name": {"Radio"}, "music_url": {"https://example.com/a?b=1&c=2"}}
	wantCommon := []string{
		`name="summary" value="Say "hi" <b>"`, `<option value="garden" selected>`, `value="work" checked`, `name="tags" value="new1, new2"`, `name="due" value="nonsense"`,
		`"nonsense" is not a valid due date`,
	}
	wantTask := []string{`<option value="P1" selected>`, "line 1\n</textarea><b></textarea>", `name="music_name" value="Radio"`, `name="music_url" value="https://example.com/a?b=1&c=2"`}
	for _, c := range []struct {
		path string
		task bool
	}{{"/tasks", true}, {"/tasks/1/edit", true}, {"/templates", false}, {"/templates/" + id + "/edit", false}} {
		form, want := url.Values{}, wantCommon
		for k, v := range common {
			form[k] = v
		}
		if c.task {
			want = append(want[:len(want):len(want)], wantTask...)
			for k, v := range task {
				form[k] = v
			}
		}
		if c.path == "/tasks" {
			form.Set("template", id)
			want = append(want, `<option value="`+id+`" selected>`)
		}
		if strings.HasSuffix(c.path, "/tasks/1/edit") {
			form.Set("return_to", "/next?html=1")
			want = append(want, `name="return_to" value="/next?html=1"`)
		}
		location, raw := send(c.path, form)
		if strings.Contains(raw, "</textarea><b>") || strings.Contains(raw, `" <b>`) {
			t.Errorf("%s: input is not escaped", c.path)
		}
		body := html.UnescapeString(raw)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: %q is missing", c.path, w)
			}
		}
		if strings.Contains(body, `value="home" checked`) {
			t.Errorf("%s: a tag that was not selected is checked", c.path)
		}
		// Without the token, the form is not filled
		page, _, _ := strings.Cut(location, "?")
		if body := getAsAdmin(s.Handler(), page).Body.String(); strings.Contains(body, `value="nonsense"`) {
			t.Errorf("%s: the draft appears without its token", c.path)
		}

		form.Set("summary", "  ")
		form.Del("projectSelect")
		form.Set("project", "typed")
		_, raw = send(c.path, form)
		if !strings.Contains(raw, "please enter a summary") || !strings.Contains(raw, `name="project" value="typed"`) || !strings.Contains(raw, `value="work" checked`) {
			t.Errorf("%s: input lost without a summary", c.path)
		}
	}
}

func addedTemplateID(t *testing.T, s *Server) string {
	t.Helper()
	ids, err := s.taskUUIDs("admin", "show-templates")
	if err != nil || len(ids) != 1 {
		t.Fatalf("templates: %v %v", ids, err)
	}
	for id := range ids {
		return id
	}
	return ""
}
