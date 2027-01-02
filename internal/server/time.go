package server

import (
	"cmp"
	"encoding/csv"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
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
		part := newTimePart(p, now)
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
	Phase      dstask.Phase // the whole phase
}

func newTimePart(p dstask.Phase, now time.Time) timePart {
	part := timePart{UUID: p.UUID, Start: p.Start, End: p.Until(now), Running: p.End.IsZero(), Phase: p}
	if part.End.Before(part.Start) { // the clock of another computer
		part.End = part.Start
	}
	return part
}

// EditURL is the page for correcting the phase.
func (p timePart) EditURL() string {
	return "/time/" + p.UUID + "/" + strconv.FormatInt(p.Phase.Began.Unix(), 10)
}

// isLong reports whether the user may have forgotten to stop the task.
func (s *Server) isLong(p timePart) bool {
	limit := time.Duration(s.cfg.TimeWarnHours) * time.Hour
	return limit > 0 && !p.Phase.Confirmed && p.Duration() > limit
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
	Long    bool       // the current phase, see isLong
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
		part := newTimePart(p, now)
		if !p.Excluded {
			t.Total += part.Duration()
		}
		if part.Running {
			t.Running, t.Since, t.Long = part.Duration(), part.Start, s.isLong(part)
		}
		t.Phases = append(t.Phases, part)
	}
	for _, t := range times {
		slices.Reverse(t.Phases)
	}
	return times
}

const taskTimeTemplate = `{{with .Time}}<details class="time"><summary>Time spent: {{duration .Total}}{{if not .Since.IsZero}} (running for {{duration .Running}}){{end}}</summary>
{{template "phases" .Phases}}</details>{{end}}`

// phasesTemplate lists phases with links for correcting them.
const phasesTemplate = `<table border="1" cellpadding="4" cellspacing="0" style="width:auto;margin:6px 0;">
  <thead><tr><th>Start</th><th>End</th><th>Duration</th><th></th></tr></thead>
  <tbody>{{range .}}<tr{{if .Phase.Excluded}} style="text-decoration:line-through;color:var(--muted);"{{end}}><td>{{.Start.Format "2006-01-02 15:04"}}</td><td>{{if .Running}}running{{else}}{{.End.Format "2006-01-02 15:04"}}{{end}}</td>
    <td{{if isLong .}} class="long" title="Unusually long: did you forget to stop the task?"{{end}}>{{duration .Duration}}</td>
    <td style="text-decoration:none;"><a href="{{.EditURL}}">correct</a>{{if .Phase.Excluded}} <small>not counted</small>{{else if .Phase.Corrected}} <small title="Recorded: {{.Phase.Began.Format "2006-01-02 15:04"}} – {{if .Phase.Ended.IsZero}}running{{else}}{{.Phase.Ended.Format "2006-01-02 15:04"}}{{end}}">corrected</small>{{end}}</td></tr>
  {{end}}</tbody>
</table>`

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
	Phases   []timePart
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
{{with .Long}}<div style="background:var(--yellow);border:1px solid var(--yellowline);color:var(--yellowfg);padding:8px;margin-bottom:12px;"><strong>Please check these times.</strong> They are unusually long. Did you forget to stop the task?
<ul style="margin:6px 0 0;">{{range .}}<li>{{.Name}}: {{.Start.Format "2006-01-02 15:04"}}, {{duration .Duration}} – {{if .Running}}still active, <a href="{{.EditURL}}">correct the start</a> or stop the task{{else}}<a href="{{.EditURL}}">correct or confirm</a>{{end}}</li>{{end}}</ul></div>{{end}}
{{if .Tasks}}<p><strong>Total: {{duration .Total}}</strong> · <a href="{{.CSV}}" download>Download as CSV</a></p>
<h3>Tasks</h3>
<table border="1" cellpadding="4" cellspacing="0">
  <thead><tr><th>Task</th><th class="wide">Project</th><th style="width:110px;">Time</th></tr></thead>
  <tbody>{{range .Tasks}}<tr><td style="overflow-wrap:anywhere;">{{summaryHTML .ID .Name}}{{if .Running}} <span class="badge status active">active</span>{{end}}
    <details><summary><small>{{len .Phases}} {{if eq (len .Phases) 1}}time{{else}}times{{end}}</small></summary>{{template "phases" .Phases}}</details></td><td class="wide">{{.Project}}</td><td>{{duration .Total}}</td></tr>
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
			if p.Phase.Excluded {
				continue
			}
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
		if p.Phase.Excluded {
			return
		}
		sums[key].Total += p.Duration()
		sums[key].Running = sums[key].Running || p.Running
	}
	type longPart struct {
		timePart
		Name string
	}
	var long []longPart
	for _, p := range parts {
		summary, project := title(p.UUID)
		add(tasks, p.UUID, timeSum{Name: summary, ID: numbers[p.UUID], Project: project}, p)
		whole := newTimePart(p.Phase, now)
		tasks[p.UUID].Phases = append(tasks[p.UUID].Phases, whole)
		if s.isLong(whole) {
			long = append(long, longPart{whole, summary})
		}
		if p.Phase.Excluded {
			continue
		}
		total += p.Duration()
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
	data := map[string]any{"Long": long, "Tasks": sortedSums(tasks), "Projects": sortedSums(projects), "Days": sumsByKey(days), "Total": total,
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

const inputTime = "2006-01-02T15:04" // format of <input type="datetime-local">

const correctTimePage = `<h2>Correct time</h2>
<p><strong>{{.Title}}</strong></p>
<p>Recorded: {{.Part.Phase.Began.Format "2006-01-02 15:04"}} – {{if .Part.Running}}running{{else}}{{.Part.Phase.Ended.Format "2006-01-02 15:04"}}{{end}}
{{- if .Part.Phase.Excluded}}. It does not count at the moment.{{else if .Part.Phase.Corrected}}. It has been corrected.{{end}}</p>
<form method="post" action="{{.Part.EditURL}}">
  <input type="hidden" name="return_to" value="{{.Back}}">
  <div><label>Start: <input type="datetime-local" name="start" value="{{.Start}}" required></label></div>
  {{if .Part.Running}}<p>The task is still active. Stop it first if you want to correct the end.</p>
  {{else}}<div><label>End: <input type="datetime-local" name="end" value="{{.End}}" required></label></div>{{end}}
  <div style="display:flex;flex-wrap:wrap;gap:8px;align-items:center;">
    <button type="submit" name="action" value="save" title="Saving without a change confirms the time">Save</button>
    {{if not (or .Part.Running .Part.Phase.Excluded)}}<button type="submit" name="action" value="exclude" formnovalidate>Do not count this time</button>{{end}}
    {{if .Part.Phase.Corrected}}<button type="submit" name="action" value="restore" formnovalidate>Restore recorded time</button>{{end}}
    <a href="{{.Back}}">Cancel</a>
  </div>
</form>
<p><small>The history of the task stays as it is. "Undo" takes a correction back.</small></p>`

// handleCorrectTime shows and saves the correction of a phase:
// /time/{UUID of the task}/{recorded start}.
func (s *Server) handleCorrectTime(w http.ResponseWriter, r *http.Request) {
	username, _ := auth.UsernameFromRequest(r)
	uuid, began, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/time/"), "/")
	phases, err := s.runner.Phases(username)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	i := slices.IndexFunc(phases, func(p dstask.Phase) bool {
		return p.UUID == uuid && strconv.FormatInt(p.Began.Unix(), 10) == began
	})
	if i < 0 {
		s.setFlash(w, "warning", "This time no longer exists. It may have been taken back in the meantime.")
		http.Redirect(w, r, "/time", http.StatusSeeOther)
		return
	}
	now := time.Now()
	part := newTimePart(phases[i], now)
	title := "(removed task)"
	if infos, err := s.runner.TaskInfos(username, []string{uuid}); err == nil && infos[uuid] != nil {
		title = infos[uuid].Summary
	}

	switch r.Method {
	case http.MethodGet, http.MethodHead:
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		c, err := correction(part, phases, r.PostForm, now)
		if err == nil {
			_, err = s.runner.ChangeTaskFiles(username, "Time corrected: "+title, func(f *dstask.TaskFiles) error { return f.AddCorrection(c) })
		}
		if err != nil {
			applog.Warnf("correcting a time failed: %v", err)
			s.formFailed(w, r, username, part.EditURL(), "The time could not be corrected: "+err.Error())
			return
		}
		message := "Time corrected"
		switch {
		case c.Excluded:
			message = "Time no longer counts"
		case c.Restored:
			message = "Recorded time restored"
		}
		s.setFlash(w, "success", withTitle(message, title))
		s.autoSync(username)
		http.Redirect(w, r, localURL(r, r.PostFormValue("return_to"), "/time"), http.StatusSeeOther)
		return
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	start, end, back := part.Start.Format(inputTime), part.End.Format(inputTime), r.Referer()
	if form := s.drafts.get(username, r.URL.Path, r.URL.Query().Get("draft")); form != nil {
		start, end, back = form.Get("start"), form.Get("end"), form.Get("return_to")
	}
	if back = localURL(r, back, "/time"); strings.HasPrefix(back, "/time/") || strings.HasPrefix(back, "/login") {
		back = "/time"
	}
	data := map[string]any{"Part": part, "Title": title, "Start": start, "End": end, "Back": back,
		"Active": "time", "Flash": s.getFlash(r)}
	data["ShowCmdLog"], data["CmdEntries"], data["MoreURL"], data["CanShowMore"], data["ReturnURL"] = s.footerData(r, username)
	t := s.page(r)
	template.Must(t.New("content").Parse(correctTimePage))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = t.Execute(w, data)
}

// correction returns what the form asks for, or an error for impossible times.
func correction(part timePart, phases []dstask.Phase, form url.Values, now time.Time) (dstask.Correction, error) {
	c := dstask.Correction{Task: part.UUID, Began: part.Phase.Began, Made: now}
	switch form.Get("action") {
	case "restore":
		c.Restored = true
		return c, nil
	case "exclude":
		if part.Running {
			return c, errors.New("the task is still active, please stop it first")
		}
		c.Excluded = true
		return c, nil
	}
	// The form has no seconds: keep the times that were not changed
	parse := func(field string, current time.Time) (time.Time, error) {
		if form.Get(field) == current.Format(inputTime) {
			return current, nil
		}
		return time.ParseInLocation(inputTime, form.Get(field), now.Location())
	}
	start, err := parse("start", part.Start)
	if err != nil {
		return c, errors.New("please enter a valid start")
	}
	c.Start = start
	end := now
	if !part.Running {
		if end, err = parse("end", part.End); err != nil {
			return c, errors.New("please enter a valid end")
		}
		c.End = end
	}
	switch {
	case start.After(now) || end.After(now):
		return c, errors.New("the time must not be in the future")
	case end.Before(start) || end.Equal(start) && !part.Start.Equal(part.End):
		return c, errors.New("the end must be after the start")
	}
	for _, p := range phases {
		if p.UUID != part.UUID || p.Excluded || p.Began.Equal(part.Phase.Began) {
			continue
		}
		if start.Before(p.Until(now)) && p.Start.Before(end) {
			return c, fmt.Errorf("it overlaps with another time of this task, which starts at %s", p.Start.Format("2006-01-02 15:04"))
		}
	}
	return c, nil
}
