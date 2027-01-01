package server

import (
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/elpatron68/dstask-ui/internal/auth"
	applog "github.com/elpatron68/dstask-ui/internal/log"
)

// nowNextTasks is the number of waiting tasks on the second screen.
const nowNextTasks = 8

// nowTemplate is the page for a second screen, such as a phone next to the
// computer. It replaces #now regularly. Tasks are addressed by UUID, because
// their numbers may have changed since the page was loaded.
var nowTemplate = template.Must(template.New("now").Funcs(template.FuncMap{"renderMarkdown": renderMarkdown, "duration": formatDuration}).Parse(touchHead + `h2{font-size:15px;color:var(--muted);text-transform:uppercase;letter-spacing:.05em;margin:20px 0 8px}
form{margin:0}
.active{border:1px solid var(--greenline);border-left-width:6px;border-radius:12px;padding:16px;margin-bottom:12px}
.active .summary{font-size:28px;font-weight:600;line-height:1.25;overflow-wrap:anywhere}
.meta{color:var(--muted);font-size:15px;margin-top:4px;overflow-wrap:anywhere}
.due{white-space:nowrap}
.overdue{color:var(--redfg);font-weight:600}
.notes{margin-top:12px;max-height:40vh;overflow:auto;overflow-wrap:anywhere}
.buttons{display:flex;gap:12px;margin-top:16px}
.buttons form{flex:1}
.buttons button{width:100%}
.task{display:flex;gap:12px;align-items:center;padding:10px 0;border-bottom:1px solid var(--border)}
.task div{flex:1;min-width:0;overflow-wrap:anywhere}
.foot{display:flex;gap:16px;align-items:center;margin-top:24px;font-size:15px}
</style></head><body>
{{with .Flash}}<div class="flash {{.Type}}" role="status">{{.Message}}</div>{{end}}
<div class="flash warning" id="offline" hidden>No connection to the app. Trying again…</div>
<main id="now">
{{define "meta"}}<div class="meta">{{.priority}}{{with .project}} · {{.}}{{end}}{{with .tags}} · {{.}}{{end}}{{with .due}} · <span class="due{{if $.overdue}} overdue{{end}}">due {{.}}</span>{{end}}</div>{{end}}
{{range .Active}}<section class="active">
  <div class="summary">{{.summary}}</div>
  {{template "meta" .}}
  {{with .time}}<div class="meta{{if .Long}} overdue{{end}}">active for {{duration .Running}}{{if gt (len .Phases) 1}} · {{duration .Total}} in total{{end}}</div>{{end}}
  {{with .notes}}<div class="notes">{{renderMarkdown .}}</div>{{end}}
  <div class="buttons">
    <form method="post" action="/now"><input type="hidden" name="uuid" value="{{.uuid}}"><button name="action" value="stop">Stop</button></form>
    <form method="post" action="/now"><input type="hidden" name="uuid" value="{{.uuid}}"><button name="action" value="done" class="main">Done</button></form>
  </div>
</section>{{else}}<p>No active task.</p>{{end}}
<h2>Next{{with .Context}} · context {{.}}{{end}}</h2>
{{range .Next}}<div class="task"><div>{{.summary}}{{template "meta" .}}</div>
  <form method="post" action="/now"><input type="hidden" name="uuid" value="{{.uuid}}"><button name="action" value="start">Start</button></form></div>
{{else}}<p>No waiting tasks.</p>{{end}}
</main>
<div class="foot"><a href="/open?html=1">All tasks</a><form method="post" action="/undo"><button>Undo</button></form><form method="post" action="/logout"><button>Log out</button></form></div>
<script>
(function(){
  document.cookie = 'flash=; Max-Age=0; path=/';
  // Browsers only offer this with HTTPS, and on the computer itself
  if (navigator.serviceWorker) navigator.serviceWorker.register('/sw.js', { scope: '/now' }).catch(()=>{});
  const offline = document.getElementById('offline');
  let submitting = false, wakeLock = null;
  document.addEventListener('submit', ()=>{ submitting = true; });
  window.addEventListener('pageshow', ()=>{ submitting = false; });

  async function refresh(){
    if (document.hidden || submitting) return;
    try {
      const res = await fetch('/now?poll=1', { credentials: 'same-origin' });
      if (res.redirected) { location.reload(); return; } // logged out
      if (!res.ok) throw new Error(res.status);
      const fresh = new DOMParser().parseFromString(await res.text(), 'text/html').getElementById('now');
      const now = document.getElementById('now');
      // Do not move the page under a finger without need
      if (!submitting && fresh.innerHTML !== now.innerHTML) now.replaceWith(document.adoptNode(fresh));
      offline.hidden = true;
    } catch(err) { offline.hidden = false; }
  }
  async function keepAwake(){
    // Browsers only offer this with HTTPS
    try { if (navigator.wakeLock && !document.hidden) wakeLock = await navigator.wakeLock.request('screen'); } catch(_){ }
  }
  (async function loop(){ await refresh(); setTimeout(loop, 5000); })();
  document.addEventListener('visibilitychange', ()=>{ refresh(); keepAwake(); });
  keepAwake();
})();
</script>
</body></html>`))

func (s *Server) handleNow(w http.ResponseWriter, r *http.Request) {
	username, _ := auth.UsernameFromRequest(r)
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		s.nowAction(w, r, username)
		return
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	res := s.runner.Run(username, 5*time.Second, "show-open")
	if err := resultError(res); err != nil {
		// Not 502, which the service worker takes for an app that is not running
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	tasks, _ := decodeTasksJSONFlexible(res.Stdout)
	var active, next []map[string]any
	var times map[string]*taskTime
	for _, row := range buildRowsFromTasks(tasks, "") {
		task := map[string]any{"overdue": isOverdue(row["due"])}
		for k, v := range row {
			task[k] = v
		}
		task["due"] = formatDue(row["due"])
		if row["status"] == "active" {
			if times == nil {
				times = s.taskTimes(username)
			}
			if t := times[row["uuid"]]; t != nil && !t.Since.IsZero() {
				task["time"] = t
			}
			active = append(active, task)
		} else if len(next) < nowNextTasks {
			next = append(next, task)
		}
	}
	data := map[string]any{"Active": active, "Next": next, "Context": s.activeContext(r, username)}
	if r.URL.Query().Get("poll") == "" { // messages would vanish with the next poll
		if f := s.getFlash(r); f != nil {
			data["Flash"] = f
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = nowTemplate.Execute(w, data)
}

func (s *Server) nowAction(w http.ResponseWriter, r *http.Request, username string) {
	action, uuid := r.PostFormValue("action"), r.PostFormValue("uuid")
	if action != "start" && action != "stop" && action != "done" {
		http.Error(w, "invalid action", http.StatusBadRequest)
		return
	}
	id := ""
	uuids, err := s.taskUUIDs(username, "show-open")
	for number, u := range uuids {
		if strings.EqualFold(u, uuid) {
			id = number
		}
	}
	switch {
	case err != nil:
		s.setFlash(w, "error", actionError(action, err))
	case id == "":
		s.setFlash(w, "warning", "This task is no longer open.")
	default:
		if err := s.runTaskAction(username, action, id, ""); err != nil {
			applog.Warnf("/now: %s %s failed: %v", action, id, err)
			s.setFlash(w, "error", actionError(action, err))
		} else {
			s.autoSync(username)
		}
	}
	http.Redirect(w, r, "/now", http.StatusSeeOther)
}
