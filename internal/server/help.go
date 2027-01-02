package server

import (
	"html/template"
	"net/http"

	"github.com/elpatron68/dstask-ui/internal/auth"
)

// filterExample is a filter that the help page explains. Generic ones make
// sense for everybody and are links to the open tasks.
type filterExample struct {
	Filter, Meaning string
	Generic         bool
}

// filterExamples are checked with dstask by TestDstask_HelpExamples.
var filterExamples = []filterExample{
	{"milk", "tasks with this text in the summary", false},
	{"+work", "tasks with the tag work", false},
	{"-work", "tasks without the tag work", false},
	{"+team:*", "tasks with a tag that starts with team:", false},
	{"-*", "tasks without tags", true},
	{"project:garden", "tasks of the project garden", false},
	{`project:"new house"`, "names with spaces need double quotes", false},
	{"-project:garden", "tasks that do not belong to the project garden", false},
	{"P1", "tasks with this priority", true},
	{"due:overdue", "tasks that are due today or were due earlier", true},
	{"due:this-week", "tasks that are due this week", true},
	{"+work P1 report", "several conditions: all of them must match", false},
}

// dueExamples are values for the field "Due", checked by the same test.
var dueExamples = []string{"today", "tomorrow", "friday", "next-monday", "2030-12-31"}

const helpPage = `<div class="help">
<h2>Help</h2>
<p class="toc"><a href="#tasks">Tasks</a> · <a href="#filter">Filter</a> · <a href="#batch">Several tasks at once</a> · <a href="#context">Context and templates</a> · <a href="#undo">Undo</a> · <a href="#radio">Radio stations</a> · <a href="#sync">Sync</a> · <a href="#sources">Sources</a> · <a href="#phone">Phone</a></p>

<h3 id="tasks">Tasks</h3>
<ul>
  <li><strong>+ New task</strong> creates a task, and <strong>Create and start</strong> also marks it as active. You can also start or open a new task from the message that appears after creating it. Click the summary of a task in a list to open and change it.</li>
  <li><strong>start</strong> marks a task as active, <strong>stop</strong> pauses it, and <strong>done</strong> completes it. The menu <strong>…</strong> next to them adds notes, opens links, and removes the task.</li>
  <li>The priorities reach from <code>P0</code> (critical) to <code>P3</code> (low). New tasks get <code>P2</code>.</li>
  <li>"Due" accepts a date or words, for example {{range $i, $d := .Due}}{{if $i}}, {{end}}<code>{{$d}}</code>{{end}}.</li>
  <li>Notes can contain Markdown. A task with an open checkbox such as <code>- [ ] call Anna</code> in its notes cannot be completed.</li>
  <li>Long lists are divided into pages. Select below the list how many <strong>tasks per page</strong> this browser shows.</li>
  <li><a href="/unorganised?html=1">Unorganised</a> shows tasks without tags and project.</li>
</ul>

<h3 id="filter">Filter</h3>
<p>Type into the field above a list. The matches appear while you type. On a phone, <strong>Filters</strong> shows the menus for tags, priorities and due dates.</p>
<table border="1" cellpadding="4" cellspacing="0">
  <thead><tr><th>Filter</th><th>Shows</th></tr></thead>
  <tbody>{{range .Filters}}
    <tr><td>{{if .Generic}}<a href="{{listURL .Filter}}" title="Show these tasks"><code>{{.Filter}}</code></a>{{else}}<code>{{.Filter}}</code>{{end}}</td><td>{{.Meaning}}</td></tr>{{end}}
  </tbody>
</table>
<p>"Tag" shows the tasks with one tag. To combine tags, add more of them to the field, for example <code>+work -waiting</code>.</p>
<p>If you select several priorities, tasks with any of them are shown. Click a tag or project in a list to add it to the filter.</p>

<h3 id="batch">Several tasks at once</h3>
<ol>
  <li>Filter the list and select the tasks. The checkbox in the table header selects all tasks of the page.</li>
  <li>Select a "Batch action" below the list. <strong>edit…</strong> changes tags, project, priority and due date.</li>
  <li>Click "Apply". Empty fields change nothing, and <code>none</code> removes project or due date.</li>
</ol>

<h3 id="context">Context and templates</h3>
<ul>
  <li>A <a href="/context">context</a> such as <code>+work</code> is a filter that stays active: the lists only show matching tasks, and new tasks get its tags and project. It is shown above the lists until you clear it.</li>
  <li><a href="/templates">Templates</a> are patterns for tasks that you need repeatedly.</li>
</ul>

<h3 id="time">Time</h3>
<p>dstask records when you start, stop and complete a task. From this, <a href="/time">Time</a> calculates how long your tasks were active, also for the past, with sums for tasks, projects and days. Lists and the second screen show how long a task has been active, and the page of a task shows all its times. Breaks without "stop" count as well, and tasks completed without "start" have no time.</p>
<p>If you forgot to stop a task, click "correct" next to the time. You can change start and end, or exclude the time. Unusually long times are marked; save them without a change to confirm them. Corrections are synced with your tasks, and "Undo" takes them back.</p>

<h3 id="undo">Undo</h3>
<p>The button "Undo" takes back the last change. The <a href="/history">history</a> shows the latest changes and can undo several at once. An undo can be undone as well.</p>

<h3 id="radio">Radio stations</h3>
<p>A task can have a radio station that starts and stops with it. Open "Music (radio station)" when you create or change a task, and search for a station or select a previous one. The 🎵 in a list plays the station of a task.</p>

<h3 id="logout">Log out</h3>
<p>Your browser stays logged in for 30 days. "More" → "Log out" ends this and stops the radio. Other browsers and devices stay logged in.</p>

<h3 id="sync">Sync</h3>
<p>With a Git remote, your tasks and stations are the same on several computers. Set it up on the <a href="/">home page</a>. After that, the app syncs after every change, unless this is switched off in the configuration. The button "Sync" there does it immediately.</p>

<h3 id="sources">Sources</h3>
<ul>
  <li><a href="/sources">Sources</a> import issues from GitHub, GitLab, Gitea, Forgejo and Codeberg, and tasks from Google Tasks and CalDAV. You see a preview before anything is imported.</li>
  <li><strong>If you complete an imported task, its issue is closed about 30 seconds later, for everybody who can see it.</strong> Until then you can undo it. You can switch this off for each source.</li>
  <li>If you remove an imported task, the issue stays as it is.</li>
</ul>

<h3 id="phone">Phone</h3>
<p><a href="/connect">Connect phone</a> shows a QR code for the second screen: active and next tasks with large buttons. The phone must be able to reach this computer; the page tells you if something is missing.</p>

<p>The <a href="https://github.com/elpatron68/dstask-ui#readme" target="_blank" rel="noopener noreferrer">documentation on GitHub</a> also describes installation, configuration and troubleshooting.</p>
</div>`

func (s *Server) handleHelp(w http.ResponseWriter, r *http.Request) {
	username, _ := auth.UsernameFromRequest(r)
	t := s.page(r)
	template.Must(t.New("content").Funcs(template.FuncMap{"listURL": listURL}).Parse(helpPage))
	show, entries, moreURL, canMore, ret := s.footerData(r, username)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = t.Execute(w, map[string]any{"Filters": filterExamples, "Due": dueExamples, "Active": activeFromPath(r.URL.Path), "Flash": s.getFlash(r),
		"ShowCmdLog": show, "CmdEntries": entries, "MoreURL": moreURL, "CanShowMore": canMore, "ReturnURL": ret})
}
