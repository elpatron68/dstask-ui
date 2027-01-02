package server

import (
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSummaryHTML(t *testing.T) {
	cases := []struct{ id, summary, want string }{
		{"3", "fix <b>", `<a class="task" href="/tasks/3/edit" title="Open task">fix &lt;b&gt;</a>`},
		{"3", "see https://example.com/a now", `<a class="task" href="/tasks/3/edit" title="Open task">see </a><a href="https://example.com/a" target="_blank" rel="noopener">https://example.com/a</a><a class="task" href="/tasks/3/edit" title="Open task"> now</a>`},
		{"0", "done & <b>", "done &amp; &lt;b&gt;"},
	}
	for _, tc := range cases {
		if got := string(summaryHTML(tc.id, tc.summary)); got != tc.want {
			t.Errorf("%q: got %s, want %s", tc.summary, got, tc.want)
		}
	}
}

func TestFilterURL(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/next?html=1&priority=P1&page=3&q=%2Bwork", nil)
	if got, want := filterURL(r, "+home"), "/next?html=1&priority=P1&q=%2Bwork+%2Bhome"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got, want := filterURL(r, "+work"), "/next?html=1&priority=P1&q=%2Bwork"; got != want {
		t.Errorf("operator repeated: got %s, want %s", got, want)
	}
	if got, want := listURL(projectOperator("my project")), "/open?html=1&q=project%3A%22my+project%22"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestFlashMusicToken(t *testing.T) {
	token := "__MUSIC_START__Radio|https://example.com|id=1|vol=0.50"
	f := &flash{Text: token + "\nTask action applied"}
	if f.MusicToken() != token || f.Message() != "Task action applied" {
		t.Errorf("got %q and %q", f.MusicToken(), f.Message())
	}
	f = &flash{Text: "line 1\nline 2"}
	if f.MusicToken() != "" || f.Message() != "line 1\nline 2" {
		t.Errorf("got %q and %q", f.MusicToken(), f.Message())
	}
}

func TestDstask_ListLinksAndContext(t *testing.T) {
	h, _, run := newDstaskServer(t)
	run("add", "TaskA", "+work", "project:my project", "due:2099-05-10")
	run("add", "TaskB", "+home")
	run("add", "TaskC", "+home")
	run("3", "done")

	body := html.UnescapeString(getAsAdmin(h, "/open?html=1").Body.String())
	for _, want := range []string{
		`href="/tasks/1/edit"`, `<td class="due ">2099-05-10</td>`,
		`href="/open?html=1&q=%2Bwork"`, `href="/open?html=1&q=project%3A%22my+project%22"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("list does not contain %s", want)
		}
	}
	if strings.Contains(body, `class="context"`) {
		t.Error("context shown although none is set")
	}
	// The project link must find the task
	if got := visibleTasks(getAsAdmin(h, listURL(projectOperator("my project"))).Body.String(), []string{"TaskA", "TaskB"}); len(got) != 1 || got[0] != "TaskA" {
		t.Errorf("project link finds %v", got)
	}
	// Resolved tasks have no ID, so actions on them would fail
	body = getAsAdmin(h, "/resolved?html=1").Body.String()
	if !strings.Contains(body, "TaskC") || strings.Contains(body, `action="/tasks/`) || strings.Contains(body, `id="batchForm"`) {
		t.Error("resolved list must show the task without actions")
	}

	run("context", "+home")
	if body := getAsAdmin(h, "/open?html=1").Body.String(); !strings.Contains(body, `<strong>&#43;home</strong> is active`) {
		t.Error("active context is not shown")
	}
	if body := getAsAdmin(h, "/unorganised?html=1").Body.String(); strings.Contains(body, `class="context"`) {
		t.Error("unorganised list ignores the context and must not show it")
	}
	if body := getAsAdmin(h, "/tags").Body.String(); !strings.Contains(body, `class="wide active">Tags`) || !strings.Contains(body, `class="phone active">Tags`) ||
		!strings.Contains(body, `<summary class="active-phone">More`) || strings.Contains(body, `class="active">Home`) {
		t.Error("wrong navigation entry highlighted")
	}
}

func TestNavMore(t *testing.T) {
	for page, want := range map[any]string{nil: "", "open": "", "history": "History"} {
		if got := navMore(page); got != want {
			t.Errorf("navMore(%v) = %q, want %q", page, got, want)
		}
	}
}
