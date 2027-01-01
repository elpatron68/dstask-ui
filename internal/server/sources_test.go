package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elpatron68/dstask-ui/internal/source"
)

type fakeIssue struct {
	Title, Body, State, Due string
	Assigned                bool
}

// fakeForge is a Gitea server with the issues of one repository.
type fakeForge struct {
	*httptest.Server
	mu      sync.Mutex
	issues  map[int]*fakeIssue
	down    bool
	patches int
}

const fakeToken = "s3cret-token"

// setReportDelay also drops a sync that was planned with the former delay.
func setReportDelay(s *Server, delay time.Duration) {
	s.sources.mu.Lock()
	defer s.sources.mu.Unlock()
	if t := s.sources.timers["admin"]; t != nil {
		t.Stop()
		delete(s.sources.timers, "admin")
	}
	s.sources.delay = delay
}

func newFakeForge(t *testing.T) *fakeForge {
	f := &fakeForge{issues: map[int]*fakeIssue{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.down || r.Header.Get("Authorization") != "token "+fakeToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		out := func(n int, i *fakeIssue) map[string]any {
			v := map[string]any{"id": 1000 + n, "number": n, "title": i.Title, "body": i.Body, "state": i.State,
				"html_url": fmt.Sprintf("https://git.example/me/proj/issues/%d", n), "created_at": "2026-01-02T03:04:05Z",
				"repository": map[string]string{"full_name": "me/Proj"}}
			if i.Due != "" {
				v["due_date"] = i.Due
			}
			return v
		}
		if r.URL.Path == "/api/v1/repos/issues/search" {
			list := []any{}
			for n, i := range f.issues {
				if i.Assigned && i.State == "open" && r.URL.Query().Get("page") == "1" {
					list = append(list, out(n, i))
				}
			}
			_ = json.NewEncoder(w).Encode(list)
			return
		}
		if r.URL.Path == "/api/v1/repos/me/Proj/issues" {
			list := []any{}
			for n, i := range f.issues {
				if i.State == "open" && r.URL.Query().Get("page") == "1" {
					list = append(list, out(n, i))
				}
			}
			_ = json.NewEncoder(w).Encode(list)
			return
		}
		var n int
		_, _ = fmt.Sscanf(r.URL.Path, "/api/v1/repos/me/Proj/issues/%d", &n)
		i := f.issues[n]
		if i == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodPatch {
			var change struct{ State string }
			_ = json.NewDecoder(r.Body).Decode(&change)
			i.State = change.State
			f.patches++
		}
		_ = json.NewEncoder(w).Encode(out(n, i))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeForge) set(n int, change func(*fakeIssue)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.issues[n] == nil {
		f.issues[n] = &fakeIssue{State: "open", Assigned: true}
	}
	change(f.issues[n])
}

func (f *fakeForge) state(n int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.issues[n].State
}

// addSource sets up the fake server as source and confirms the import.
func (f *fakeForge) addSource(t *testing.T, s *Server, post func(string, url.Values)) (id, preview string) {
	t.Helper()
	post("/sources", url.Values{"type": {"gitea"}, "server": {f.URL}, "token": {fakeToken}, "close": {"1"}})
	configs, err := s.sources.store.Sources("admin")
	if err != nil || len(configs) != 1 {
		t.Fatalf("source not added: %v %v", configs, err)
	}
	id = configs[0].ID
	preview = getAsAdmin(s.Handler(), "/sources/"+id+"/preview").Body.String()
	post("/sources/"+id+"/confirm", nil)
	return id, preview
}

// taskByUUID returns status, summary and due date of the task of an issue.
func issueTask(t *testing.T, s *Server, forge *fakeForge, n int) (status, summary, due string) {
	t.Helper()
	c := source.Config{Type: "gitea", Server: forge.URL}
	uuid := c.TaskUUID(fmt.Sprint(1000 + n))
	for _, command := range []string{"show-open", "show-resolved"} {
		res := s.runner.Run("admin", 10*time.Second, command, "--")
		tasks, _ := decodeTasksJSONFlexible(res.Stdout)
		for _, task := range tasks {
			if str(firstOf(task, "uuid")) == uuid {
				return str(firstOf(task, "status")), str(firstOf(task, "summary")), str(firstOf(task, "due"))
			}
		}
	}
	return "", "", ""
}

func TestDstask_Sources(t *testing.T) {
	forge := newFakeForge(t)
	home, data := t.TempDir(), t.TempDir()
	s, post, run := newDstaskTestServer(t, home)
	s.UseDataDir(data)
	setReportDelay(s, 0)
	repo := filepath.Join(home, ".dstask")
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// Without issues, the pages still lead to the activation
	post("/sources", url.Values{"type": {"gitea"}, "server": {forge.URL}, "token": {fakeToken}})
	configs, _ := s.sources.store.Sources("admin")
	pages := getAsAdmin(s.Handler(), "/sources").Body.String() + getAsAdmin(s.Handler(), "/sources/"+configs[0].ID+"/preview").Body.String()
	for _, text := range []string{"Not active yet", "Show preview and activate", "nothing to import at the moment", ">Activate</button>"} {
		if !strings.Contains(pages, text) {
			t.Errorf("%q missing", text)
		}
	}
	post("/sources/"+configs[0].ID+"/remove", nil)

	forge.set(1, func(i *fakeIssue) {
		i.Title, i.Body, i.Due = "rm +tag done", "Text <script>alert(1)</script>\n- [ ] step", "2027-03-04T23:59:59Z"
	})
	forge.set(2, func(i *fakeIssue) { i.Title = "Second" })
	forge.set(3, func(i *fakeIssue) { i.Title = "Third" })
	forge.set(4, func(i *fakeIssue) { i.Title, i.Assigned = "Not mine", false })
	post("/tasks", url.Values{"summary": {"Own task"}})

	id, preview := forge.addSource(t, s, post)
	if !strings.Contains(preview, "3 tasks will be added") || !strings.Contains(preview, "Second (me/Proj#2)") {
		t.Errorf("preview: %s", preview)
	}
	sync := func() {
		t.Helper()
		post("/sources/"+id+"/sync", nil)
	}
	check := func(n int, status, summary string) {
		t.Helper()
		if st, sum, _ := issueTask(t, s, forge, n); st != status || sum != summary {
			t.Errorf("issue %d: %q %q, want %q %q", n, st, sum, status, summary)
		}
	}
	number := func(n int) string {
		t.Helper()
		uuids, err := s.taskUUIDs("admin", "show-open")
		if err != nil {
			t.Fatal(err)
		}
		want := source.Config{Type: "gitea", Server: forge.URL}.TaskUUID(fmt.Sprint(1000 + n))
		for number, uuid := range uuids {
			if uuid == want {
				return number
			}
		}
		t.Fatalf("issue %d has no open task", n)
		return ""
	}

	check(1, "pending", "rm +tag done")
	check(2, "pending", "Second")
	check(4, "", "")
	if _, _, due := issueTask(t, s, forge, 1); !strings.HasPrefix(due, "2027-03-04T00:00:00") {
		t.Errorf("due %q", due)
	}
	if out := run("show-open", "project:proj", "+gitea"); strings.Count(out, `"uuid"`) != 3 {
		t.Errorf("project or tag missing: %s", out)
	}
	if n := git("log", "--format=%s", "--grep=Import from"); strings.Count(n, "\n") != 0 || git("status", "--porcelain") != "" {
		t.Errorf("commits: %q", n)
	}
	edit := getAsAdmin(s.Handler(), "/tasks/"+number(1)+"/edit").Body.String()
	if !strings.Contains(edit, `href="https://git.example/me/proj/issues/1"`) {
		t.Error("link to the issue missing")
	}
	if list := getAsAdmin(s.Handler(), "/open?html=1").Body.String(); strings.Contains(list, "<script>alert(1)") {
		t.Error("script of the issue not removed")
	}
	head := git("rev-parse", "HEAD")
	sync()
	if git("rev-parse", "HEAD") != head {
		t.Error("sync without news made a commit")
	}

	// Changes in the source do not touch what belongs to the user
	post("/tasks/"+number(2)+"/edit", url.Values{"summary": {"My title"}, "priority": {"P1"}, "tagsExisting": {"mine"}, "tags": {""}, "notes": {"My notes"}})
	run(number(3), "start")
	forge.set(1, func(i *fakeIssue) { i.Title, i.Due = "Renamed", "2027-05-06T23:59:59Z" })
	forge.set(2, func(i *fakeIssue) { i.Title, i.Body = "Renamed, too", "other" })
	forge.set(3, func(i *fakeIssue) { i.Title = "Third renamed" })
	sync()
	check(1, "pending", "Renamed")
	check(2, "pending", "My title")
	check(3, "active", "Third renamed")
	if _, _, due := issueTask(t, s, forge, 1); !strings.HasPrefix(due, "2027-05-06") {
		t.Errorf("due %q", due)
	}
	if out := run("show-open", "+mine", "P1"); !strings.Contains(out, "My notes") {
		t.Errorf("changes of the user lost: %s", out)
	}

	// No longer assigned: the task stays, but still follows the state
	forge.set(3, func(i *fakeIssue) { i.Assigned = false })
	sync()
	check(3, "active", "Third renamed")
	forge.set(3, func(i *fakeIssue) { i.State = "closed" })
	sync()
	check(3, "resolved", "Third renamed")
	forge.set(3, func(i *fakeIssue) { i.State, i.Assigned = "open", true })
	sync()
	check(3, "pending", "Third renamed")

	// Completed tasks are reported, but not at once, so that undo is possible
	setReportDelay(s, time.Hour)
	run(number(1), "done")
	sync()
	if forge.state(1) != "open" {
		t.Error("reported without delay")
	}
	check(1, "resolved", "Renamed")
	post("/undo", nil)
	check(1, "pending", "Renamed")
	setReportDelay(s, 0)
	sync()
	if forge.state(1) != "open" || forge.patches != 0 {
		t.Error("undone change was reported")
	}
	// Without "Sync now", and while the user keeps changing other tasks
	setReportDelay(s, 100*time.Millisecond)
	post("/tasks/"+number(1)+"/done", nil)
	for start := time.Now(); time.Since(start) < 10*time.Second && forge.state(1) != "closed"; time.Sleep(100 * time.Millisecond) {
		s.sourcesChanged("admin")
	}
	setReportDelay(s, 0)
	if forge.state(1) != "closed" {
		t.Error("completed task not reported")
	}
	sync()
	check(1, "resolved", "Renamed")

	// Both sides done
	run(number(2), "done")
	forge.set(2, func(i *fakeIssue) { i.State = "closed" })
	patches := forge.patches
	sync()
	if forge.patches != patches {
		t.Error("issue closed twice")
	}
	// Reopened in the source
	forge.set(1, func(i *fakeIssue) { i.State = "open" })
	sync()
	check(1, "pending", "Renamed")

	// Without permission to close
	post("/sources/"+id+"/close", url.Values{})
	run(number(1), "done")
	sync()
	if forge.state(1) != "open" {
		t.Error("closed although switched off")
	}
	check(1, "resolved", "Renamed")

	// A removed task does not come back, and its issue stays open
	run(number(3), "remove")
	sync()
	check(3, "", "")
	if forge.state(3) != "open" {
		t.Error("issue of a removed task closed")
	}

	// A failure changes nothing and is shown once
	head = git("rev-parse", "HEAD")
	forge.set(5, func(i *fakeIssue) { i.Title = "Fifth" })
	forge.mu.Lock()
	forge.down = true
	forge.mu.Unlock()
	s.syncSources("admin", false)
	s.syncSources("admin", false)
	shown := func() bool {
		return strings.Contains(getAsAdmin(s.Handler(), "/open?html=1").Body.String(), "Sync with "+strings.TrimPrefix(forge.URL, "http://")+" failed")
	}
	if !shown() || shown() || git("rev-parse", "HEAD") != head {
		t.Error("failure not shown exactly once, or tasks changed")
	}
	forge.mu.Lock()
	forge.down = false
	forge.mu.Unlock()
	post("/sources/"+id+"/pause", nil)
	s.syncSources("admin", false)
	check(5, "", "")
	post("/sources/"+id+"/resume", nil)
	s.syncSources("admin", false)
	check(5, "pending", "Fifth")

	// The token must not leave its file
	page := getAsAdmin(s.Handler(), "/sources").Body.String()
	for _, link := range []string{"https://github.com/settings/personal-access-tokens/new?name=dstask-web&amp;description=Import&#43;issues&#43;as&#43;tasks&amp;issues=write",
		"https://codeberg.org/user/settings/applications", forge.URL + "/user/settings/applications"} {
		if !strings.Contains(page, `href="`+link+`"`) {
			t.Errorf("link %s missing", link)
		}
	}
	grep, _ := exec.Command("git", "-C", repo, "log", "--all", "-p").Output()
	if strings.Contains(page, fakeToken) || strings.Contains(string(grep), fakeToken) || !strings.Contains(page, "Latest sync") {
		t.Errorf("token visible or status missing: %s", regexp.MustCompile(`(?s)<h2>Sources.*?</section>`).FindString(page))
	}

	// All issues of a repository, only after the preview is confirmed
	preview = getAsAdmin(s.Handler(), "/sources/"+id+"/preview?repos=me/Proj").Body.String()
	sync()
	check(4, "", "")
	if !strings.Contains(preview, "Not mine") || !strings.Contains(preview, `name="repos" value="me/Proj"`) {
		t.Errorf("preview of a repository: %s", preview)
	}
	if bad := getAsAdmin(s.Handler(), "/sources/"+id+"/preview?repos=nonsense").Body.String(); !strings.Contains(bad, "is not a repository") || strings.Contains(bad, "/confirm") {
		t.Error("invalid repository accepted")
	}
	post("/sources/"+id+"/confirm", url.Values{"repos": {"me/Proj"}})
	check(4, "pending", "Not mine")
	post("/sources/"+id+"/confirm", url.Values{"repos": {""}})
	check(4, "pending", "Not mine")

	post("/sources/"+id+"/remove", nil)
	check(5, "pending", "Fifth")
}

// Two computers with a common task repository and the same source.
func TestDstask_SourcesOnTwoComputers(t *testing.T) {
	forge := newFakeForge(t)
	for n := 1; n <= 3; n++ {
		forge.set(n, func(i *fakeIssue) { i.Title = fmt.Sprintf("Issue %d", n) })
	}
	remote := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	type computer struct {
		s    *Server
		post func(string, url.Values)
		run  func(...string) string
		repo string
		id   string
	}
	start := func() *computer {
		home := t.TempDir()
		c := &computer{repo: filepath.Join(home, ".dstask")}
		c.s, c.post, c.run = newDstaskTestServer(t, home)
		c.s.UseDataDir(t.TempDir())
		setReportDelay(c.s, 0)
		if out, err := exec.Command("git", "-C", c.repo, "remote", "add", "origin", remote).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return c
	}
	gitSync := func(c *computer) {
		t.Helper()
		if err := c.s.runner.PrepareSync("admin"); err != nil {
			t.Fatal(err)
		}
		if err := resultError(c.s.runner.Sync("admin", time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	a, b := start(), start()
	a.post("/tasks", url.Values{"summary": {"Own"}})
	gitSync(a)
	gitSync(b)
	// Both import the same issues before they sync with each other
	a.id, _ = forge.addSource(t, a.s, a.post)
	b.id, _ = forge.addSource(t, b.s, b.post)
	gitSync(a)
	gitSync(b)
	gitSync(a)
	for name, c := range map[string]*computer{"a": a, "b": b} {
		if out := c.run("show-open", "--"); strings.Count(out, `"uuid"`) != 4 {
			t.Errorf("computer %s: %s", name, out)
		}
	}
	// One removes a task, the other completes one
	remove := func(c *computer, n int, action string) {
		t.Helper()
		uuids, _ := c.s.taskUUIDs("admin", "show-open")
		for number, uuid := range uuids {
			if uuid == (source.Config{Type: "gitea", Server: forge.URL}).TaskUUID(fmt.Sprint(1000+n)) {
				c.run(number, action)
				return
			}
		}
		t.Fatalf("issue %d not found", n)
	}
	remove(a, 1, "remove")
	remove(b, 2, "done")
	b.post("/sources/"+b.id+"/sync", nil)
	gitSync(a)
	gitSync(b)
	gitSync(a)
	for i := 0; i < 2; i++ {
		a.post("/sources/"+a.id+"/sync", nil)
		b.post("/sources/"+b.id+"/sync", nil)
	}
	for name, c := range map[string]*computer{"a": a, "b": b} {
		if out := c.run("show-open", "--"); strings.Count(out, `"uuid"`) != 2 || strings.Contains(out, "Issue 1") || strings.Contains(out, "Issue 2") {
			t.Errorf("computer %s: %s", name, out)
		}
	}
	if forge.state(1) != "open" || forge.state(2) != "closed" || forge.patches != 1 {
		t.Errorf("issues: %s %s, %d changes", forge.state(1), forge.state(2), forge.patches)
	}
	// A third computer without the sources' state neither repeats nor restores
	c := start()
	gitSync(c)
	forge.addSource(t, c.s, c.post)
	if out := c.run("show-open", "--"); strings.Count(out, `"uuid"`) != 2 {
		t.Errorf("third computer: %s", out)
	}
	if out, _ := exec.Command("git", "-C", c.repo, "status", "--porcelain").Output(); len(out) > 0 {
		t.Errorf("not clean: %s", out)
	}
}

// After a restart of the computer, the app may be faster than the network.
func TestDstask_SourcesRetry(t *testing.T) {
	s, post, _ := newDstaskTestServer(t, t.TempDir())
	s.UseDataDir(t.TempDir())
	forge := newFakeForge(t)
	forge.addSource(t, s, post)
	s.takeSourceFailure("admin")

	address, handler := forge.Listener.Addr().String(), forge.Config.Handler
	forge.Close()
	var waits []time.Duration
	s.syncAllSources(func(d time.Duration) {
		waits = append(waits, d)
		if len(waits) > 1 {
			return
		}
		if !strings.Contains(s.sources.failures["admin"], "failed") {
			t.Error("the first attempt did not fail")
		}
		l, err := net.Listen("tcp", address)
		if err != nil {
			t.Fatal(err)
		}
		again := &http.Server{Handler: handler}
		go func() { _ = again.Serve(l) }()
		t.Cleanup(func() { _ = again.Close() })
	})
	if !slices.Equal(waits, []time.Duration{time.Minute, 14 * time.Minute}) {
		t.Errorf("waits: %v", waits)
	}
	if message := s.takeSourceFailure("admin"); message != "" {
		t.Errorf("failure shown although it works again: %s", message)
	}
	waits = nil
	s.syncAllSources(func(d time.Duration) { waits = append(waits, d) })
	if !slices.Equal(waits, []time.Duration{15 * time.Minute}) {
		t.Errorf("waits without a failure: %v", waits)
	}
}

func TestIsUnreachable(t *testing.T) {
	client := &http.Client{Timeout: 5 * time.Second}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = l.Close()
	if _, err := client.Get("http://" + l.Addr().String()); !isUnreachable(err) {
		t.Errorf("refused connection: %v", err)
	}
	dns := &url.Error{Op: "Get", URL: "https://example.com", Err: &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host"}}}
	if !isUnreachable(fmt.Errorf("sync: %w", dns)) {
		t.Error("unknown host")
	}
	for _, err := range []error{nil, errors.New("401 Unauthorized"), context.DeadlineExceeded} {
		if isUnreachable(err) {
			t.Errorf("%v counts as unreachable", err)
		}
	}
}
