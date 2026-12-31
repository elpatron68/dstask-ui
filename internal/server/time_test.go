package server

import (
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/elpatron68/dstask-ui/internal/dstask"
)

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0 min", 20 * time.Second: "< 1 min", 45 * time.Minute: "45 min", time.Hour: "1 h", 59*time.Minute + 40*time.Second: "1 h",
		200 * time.Minute: "3 h 20 min", 30 * time.Hour: "30 h",
	} {
		if got := formatDuration(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

func TestTimeRange(t *testing.T) {
	const day = "2006-01-02"
	now := time.Date(2027, 1, 3, 15, 0, 0, 0, time.Local) // a Sunday
	for _, c := range []struct{ name, from, to, wantFrom, wantTo string }{
		{"today", "", "", "2027-01-03", "2027-01-04"}, {"", "", "", "2026-12-28", "2027-01-04"}, {"week", "", "", "2026-12-28", "2027-01-04"},
		{"month", "", "", "2027-01-01", "2027-02-01"}, {"custom", "2026-12-01", "2026-12-01", "2026-12-01", "2026-12-02"},
	} {
		from, to, err := timeRange(c.name, c.from, c.to, now)
		if err != nil || from.Format(day) != c.wantFrom || to.Format(day) != c.wantTo {
			t.Errorf("%s: %v %v %v", c.name, from, to, err)
		}
	}
	for _, c := range [][2]string{{"", ""}, {"2027-01-02", "2027-01-01"}, {"x", "2027-01-01"}} {
		if _, _, err := timeRange("custom", c[0], c[1], now); err == nil {
			t.Errorf("%v accepted", c)
		}
	}
}

func TestClipPhases(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, berlin)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	phases := []dstask.Phase{
		{UUID: "a", Start: at("2026-10-23 22:00"), End: at("2026-10-24 01:00")},
		{UUID: "b", Start: at("2026-10-24 23:00"), End: at("2026-10-26 01:00")}, // the clock is set back on the 25th
		{UUID: "c", Start: at("2026-10-26 08:00")},
		{UUID: "d", Start: at("2026-10-26 12:00")}, // starts after now
	}
	var got []string
	for _, p := range clipPhases(phases, at("2026-10-24 00:00"), at("2026-10-27 00:00"), at("2026-10-26 09:30")) {
		for _, d := range p.splitDays() {
			got = append(got, fmt.Sprintf("%s %s %v %v", d.UUID, d.Start.Format("02"), d.Duration(), d.Running))
		}
	}
	if want := "a 24 1h0m0s false, b 24 1h0m0s false, b 25 25h0m0s false, b 26 1h0m0s false, c 26 1h30m0s true"; strings.Join(got, ", ") != want {
		t.Errorf("%s, want %s", strings.Join(got, ", "), want)
	}
}

func TestDstask_Time(t *testing.T) {
	s, _, run := newDstaskTestServer(t, t.TempDir())
	h := s.Handler()
	now := time.Now().Truncate(time.Second)
	at := func(d time.Time, args ...string) {
		t.Helper()
		t.Setenv("GIT_AUTHOR_DATE", d.Format(time.RFC3339))
		run(args...)
	}
	day := time.Date(now.Year()-1, 3, 10, 9, 0, 0, 0, time.Local)
	page := func(path string) string { t.Helper(); return getAsAdmin(h, path).Body.String() }
	if body := page("/time"); !strings.Contains(body, "No task was active") {
		t.Error("empty repository: ", body)
	}
	at(day, "add", "=Alpha <b>", "project:garden")
	at(day, "add", "Beta")
	at(day, "add", "Gone")
	at(day, "1", "start")
	at(day.Add(90*time.Minute), "1", "stop")
	at(day.Add(2*time.Hour), "2", "start")
	at(day.Add(150*time.Minute), "2", "done")
	at(day.AddDate(0, 0, 1), "3", "start")
	at(day.AddDate(0, 0, 1).Add(10*time.Minute), "3", "stop")
	at(day.AddDate(0, 0, 1).Add(time.Hour), "3", "remove")
	// Started by mistake, and taken back
	at(day.AddDate(0, 0, 2), "1", "start")
	if err := s.runner.Undo("admin", 1, ""); err != nil {
		t.Fatal(err)
	}
	at(now.Add(-65*time.Minute), "1", "start")
	t.Setenv("GIT_AUTHOR_DATE", "")

	period := fmt.Sprintf("range=custom&from=%s&to=%s", day.Format("2006-01-02"), day.AddDate(0, 0, 5).Format("2006-01-02"))
	body := page("/time?" + period)
	for _, want := range []string{"Total: 2 h 10 min", "=Alpha &lt;b&gt;", "<td>garden</td><td>1 h 30 min</td>", "<td>(no project)</td><td>40 min</td>", "(removed task)",
		"<td>" + day.Format("Mon 2006-01-02") + "</td><td>2 h</td>", "Beta"} {
		if !strings.Contains(body, want) {
			t.Errorf("time page: %q is missing", want)
		}
	}
	rr := getAsAdmin(h, "/time?format=csv&"+period)
	lines := strings.Split(strings.TrimSpace(rr.Body.String()), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[1], day.Format("2006-01-02")+" 09:00:00,"+day.Format("2006-01-02")+" 10:30:00,90,garden,'=Alpha <b>,") {
		t.Errorf("CSV: %q", lines)
	}
	if rr := getAsAdmin(h, "/time?range=custom&from=x"); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "please enter a first and a last day") {
		t.Errorf("invalid period: %d", rr.Code)
	}
	if rr := getAsAdmin(h, "/time?range=custom&from=x&format=csv"); rr.Code != http.StatusBadRequest {
		t.Errorf("CSV of an invalid period: %d", rr.Code)
	}
	if body := page("/tasks/1/edit"); !strings.Contains(body, "Time spent: 2 h 35 min (running for 1 h 5 min)") || strings.Count(body, "<td>running</td>") != 1 {
		t.Error("task page without the time")
	}
	for _, path := range []string{"/active?html=1", "/open?html=1", "/now"} {
		if body := page(path); !strings.Contains(body, "active for 1 h 5 min") || !strings.Contains(body, "2 h 35 min") {
			t.Errorf("%s does not show the time", path)
		}
	}
	run("1", "stop") // a new commit must not be hidden by the cache
	if body := page("/tasks/1/edit"); strings.Contains(body, "running") && strings.Contains(body, "<td>running</td>") {
		t.Error("still running after the stop")
	}
}

// What another computer did before a sync counts as well.
func TestDstask_TimeAfterSync(t *testing.T) {
	s, _, run := newDstaskTestServer(t, t.TempDir())
	repo, err := s.runner.RepoDirForUser("admin")
	if err != nil {
		t.Fatal(err)
	}
	git := func(date string, args ...string) {
		t.Helper()
		t.Setenv("GIT_AUTHOR_DATE", date)
		t.Setenv("GIT_COMMITTER_DATE", date)
		gitIn(t, repo, args...)
	}
	date := func(hour int) string { return fmt.Sprintf("2026-03-10T%02d:00:00Z", hour) }
	at := func(hour int, args ...string) {
		t.Helper()
		t.Setenv("GIT_AUTHOR_DATE", date(hour))
		t.Setenv("GIT_COMMITTER_DATE", date(hour))
		run(args...)
	}
	at(1, "add", "Here")
	at(1, "add", "There")
	git(date(1), "branch", "main-copy")
	git(date(1), "checkout", "-q", "-b", "other")
	at(2, "2", "start")
	at(4, "2", "stop")
	git(date(1), "checkout", "-q", "main-copy")
	at(3, "1", "start")
	at(6, "1", "stop")
	git(date(8), "merge", "-q", "--no-edit", "other")
	phases, err := s.runner.Phases("admin")
	if err != nil || len(phases) != 2 {
		t.Fatalf("%v %v", phases, err)
	}
	for i, want := range []time.Duration{2 * time.Hour, 3 * time.Hour} {
		if got := phases[i].End.Sub(phases[i].Start); got != want {
			t.Errorf("phase %d: %v, want %v", i, got, want)
		}
	}
}

func gitIn(t *testing.T, repo string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}
