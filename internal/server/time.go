package server

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/elpatron68/dstask-ui/internal/auth"
	"github.com/elpatron68/dstask-ui/internal/dstask"
	applog "github.com/elpatron68/dstask-ui/internal/log"
)

// formatDuration returns a duration in hours and minutes, such as "3 h 20 min".
func formatDuration(d time.Duration) string {
	minutes := int(d.Round(time.Minute) / time.Minute)
	switch {
	case d > 0 && minutes == 0:
		return "< 1 min"
	case minutes < 60:
		return fmt.Sprintf("%d min", minutes)
	case minutes%60 == 0:
		return fmt.Sprintf("%d h", minutes/60)
	}
	return fmt.Sprintf("%d h %d min", minutes/60, minutes%60)
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// clipPhases returns the parts of the phases between from and to. Phases that
// still last end at now, but keep their mark Running.
func clipPhases(phases []dstask.Phase, from, to, now time.Time) []timePart {
	var parts []timePart
	for _, p := range phases {
		part := timePart{UUID: p.UUID, Start: p.Start, End: p.Until(now), Running: p.End.IsZero()}
		if part.Start.Before(from) {
			part.Start = from
		}
		if part.End.After(to) {
			part.End, part.Running = to, false
		}
		if part.End.After(part.Start) {
			parts = append(parts, part)
		}
	}
	return parts
}

type timePart struct {
	UUID       string
	Start, End time.Time
	Running    bool
}

func (p timePart) Duration() time.Duration { return p.End.Sub(p.Start) }

// splitDays splits a part at midnight.
func (p timePart) splitDays() []timePart {
	var parts []timePart
	for {
		y, m, d := p.Start.Date()
		midnight := time.Date(y, m, d+1, 0, 0, 0, 0, p.Start.Location())
		if !p.End.After(midnight) {
			return append(parts, p)
		}
		first := p
		first.End, first.Running = midnight, false
		parts = append(parts, first)
		p.Start = midnight
	}
}

// taskTime is what the pages show about the time of a single task.
type taskTime struct {
	Total   time.Duration
	Running time.Duration // of the current phase, if there is one
	Since   time.Time
	Phases  []timePart // newest first
}

// taskTimes returns the time spent on tasks by UUID. Errors are only logged:
// the pages are useful without it.
func (s *Server) taskTimes(username string) map[string]*taskTime {
	phases, err := s.runner.Phases(username)
	if err != nil {
		applog.Warnf("reading the time of the tasks failed for %s: %v", username, err)
	}
	now := time.Now()
	times := map[string]*taskTime{}
	for _, p := range phases {
		t := times[p.UUID]
		if t == nil {
			t = &taskTime{}
			times[p.UUID] = t
		}
		part := timePart{UUID: p.UUID, Start: p.Start, End: p.Until(now), Running: p.End.IsZero()}
		if part.End.Before(part.Start) { // the clock of another computer
			part.End = part.Start
		}
		t.Total += part.Duration()
		if part.Running {
			t.Running, t.Since = part.Duration(), part.Start
		}
		t.Phases = append(t.Phases, part)
	}
	for _, t := range times {
		slices.Reverse(t.Phases)
	}
	return times
}

const taskTimeTemplate = `{{with .Time}}<details class="time"><summary>Time spent: {{duration .Total}}{{if not .Since.IsZero}} (running for {{duration .Running}}){{end}}</summary>
<table border="1" cellpadding="4" cellspacing="0" style="width:auto;margin-top:6px;">
  <thead><tr><th>Start</th><th>End</th><th>Duration</th></tr></thead>
  <tbody>{{range .Phases}}<tr><td>{{.Start.Format "2006-01-02 15:04"}}</td><td>{{if .Running}}running{{else}}{{.End.Format "2006-01-02 15:04"}}{{end}}</td><td>{{duration .Duration}}</td></tr>
  {{end}}</tbody>
</table></details>{{end}}`

// timeRange returns the period of the time page: whole days, to is exclusive.
func timeRange(name, fromDay, toDay string, now time.Time) (from, to time.Time, err error) {
	today := startOfDay(now)
	y, m, d := today.Date()
	switch name {
	case "today":
		return today, today.AddDate(0, 0, 1), nil
	case "month":
		return time.Date(y, m, 1, 0, 0, 0, 0, now.Location()), time.Date(y, m+1, 1, 0, 0, 0, 0, now.Location()), nil
	case "custom":
		from, errFrom := time.ParseInLocation("2006-01-02", fromDay, now.Location())
		to, errTo := time.ParseInLocation("2006-01-02", toDay, now.Location())
		if errFrom != nil || errTo != nil || to.Before(from) {
			return today, today.AddDate(0, 0, 1), fmt.Errorf("please enter a first and a last day")
		}
		return from, to.AddDate(0, 0, 1), nil
	}
	monday := time.Date(y, m, d-(int(today.Weekday())+6)%7, 0, 0, 0, 0, now.Location())
	return monday, monday.AddDate(0, 0, 7), nil
}

type timeSum struct {
	Name, ID string
	Project  string
	Total    time.Duration
	Running  bool
}

const timePage = `<h2>Time</h2>
<p>How long your tasks were active: from "start" to "stop" or "done". Tasks that were active at the same time all count in full.</p>
{{if .Error}}<div role="alert" style="background:var(--red);border:1px solid var(--redline);color:var(--redfg);padding:8px;margin-bottom:8px;">{{.Error}}</div>{{end}}
<form method="get" action="/time" style="display:flex;flex-wrap:wrap;gap:8px;align-items:center;margin-bottom:12px;">
  {{range .Ranges}}<a href="/time?range={{.Name}}"{{if .Selected}} style="font-weight:600"{{end}}>{{.Label}}</a>{{end}}
  <input type="hidden" name="range" value="custom">
  <label>From <input type="date" name="from" value="{{.From.Format "2006-01-02"}}" required></label>
  <label>to <input type="date" name="to" value="{{.LastDay.Format "2006-01-02"}}" required></label>
  <button type="submit">Show</button>
</form>
{{if .Tasks}}<p><strong>Total: {{duration .Total}}</strong> · <a href="{{.CSV}}" download>Download as CSV</a></p>
<h3>Tasks</h3>
<table border="1" cellpadding="4" cellspacing="0">
  <thead><tr><th>Task</th><th>Project</th><th style="width:110px;">Time</th></tr></thead>
  <tbody>{{range .Tasks}}<tr><td style="overflow-wrap:anywhere;">{{summaryHTML .ID .Name}}{{if .Running}} <span class="badge status active">active</span>{{end}}</td><td>{{.Project}}</td><td>{{duration .Total}}</td></tr>
  {{end}}</tbody>
</table>
<h3>Projects</h3>
<table border="1" cellpadding="4" cellspacing="0" style="width:auto;">
  <thead><tr><th>Project</th><th style="width:110px;">Time</th></tr></thead>
  <tbody>{{range .Projects}}<tr><td>{{with .Name}}{{.}}{{else}}(no project){{end}}</td><td>{{duration .Total}}</td></tr>
  {{end}}</tbody>
</table>
<h3>Days</h3>
<table border="1" cellpadding="4" cellspacing="0" style="width:auto;">
  <thead><tr><th>Day</th><th style="width:110px;">Time</th></tr></thead>
  <tbody>{{range .Days}}<tr><td>{{.Name}}</td><td>{{duration .Total}}</td></tr>
  {{end}}</tbody>
</table>{{else if not .Error}}<p>No task was active in this period.</p>{{end}}`

func (s *Server) handleTime(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	username, _ := auth.UsernameFromRequest(r)
	now := time.Now()
	q := r.URL.Query()
	name := q.Get("range")
	from, to, rangeErr := timeRange(name, q.Get("from"), q.Get("to"), now)
	var parts []timePart
	infos := map[string]*dstask.TaskFile{}
	if rangeErr == nil {
		phases, err := s.runner.Phases(username)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		parts = clipPhases(phases, from, to, now)
		var uuids []string
		for _, p := range parts {
			uuids = append(uuids, p.UUID)
		}
		slices.Sort(uuids)
		if infos, err = s.runner.TaskInfos(username, slices.Compact(uuids)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	title := func(uuid string) (summary, project string) {
		if t := infos[uuid]; t != nil {
			return t.Summary, t.Project
		}
		return "(removed task)", ""
	}
	if q.Get("format") == "csv" {
		if rangeErr != nil {
			http.Error(w, rangeErr.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="time-%s-%s.csv"`, from.Format("2006-01-02"), to.AddDate(0, 0, -1).Format("2006-01-02")))
		_, _ = w.Write([]byte("\ufeff")) // for umlauts in Excel
		out := csv.NewWriter(w)
		_ = out.Write([]string{"start", "end", "minutes", "project", "task", "uuid"})
		for _, p := range parts {
			end := ""
			if !p.Running {
				end = p.End.Format("2006-01-02 15:04:05")
			}
			summary, project := title(p.UUID)
			_ = out.Write([]string{p.Start.Format("2006-01-02 15:04:05"), end, strconv.Itoa(int(p.Duration().Round(time.Minute) / time.Minute)),
				csvText(project), csvText(summary), p.UUID})
		}
		out.Flush()
		return
	}

	numbers := map[string]string{}
	if uuids, err := s.taskUUIDs(username, "show-open"); err == nil {
		for number, uuid := range uuids {
			numbers[uuid] = number
		}
	}
	var total time.Duration
	tasks, projects, days := map[string]*timeSum{}, map[string]*timeSum{}, map[string]*timeSum{}
	add := func(sums map[string]*timeSum, key string, first timeSum, p timePart) {
		if sums[key] == nil {
			sums[key] = &first
		}
		sums[key].Total += p.Duration()
		sums[key].Running = sums[key].Running || p.Running
	}
	for _, p := range parts {
		total += p.Duration()
		summary, project := title(p.UUID)
		add(tasks, p.UUID, timeSum{Name: summary, ID: numbers[p.UUID], Project: project}, p)
		add(projects, project, timeSum{Name: project}, p)
		for _, d := range p.splitDays() {
			add(days, d.Start.Format("2006-01-02"), timeSum{Name: d.Start.Format("Mon 2006-01-02")}, d)
		}
	}
	q.Set("format", "csv")
	type option struct {
		Name, Label string
		Selected    bool
	}
	if name != "today" && name != "month" && name != "custom" {
		name = "week"
	}
	var ranges []option
	for _, o := range [][2]string{{"today", "Today"}, {"week", "This week"}, {"month", "This month"}} {
		ranges = append(ranges, option{o[0], o[1], o[0] == name})
	}
	data := map[string]any{"Tasks": sortedSums(tasks), "Projects": sortedSums(projects), "Days": sumsByKey(days), "Total": total,
		"From": from, "LastDay": to.AddDate(0, 0, -1), "Ranges": ranges, "CSV": "/time?" + q.Encode(),
		"Active": activeFromPath(r.URL.Path), "Flash": s.getFlash(r)}
	if rangeErr != nil {
		data["Error"] = rangeErr.Error()
	}
	data["ShowCmdLog"], data["CmdEntries"], data["MoreURL"], data["CanShowMore"], data["ReturnURL"] = s.footerData(r, username)
	t := s.page(r)
	template.Must(t.New("content").Parse(timePage))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = t.Execute(w, data)
}

// sortedSums returns the sums, longest time first.
func sortedSums(sums map[string]*timeSum) []*timeSum {
	list := sumsByKey(sums)
	slices.SortStableFunc(list, func(a, b *timeSum) int {
		return cmp.Or(cmp.Compare(b.Total, a.Total), cmp.Compare(a.Name, b.Name))
	})
	return list
}

func sumsByKey(sums map[string]*timeSum) []*timeSum {
	keys := make([]string, 0, len(sums))
	for key := range sums {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	list := make([]*timeSum, 0, len(keys))
	for _, key := range keys {
		list = append(list, sums[key])
	}
	return list
}

// csvText keeps spreadsheets from running text as a formula. Titles of
// imported tasks are foreign.
func csvText(text string) string {
	if text != "" && strings.ContainsRune("=+-@\t\r", rune(text[0])) {
		return "'" + text
	}
	return text
}
