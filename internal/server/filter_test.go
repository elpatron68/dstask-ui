package server

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestListFilter(t *testing.T) {
	cases := []struct {
		name, query      string
		operators, words []string
	}{
		{"empty", "", nil, nil},
		{"operators and words", "q=%2Bwork -home fix project:api P1 bug", []string{"+work", "-home", "project:api", "P1"}, []string{"fix", "bug"}},
		{"wildcards", "q=%2Bteam:* -*", []string{"+team:*", "-*"}, nil},
		{"quoted project", `q=project:"my project" -project:"a b" x`, []string{"project:my project", "-project:a b"}, []string{"x"}},
		{"unclosed quote", `q="a b`, nil, []string{"a b"}},
		// dstask would treat these as command, ID, note separator or context switch
		{"special words stay local", "q=remove 12 / -- - %2B", nil, []string{"remove", "12", "/", "--", "-", "+"}},
		{"priorities", "q=P1&priority=P0&priority=P1&priority=--", []string{"P1", "P0"}, nil},
		{"tag", "q=%2Bwork&tag=home&priority=P1", []string{"+work", "+home", "P1"}, nil},
		{"tag twice", "q=%2Bwork&tag=work", []string{"+work"}, nil},
		{"no tags", "tag=-*", []string{"-*"}, nil},
		{"tag is never another operator", "tag=-work", []string{"+-work"}, nil},
		{"due typed", "q=due:this-week", []string{"due:this-week"}, nil},
		{"due period", "dueFilterType=none&dueFilterDate=friday", []string{"due:none"}, nil},
		{"due before", "dueFilterType=before&dueFilterDate=friday", []string{"due.before:friday"}, nil},
		{"due without date", "dueFilterType=on&dueFilterDate=", nil, nil},
		{"due between", "dueFilterType=between&dueFilterDate=2027-01-01&dueFilterTo=2027-01-31", []string{"due.after:2027-01-01", "due.before:2027-01-31"}, nil},
		{"unknown due type", "dueFilterType=x&dueFilterDate=friday", nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, err := url.ParseQuery(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			operators, words := listFilter(q)
			if !reflect.DeepEqual(operators, tc.operators) || !reflect.DeepEqual(words, tc.words) {
				t.Fatalf("got %q %q, want %q %q", operators, words, tc.operators, tc.words)
			}
		})
	}
}

func TestDstask_TagFilter(t *testing.T) {
	s, post, run := newDstaskTestServer(t, t.TempDir())
	h := s.Handler()
	run("add", "TaskA", "+red", "P0")
	run("add", "TaskB", "+red", "+blue")
	run("add", "TaskC")
	run("add", "TaskD", "+old")
	post("/tasks/4/done", nil)
	check := func(path string, want ...string) string {
		t.Helper()
		rr := getAsAdmin(h, path)
		body := rr.Body.String()
		if got := visibleTasks(body, []string{"TaskA", "TaskB", "TaskC", "TaskD"}); rr.Code != 200 || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: status %d, got %v, want %v", path, rr.Code, got, want)
		}
		return body
	}
	contains := func(body, part string, want bool) {
		t.Helper()
		if strings.Contains(body, part) != want {
			t.Errorf("%s in the page: %v, want %v", part, !want, want)
		}
	}
	body := check("/open?html=1&tag=red", "TaskA", "TaskB")
	contains(body, `<option value="red" selected>`, true)
	contains(body, `<option value="blue" >`, true) // also the tags that the list does not show
	contains(body, `<option value="old"`, false)
	check("/open?html=1&tag=red&q=%2Bblue", "TaskB")
	check("/open?html=1&tag=red&priority=P0", "TaskA")
	contains(check("/open?html=1&tag=-*", "TaskC"), `<option value="-*" selected>`, true)
	contains(check("/open?html=1&tag=gone"), `<option value="gone" selected>`, true)

	// Completed tasks have their own tags, filtered or not
	for _, path := range []string{"/resolved?html=1", "/resolved?html=1&tag=old"} {
		body = check(path, "TaskD")
		contains(body, `<option value="old"`, true)
		contains(body, `<option value="red"`, false)
	}
	contains(check("/resolved?html=1&q=nothing"), `<option value="old"`, true)
	contains(check("/unorganised?html=1", "TaskC"), `name="tag"`, false)
}

func TestDstask_Filters(t *testing.T) {
	h, _, run := newDstaskServer(t)
	run("add", "TaskA", "+team:red", "P0", "due:today", "project:my project")
	run("add", "TaskB", "+team:blue", "P1", "due:2099-05-10")
	run("add", "TaskC", "+other", "P2", "due:2099-05-20")
	run("add", "TaskD", "P3")
	all := []string{"TaskA", "TaskB", "TaskC", "TaskD"}

	check := func(query string, status int, want ...string) {
		t.Helper()
		rr := getAsAdmin(h, "/open?html=1&"+query)
		if rr.Code != status {
			t.Errorf("%s: status %d, want %d", query, rr.Code, status)
		}
		if got := visibleTasks(rr.Body.String(), all); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", query, got, want)
		}
	}
	check("", 200, all...)
	check("q=%2Bteam:*", 200, "TaskA", "TaskB")
	check("q=-*", 200, "TaskD")
	check("q=%2Bother", 200, "TaskC")
	check(`q=project:"my+project"`, 200, "TaskA")
	check("priority=P0&priority=P3", 200, "TaskA", "TaskD")
	check("dueFilterType=none", 200, "TaskD")
	check("dueFilterType=any", 200, "TaskA", "TaskB", "TaskC")
	check("dueFilterType=overdue", 200, "TaskA")
	check("dueFilterType=this-week", 200, "TaskA")
	check("dueFilterType=after&dueFilterDate=2099-05-10", 200, "TaskB", "TaskC")
	check("dueFilterType=between&dueFilterDate=2099-05-10&dueFilterTo=2099-05-19", 200, "TaskB")
	check("q=taskb+%2Bteam:*", 200, "TaskB")
	check("dueFilterType=on&dueFilterDate=nonsense", 400)

	// The form shows the current filter, also next to an error message
	body := getAsAdmin(h, "/open?html=1&priority=P1&dueFilterType=between&dueFilterDate=2099-01-01&dueFilterTo=nonsense").Body.String()
	for _, want := range []string{
		`name="priority" value="P1" checked`, `<option value="between" selected>`,
		`name="dueFilterDate" id="dueFilterDate" value="2099-01-01"`,
		`name="dueFilterTo" id="dueFilterTo" value="nonsense"`, `role="alert"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("form does not contain %s", want)
		}
	}
	if strings.Contains(body, `value="P0" checked`) {
		t.Error("P0 must not be checked")
	}

	run("context", "project:other")
	if body := getAsAdmin(h, "/open?html=1&q=project:demo").Body.String(); !strings.Contains(body, "contradicts the active context") {
		t.Error("context conflict is not explained")
	}
	check("q=project:demo", 400)
}
