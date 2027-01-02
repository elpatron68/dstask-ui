package server

import (
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/elpatron68/dstask-ui/internal/auth"
	"github.com/elpatron68/dstask-ui/internal/music"
)

var idLineRe = regexp.MustCompile(`^\s*(\d+)\b`)

// renderListHTML rendert eine HTML-Tabelle: Spalten ID, Text, Aktionen.
func (s *Server) renderListHTML(w http.ResponseWriter, r *http.Request, title string, raw string) {
	t := s.page(r)
	_, _ = t.New("content").Parse(`
<h2>{{.Title}}</h2>
{{if .Ok}}<div style="background:var(--green);border:1px solid var(--greenline);color:var(--greenfg);padding:8px;margin-bottom:8px;">Action successful</div>{{end}}
<form method="get" style="margin-bottom:8px">
  <input type="hidden" name="html" value="1"/>
  <input name="q" value="{{.Q}}" placeholder="Filter: +tag project:foo text" style="width:60%" />
  <button type="submit">Filter</button>
</form>
<table border="1" cellpadding="4" cellspacing="0">
  <thead><tr>
    <th style="width:28px;"></th>
    <th style="width:64px;"><a href="{{.Sort.ID}}">ID</a></th>
    <th style="width:90px;"><a href="{{.Sort.Status}}">Status</a></th>
    <th><a href="{{.Sort.Text}}">Text</a></th>
    <th style="width:220px;">Actions</th>
  </tr></thead>
  <tbody>
  {{range .Rows}}
    {{if .IsTask}}
      <tr>
        <td></td>
        <td>{{.ID}}</td>
        <td>{{.Status}}</td>
        <td><pre style="margin:0;white-space:pre-wrap;">{{.Text}}</pre></td>
        <td>
          <form method="post" action="/tasks/{{.ID}}/start" style="display:inline"><button type="submit">start</button></form>
           · <form method="post" action="/tasks/{{.ID}}/done" style="display:inline"><button type="submit">done</button></form>
           · <form method="post" action="/tasks/{{.ID}}/stop" style="display:inline"><button type="submit">stop</button></form>
           · <form method="post" action="/tasks/{{.ID}}/remove" style="display:inline"><button type="submit">remove</button></form>
        </td>
      </tr>
    {{else}}
      <tr><td colspan="5"><pre style="margin:0;white-space:pre-wrap;">{{.Text}}</pre></td></tr>
    {{end}}
  {{end}}
  </tbody>
</table>
`)

	type row struct {
		IsTask bool
		ID     string
		Status string
		Text   string
	}
	rows := make([]row, 0, 64)
	taskCount := 0
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		l := strings.TrimRight(line, "\n")
		if l == "" {
			continue
		}
		if idxs := idLineRe.FindStringSubmatchIndex(l); len(idxs) == 4 {
			id := l[idxs[2]:idxs[3]]
			after := l[idxs[3]:]
			text := strings.TrimSpace(after)
			rows = append(rows, row{IsTask: true, ID: id, Status: "", Text: text})
			taskCount++
		} else {
			rows = append(rows, row{IsTask: false, Text: l})
		}
	}

	// Falls keine Task-Zeilen erkannt wurden, als Plaintext ausgeben
	if taskCount == 0 {
		_, _ = t.New("content").Parse(`
<h2>{{.Title}}</h2>
<pre style="white-space: pre-wrap;">{{.Body}}</pre>
`)
		_ = t.Execute(w, map[string]any{
			"Title": title,
			"Body":  raw,
		})
		return
	}

	// sort rows (id/status/text)
	sortKey := r.URL.Query().Get("sort")
	sortDir := r.URL.Query().Get("dir")
	sort.SliceStable(rows, func(i, j int) bool {
		less := false
		switch sortKey {
		case "id":
			less = rows[i].ID < rows[j].ID
		case "status":
			less = strings.ToLower(rows[i].Status) < strings.ToLower(rows[j].Status)
		case "text":
			less = strings.ToLower(rows[i].Text) < strings.ToLower(rows[j].Text)
		default:
			return rows[i].ID < rows[j].ID
		}
		if strings.ToLower(sortDir) == "desc" {
			return !less
		}
		return less
	})
	mk := func(col string) string {
		q := r.URL.Query()
		dir := q.Get("dir")
		if q.Get("sort") == col {
			if strings.ToLower(dir) == "asc" {
				dir = "desc"
			} else {
				dir = "asc"
			}
		} else {
			dir = "asc"
		}
		q.Set("sort", col)
		q.Set("dir", dir)
		q.Set("html", "1")
		return r.URL.Path + "?" + q.Encode()
	}
	uname, _ := auth.UsernameFromRequest(r)
	show, entries, moreURL, canMore, ret := s.footerData(r, uname)
	_ = t.Execute(w, map[string]any{
		"Title":       title,
		"Rows":        rows,
		"Q":           r.URL.Query().Get("q"),
		"Ok":          r.URL.Query().Get("ok") != "",
		"Active":      activeFromPath(r.URL.Path),
		"Flash":       s.getFlash(r),
		"ShowCmdLog":  show,
		"CmdEntries":  entries,
		"MoreURL":     moreURL,
		"CanShowMore": canMore,
		"ReturnURL":   ret,
		"Sort":        map[string]string{"ID": mk("id"), "Status": mk("status"), "Text": mk("text")},
	})
}

const defaultPageSize, maxPageSize = 50, 500

// pageSize returns the number of tasks per page: from the address, otherwise
// as selected in this browser (see setPageSize in the page).
func pageSize(r *http.Request) int {
	values := []string{r.URL.Query().Get("per_page")}
	if c, err := r.Cookie("per_page"); err == nil {
		values = append(values, c.Value)
	}
	for _, v := range values {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= maxPageSize {
			return n
		}
	}
	return defaultPageSize
}

// pageSizeOptions returns the sizes to select, including the current one.
func pageSizeOptions(current int) []filterOption {
	sizes := []int{25, defaultPageSize, 100, 200, maxPageSize}
	if !slices.Contains(sizes, current) {
		sizes = append(sizes, current)
		slices.Sort(sizes)
	}
	var options []filterOption
	for _, n := range sizes {
		options = append(options, filterOption{Name: strconv.Itoa(n), Selected: n == current})
	}
	return options
}

// renderExportTable rendert Tasks aus `dstask export` als Tabelle.
// `rows` erwartet bereits gefilterte/aufbereitete Zeilen.
func (s *Server) renderExportTable(w http.ResponseWriter, r *http.Request, title string, rows []map[string]string, filterError string) {
	t := s.page(r)
	// load per-user music map to flag tasks with stream linkage (used later when building rows)
	username, _ := auth.UsernameFromRequest(r)
	stations := map[string]music.TaskMusic{}
	if m, err := s.loadMusic(username); err == nil {
		stations = m.Tasks
	}
	// sorting
	sortKey := r.URL.Query().Get("sort")
	sortDir := r.URL.Query().Get("dir")
	SortRowsMaps(rows, sortKey, sortDir)
	mk := func(col string) string {
		q := r.URL.Query()
		dir := q.Get("dir")
		if q.Get("sort") == col {
			if strings.ToLower(dir) == "asc" {
				dir = "desc"
			} else {
				dir = "asc"
			}
		} else {
			dir = "asc"
		}
		q.Set("sort", col)
		q.Set("dir", dir)
		q.Set("html", "1")
		return r.URL.Path + "?" + q.Encode()
	}
	_, _ = t.New("content").Parse(`
<h2>{{.Title}}</h2>
{{if .Context}}<div class="context">Context <strong>{{.Context}}</strong> is active, other tasks are hidden. <a href="/context">Change</a>
  <form method="post" action="/context"><button type="submit" name="clear" value="1">Clear</button></form></div>{{end}}
<form method="get" id="filterForm"{{if .FiltersOpen}} class="open"{{end}} style="margin-bottom:8px">
  <input type="hidden" name="html" value="1"/>
  {{with .SortKey}}<input type="hidden" name="sort" value="{{.}}"/>{{end}}
  {{with .SortDir}}<input type="hidden" name="dir" value="{{.}}"/>{{end}}
  <input name="q" value="{{.Q}}" autocomplete="off" aria-label="Filter" placeholder="+tag -tag +team:* project:foo text" title="+tag, -tag, +prefix* (tags starting with prefix), +* (any tag), -* (no tag), project:name, project:&quot;two words&quot;, -project:name, text" style="width:40%" />
  <button type="button" class="phone" aria-expanded="{{.FiltersOpen}}" onclick="this.setAttribute('aria-expanded', this.form.classList.toggle('open'))">Filters</button>
  <span class="filters">
  {{if .Tags}}<label style="margin-left:8px;">Tag:
    <select name="tag" style="margin-left:4px;max-width:200px;">
      <option value="">(all)</option>
      {{range .Tags}}<option value="{{.Name}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}
    </select>
  </label>{{end}}
  <span style="margin-left:8px;">Priority:
    {{range .Priorities}}<label style="margin-left:4px;"><input type="checkbox" name="priority" value="{{.Name}}" {{if .Selected}}checked{{end}}/>{{.Name}}</label>{{end}}
  </span>
  <label style="margin-left:8px;">Due:
    <select name="dueFilterType" id="dueFilterType" style="margin-left:4px;">
      <option value="">(all)</option>
      {{range .DueFilters}}<option value="{{.Name}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}
    </select>
  </label>
  <input name="dueFilterDate" id="dueFilterDate" value="{{.DueFilterDate}}" placeholder="friday / 2025-12-31" aria-label="Due date" style="width:150px; margin-left:4px;" />
  <input name="dueFilterTo" id="dueFilterTo" value="{{.DueFilterTo}}" placeholder="to: 2025-12-31" aria-label="Due date until" style="width:150px; margin-left:4px;" />
  {{if .Sources}}<label style="margin-left:8px;">Source:
    <select name="source" style="margin-left:4px;">
      <option value="">(all)</option>
      {{range .Sources}}<option value="{{.Name}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}
    </select>
  </label>{{end}}
  <button type="submit" style="margin-left:8px;">Filter</button>
  <a href="?html=1" style="margin-left:8px;">Reset</a>
  <a href="/help#filter" style="margin-left:8px;" title="How to filter">Help</a>
  </span>
</form>
<script>
// Show only the date fields that the selected due filter uses
(function(){
  var type = document.getElementById('dueFilterType');
  function update(){
    var from = ['before','after','on','between'].indexOf(type.value) >= 0;
    var to = type.value === 'between';
    [['dueFilterDate', from], ['dueFilterTo', to]].forEach(function(f){
      var el = document.getElementById(f[0]);
      el.style.display = f[1] ? '' : 'none';
      el.disabled = !f[1];
    });
  }
  type.addEventListener('change', update);
  update();
})();
// Show the matches while typing. Only #results is replaced, so that the field keeps the focus
(function(){
  var form = document.getElementById('filterForm');
  var timer, request;
  function stop(){ clearTimeout(timer); if(request) request.abort(); }
  function show(results){
    var old = document.getElementById('results');
    var checked = Array.from(old.querySelectorAll('input[name="ids"]:checked')).map(function(c){ return c.value; });
    var batch = old.querySelector('#batchForm');
    old.replaceWith(results);
    // Keep what has been entered for the batch action
    if(batch) batch.querySelectorAll('select, input:not([type="hidden"])').forEach(function(f){
      var field = results.querySelector('#batchForm [name="' + f.name + '"]');
      if(field) field.value = f.value;
    });
    batchFields();
    results.querySelectorAll('input[name="ids"]').forEach(function(c){ c.checked = checked.indexOf(c.value) >= 0; });
  }
  function load(){
    if(!form.isConnected) return;
    var params = new URLSearchParams();
    new FormData(form).forEach(function(v, k){ if(v.trim()) params.append(k, v); });
    var url = location.pathname + '?' + params;
    var own = request = new AbortController();
    fetch(url, {headers: {'X-Live-Filter': '1'}, credentials: 'same-origin', cache: 'no-store', signal: own.signal})
      .then(function(r){ return r.text().then(function(text){
        var results = new DOMParser().parseFromString(text, 'text/html').getElementById('results');
        if(!results) throw new Error(r.status);
        function apply(){
          if(own.signal.aborted || !form.isConnected) return;
          history.replaceState(null, '', url);
          show(document.adoptNode(results));
        }
        // An operator may just not be complete yet: wait before showing the error
        if(r.ok) apply(); else timer = setTimeout(apply, 1000);
      }); })
      .catch(function(){
        if(own.signal.aborted || !form.isConnected) return;
        var box = document.createElement('div');
        box.id = 'results';
        box.setAttribute('role', 'alert');
        box.textContent = 'The list could not be updated. Press Enter to try again.';
        show(box);
      });
  }
  form.addEventListener('input', function(){ stop(); timer = setTimeout(load, 250); });
  form.addEventListener('submit', stop);
})();
// This browser remembers the size. The form reloads the list with its filter, from the first page
function setPageSize(size){
  document.cookie = 'per_page=' + size + '; Max-Age=31536000; path=/; SameSite=Lax';
  document.getElementById('filterForm').requestSubmit();
}
function askNote(form, label){
  var n = prompt(label);
  if (n === null) { return false; }
  form.note.value = n;
  return true;
}
function selectAll(checked){
  document.querySelectorAll('input[name="ids"]').forEach(function(c){ c.checked = checked; });
}
// Show only the fields that the selected batch action uses
function batchFields(){
  var form = document.getElementById('batchForm');
  if (!form) { return; }
  form.querySelectorAll('[data-actions]').forEach(function(e){
    var used = e.dataset.actions.split(' ').indexOf(form.elements.action.value) >= 0;
    e.hidden = !used;
    e.querySelectorAll('input, select').forEach(function(f){ f.disabled = !used; });
  });
}
</script>
{{if not .Resolved}}<datalist id="batchTags">{{range .BatchTags}}<option value="{{.}}">{{end}}</datalist>
<datalist id="batchProjects">{{range .BatchProjects}}<option value="{{.}}">{{end}}</datalist>{{end}}
{{template "results" .}}
<script>batchFields();</script>
{{define "results"}}<div id="results">
{{if .FilterError}}<div role="alert" style="background:var(--red);border:1px solid var(--redline);color:var(--redfg);padding:8px;margin-bottom:8px;">{{.FilterError}}</div>
{{else if not .Rows}}<p>No matching tasks.</p>{{end}}
<table border="1" cellpadding="4" cellspacing="0" class="tasks">
  <thead><tr>
    {{if not .Resolved}}<th style="width:28px;" class="sel"><input type="checkbox" aria-label="Select all tasks on this page" title="Select all tasks on this page" onclick="selectAll(this.checked)"/></th>
    <th style="width:48px;" class="wide"><a href="{{.Sort.ID}}">ID</a></th>{{end}}
    <th style="width:80px;" class="wide"><a href="{{.Sort.Status}}">Status</a></th>
    <th><a href="{{.Sort.Summary}}">Summary</a></th>
    <th class="wide"><a href="{{.Sort.Project}}">Project</a></th>
    <th style="width:64px;"><a href="{{.Sort.Priority}}">Priority</a></th>
    <th style="width:90px;"><a href="{{.Sort.Due}}">Due</a></th>
    <th style="width:220px;" class="wide"><a href="{{.Sort.Tags}}">Tags</a></th>
    {{if .Resolved}}<th style="width:140px;"><a href="{{.Sort.Resolved}}">Resolved</a></th>{{end}}
    <th style="width:56px;" class="wide"><a href="{{.Sort.Age}}">Age</a></th>
    {{if not .Resolved}}<th class="act">Actions</th>{{end}}
  </tr></thead>
  <tbody>
  {{range .Rows}}
    <tr>
      {{if not $.Resolved}}<td class="sel"><input type="checkbox" name="ids" value="{{.id}}" form="batchForm" aria-label="Select task {{.id}}"/></td>
      <td class="wide">{{.id}}</td>{{end}}
      <td class="wide st-{{.status}}"><span class="badge status {{.status}}">{{.status}}</span></td>
      <td class="sum" style="white-space:pre-wrap;overflow-wrap:anywhere;">{{summaryHTML .id .summary}}{{with .time}} <span class="running{{if .Long}} long{{end}}" title="{{if .Long}}Unusually long: did you forget to stop the task? {{end}}Active since {{.Since.Format "2006-01-02 15:04"}}, {{duration .Total}} in total">active for {{duration .Running}}</span>{{end}}{{with .station}} <button type="button" class="play-station" title="Play {{.Name}}" data-id="{{.ID}}" data-name="{{.Name}}" data-url="{{.URL}}" data-vol="{{.Volume}}" data-muted="{{.Muted}}">🎵</button>{{end}}{{if .hasNotes}} <span class="hovercard" style="white-space:normal;"><span class="label" title="Show notes">📝</span>
          <div class="card"><div class="notes-content">{{renderMarkdown .notes}}</div></div>
        </span>{{end}}</td>
      <td class="wide info">{{with .project}}<a class="filter" href="{{call $.FilterURL (projectOp .)}}" title="Filter by this project">{{.}}</a>{{end}}</td>
      <td><span class="badge prio {{.priority}}">{{.priority}}</span></td>
      <td class="due {{if .overdue}}overdue{{end}}">{{.due}}</td>
      <td class="wide info">{{if .tags}}{{range (split .tags ", ")}}<a class="pill" href="{{call $.FilterURL (print "+" .)}}" title="Filter by this tag">{{.}}</a>{{end}}{{end}}</td>
      {{if $.Resolved}}<td>{{.resolved}}</td>{{end}}
      <td class="wide" title="Created {{.created}}">{{with .age}}{{.}} d{{end}}</td>
      {{if not $.Resolved}}<td class="act"><div class="actions">
        {{if .canStop}}<form method="post" action="/tasks/{{.id}}/stop"><button type="submit" title="Pause the task">stop</button></form>
        {{else}}<form method="post" action="/tasks/{{.id}}/start"><button type="submit" {{if not .canStart}}disabled{{end}} title="Mark task as active">start</button></form>{{end}}
        <form method="post" action="/tasks/{{.id}}/done"><button type="submit" {{if not .canDone}}disabled{{end}} title="Mark task as completed">done</button></form>
        <details class="menu"><summary title="More actions" aria-label="More actions">…</summary><div class="items">
          <a href="/tasks/{{.id}}/edit">edit</a>
          {{if .canDone}}<form method="post" action="/tasks/{{.id}}/done" onsubmit="return askNote(this, 'Closing note:');"><input type="hidden" name="note"/><button type="submit">done + note</button></form>{{end}}
          <form method="post" action="/tasks/{{.id}}/note" onsubmit="return askNote(this, 'Note:');"><input type="hidden" name="note"/><button type="submit">add note</button></form>
          {{if .hasURLs}}<a href="/tasks/{{.id}}/open">open links</a>{{end}}
          <form method="post" action="/tasks/{{.id}}/remove" onsubmit="return confirm('Are you sure you want to delete this task?');"><input type="hidden" name="csrf_token" value="{{$.CSRFToken}}"/><button type="submit" class="danger">remove</button></form>
        </div></details>
      </div></td>{{end}}
    </tr>
  {{end}}
  </tbody>
</table>
{{if not .Resolved}}<form id="batchForm" method="post" action="/tasks/batch" style="margin-top:8px;" onsubmit="var action = this.action.value; if ((action === 'remove' || action === 'done') && !confirm('Are you sure you want to ' + action + ' the selected tasks?')) { return false; }">
  <input type="hidden" name="csrf_token" value="{{.CSRFToken}}"/>
  <label>Batch action:
    <select name="action" id="batchActionSelect" onchange="batchFields()">
      <option value="start">start</option>
      <option value="stop">stop</option>
      <option value="done">done</option>
      <option value="remove">remove</option>
      <option value="note">note</option>
      <option value="edit">edit…</option>
    </select>
  </label>
  <label data-actions="note done" style="margin-left:8px;">Note: <input name="note" placeholder="for 'note', optional for 'done'"/></label>
  <span data-actions="edit" class="batch-edit">
    <label>Add tags: <input name="addTags" list="batchTags" placeholder="work, urgent" autocomplete="off"/></label>
    <label>Remove tags: <input name="removeTags" list="batchTags" autocomplete="off"/></label>
    <label>Project: <input name="project" list="batchProjects" placeholder="name / none" autocomplete="off"/></label>
    <label>Priority: <select name="priority"><option value="">(unchanged)</option>{{range .Priorities}}<option>{{.Name}}</option>{{end}}</select></label>
    <label>Due: <input name="due" placeholder="friday / 2027-01-31 / none" autocomplete="off"/></label>
    <small>Empty fields change nothing.</small>
  </span>
  <button type="submit" style="margin-left:8px;">Apply</button>
</form>{{end}}
{{if .Pagination}}
<div class="pages" style="margin-top:12px;padding:8px;border-top:1px solid var(--border);">
  <span>Showing {{.Pagination.CurrentPage}} of {{.Pagination.TotalPages}} pages ({{.Pagination.TotalRows}} total tasks)</span>
  <label style="margin-left:8px;">Tasks per page:
    <select id="pageSize" onchange="setPageSize(this.value)">{{range .PageSizes}}<option {{if .Selected}}selected{{end}}>{{.Name}}</option>{{end}}</select>
  </label>
  {{if .Pagination.HasPrev}}
    <a href="{{.Pagination.FirstURL}}" style="margin-left:8px;">« First</a>
    <a href="{{.Pagination.PrevURL}}" style="margin-left:4px;">‹ Prev</a>
  {{end}}
  {{if .Pagination.HasNext}}
    <a href="{{.Pagination.NextURL}}" style="margin-left:8px;">Next ›</a>
    <a href="{{.Pagination.LastURL}}" style="margin-left:4px;">Last »</a>
  {{end}}
</div>
{{end}}
</div>{{end}}
`)
	q := r.URL.Query()
	// Pagination
	page := 1
	perPage := pageSize(r)
	if p := q.Get("page"); p != "" {
		if pp, err := strconv.Atoi(p); err == nil && pp > 0 {
			page = pp
		}
	}
	totalRows := len(rows)
	totalPages := (totalRows + perPage - 1) / perPage
	if totalPages == 0 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
	}
	start := (page - 1) * perPage
	end := start + perPage
	if end > totalRows {
		end = totalRows
	}
	// Build enriched rows only for the sorted & paginated slice
	sortedPaginated := rows[start:end]
	rowsAny := make([]map[string]any, 0, len(sortedPaginated))
	var times map[string]*taskTime
	if slices.ContainsFunc(sortedPaginated, func(row map[string]string) bool { return row["status"] == "active" }) {
		times = s.taskTimes(username)
	}
	for _, m := range sortedPaginated {
		status := strings.ToLower(m["status"])
		canStart := status == "pending" || status == "paused"
		canStop := status == "active"
		canDone := status != "resolved" && status != "done"
		mm := map[string]any{}
		for k, v := range m {
			mm[k] = v
		}
		if cs, ok := m["created"]; ok {
			mm["created"] = formatDateShort(cs)
		}
		if rs, ok := m["resolved"]; ok {
			mm["resolved"] = formatDateShort(rs)
		}
		if ds, ok := m["due"]; ok {
			mm["due"] = formatDue(ds)
		}
		if t := times[m["uuid"]]; canStop && t != nil && !t.Since.IsZero() {
			mm["time"] = t
		}
		mm["canStart"] = canStart
		mm["canStop"] = canStop
		mm["canDone"] = canDone
		// Check for URLs in summary
		summary := m["summary"]
		mm["hasURLs"] = len(extractURLs(summary)) > 0
		// Check for notes
		notes := m["notes"]
		mm["hasNotes"] = notes != "" && strings.TrimSpace(notes) != ""
		if due, ok := m["due"]; ok {
			mm["overdue"] = isOverdue(due)
		}
		if uuid := m["uuid"]; uuid != "" {
			if t, ok := stations[uuid]; ok && t.URL != "" {
				mm["station"] = map[string]any{"ID": uuid, "Name": t.Name, "URL": t.URL, "Volume": stationVolume(t), "Muted": t.Muted}
			}
		}
		rowsAny = append(rowsAny, mm)
	}

	// Build pagination links
	buildPageURL := func(p int) string {
		qc := r.URL.Query()
		qc.Set("page", strconv.Itoa(p))
		return r.URL.Path + "?" + qc.Encode()
	}
	pagination := map[string]any{
		"CurrentPage": page,
		"TotalPages":  totalPages,
		"TotalRows":   totalRows,
		"PerPage":     perPage,
		"HasPrev":     page > 1,
		"HasNext":     page < totalPages,
		"PrevURL":     "",
		"NextURL":     "",
		"FirstURL":    "",
		"LastURL":     "",
	}
	if page > 1 {
		pagination["PrevURL"] = buildPageURL(page - 1)
		pagination["FirstURL"] = buildPageURL(1)
	}
	if page < totalPages {
		pagination["NextURL"] = buildPageURL(page + 1)
		pagination["LastURL"] = buildPageURL(totalPages)
	}

	var dueFilters, priorityOptions, sources []filterOption
	for _, o := range [][2]string{
		{"overdue", "overdue (incl. today)"}, {"this-week", "this week"}, {"next-week", "next week"},
		{"this-month", "this month"}, {"next-month", "next month"}, {"none", "no due date"}, {"any", "any due date"},
		{"on", "on"}, {"before", "until (inclusive)"}, {"after", "from (inclusive)"}, {"between", "between"},
	} {
		dueFilters = append(dueFilters, filterOption{o[0], o[1], q.Get("dueFilterType") == o[0]})
	}
	for _, p := range priorities {
		priorityOptions = append(priorityOptions, filterOption{p, p, slices.Contains(q["priority"], p)})
	}
	if names := s.sourceNames(username); len(names) > 0 {
		for _, o := range append(names, [2]string{ownTasks, "not imported"}) {
			sources = append(sources, filterOption{o[0], o[1], q.Get("source") == o[0]})
		}
	}
	csrfToken := s.ensureCSRFToken(w, r)
	data := map[string]any{"Title": title, "Rows": rowsAny, "Q": q.Get("q"), "Active": activeFromPath(r.URL.Path),
		"FiltersOpen": len(q["priority"]) > 0 || q.Get("tag") != "" || q.Get("dueFilterType") != "" || q.Get("source") != "",
		"Sources": sources, "SortKey": sortKey, "SortDir": sortDir,
		"DueFilters": dueFilters, "DueFilterDate": q.Get("dueFilterDate"), "DueFilterTo": q.Get("dueFilterTo"),
		"Priorities": priorityOptions, "FilterError": filterError, "Resolved": r.URL.Path == "/resolved",
		"FilterURL":  func(operator string) string { return filterURL(r, operator) },
		"CSRFToken":  csrfToken,
		"Pagination": pagination,
		"PageSizes":  pageSizeOptions(perPage),
		"Sort": map[string]string{
			"ID": mk("id"), "Status": mk("status"), "Summary": mk("summary"), "Project": mk("project"), "Priority": mk("priority"), "Due": mk("due"), "Tags": mk("tags"),
			"Created": mk("created"), "Resolved": mk("resolved"), "Age": mk("age"),
		},
	}
	if isLiveFilter(r) {
		// Not from the cache when the user returns to this URL: it is only a part of the page.
		// Messages that are shown once stay for the next page.
		w.Header().Set("Cache-Control", "no-store")
		_ = t.ExecuteTemplate(w, "results", data)
		return
	}
	var tags []string
	if r.URL.Path == "/resolved" {
		tags = s.resolvedTags(username, q, rows)
	} else if tasks, err := s.openTasks(username); err == nil {
		var projects []string
		for _, t := range tasks {
			tags, projects = append(tags, taskTags(t)...), append(projects, str(firstOf(t, "project", "Project")))
		}
		slices.Sort(tags)
		slices.Sort(projects)
		projects = slices.DeleteFunc(slices.Compact(projects), func(p string) bool { return p == "" })
		tags = slices.Compact(tags)
		data["BatchTags"], data["BatchProjects"] = tags, projects
	}
	if r.URL.Path != "/unorganised" { // shows only tasks without tags
		data["Tags"] = tagOptions(tags, q.Get("tag"))
	}
	data["ShowCmdLog"], data["CmdEntries"], data["MoreURL"], data["CanShowMore"], data["ReturnURL"] = s.footerData(r, username)
	data["Flash"], data["Context"] = s.getFlash(r), s.activeContext(r, username)
	_ = t.Execute(w, data)
}

// renderProjectsTable rendert eine Tabelle für Projekte
func (s *Server) renderProjectsTable(w http.ResponseWriter, r *http.Request, title string, rows []map[string]string) {
	t := s.page(r)
	SortRowsMaps(rows, r.URL.Query().Get("sort"), r.URL.Query().Get("dir"))
	mk := func(col string) string {
		q := r.URL.Query()
		dir := q.Get("dir")
		if q.Get("sort") == col {
			if strings.ToLower(dir) == "asc" {
				dir = "desc"
			} else {
				dir = "asc"
			}
		} else {
			dir = "asc"
		}
		q.Set("sort", col)
		q.Set("dir", dir)
		return r.URL.Path + "?" + q.Encode()
	}
	_, _ = t.New("content").Parse(`
<h2>{{.Title}}</h2>
<table border="1" cellpadding="4" cellspacing="0">
  <thead><tr>
    <th><a href="{{.Sort.Name}}">Project</a></th>
    <th style="width:100px;"><a href="{{.Sort.Open}}">Open</a></th>
    <th style="width:120px;"><a href="{{.Sort.Resolved}}">Resolved</a></th>
    <th style="width:90px;"><a href="{{.Sort.Active}}">Active</a></th>
    <th style="width:80px;"><a href="{{.Sort.Priority}}">Priority</a></th>
  </tr></thead>
  <tbody>
  {{range .Rows}}
    <tr>
      <td><a class="filter" href="{{listURL (projectOp (index . "name"))}}" title="Show open tasks of this project">{{index . "name"}}</a></td>
      <td>{{index . "taskCount"}}</td>
      <td>{{index . "resolvedCount"}}</td>
      <td>{{index . "active"}}</td>
      <td>{{index . "priority"}}</td>
    </tr>
  {{end}}
  </tbody>
</table>
`)
	uname, _ := auth.UsernameFromRequest(r)
	show, entries, moreURL, canMore, ret := s.footerData(r, uname)
	_ = t.Execute(w, map[string]any{"Title": title, "Rows": rows, "Active": activeFromPath(r.URL.Path),
		"ShowCmdLog": show, "CmdEntries": entries, "MoreURL": moreURL, "CanShowMore": canMore, "ReturnURL": ret,
		"Sort": map[string]string{"Name": mk("name"), "Open": mk("taskCount"), "Resolved": mk("resolvedCount"), "Active": mk("active"), "Priority": mk("priority")},
	})
}

// (entfernt) escapeExceptBasic war ungenutzt
