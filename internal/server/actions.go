package server

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/elpatron68/dstask-ui/internal/auth"
)

// historyLimit is the number of changes shown, and that can be undone at once.
const historyLimit = 30

var errNoteRequired = errors.New("note required")

// taskActionArgs returns the dstask arguments for an action on a task. The note
// is required for "note" and optional for "done".
func taskActionArgs(action, id, note string) ([]string, error) {
	// A further ID or an operator would change what the command does
	if id == "" || strings.Trim(id, "0123456789") != "" {
		return nil, errors.New("invalid task ID")
	}
	args := []string{action, id}
	note = strings.TrimSpace(note)
	switch action {
	case "start", "stop", "remove", "log":
		return args, nil
	case "note":
		if note == "" {
			return nil, errNoteRequired
		}
	case "done":
		if note == "" {
			return args, nil
		}
	default:
		return nil, errors.New("unknown action")
	}
	// Without the leading space dstask would read notes such as "12", "+tag" or
	// "remove" as ID, operator or command. The space is part of the saved note.
	return append(args, " "+note), nil
}

func (s *Server) historyHandler(w http.ResponseWriter, r *http.Request) {
	username, _ := auth.UsernameFromRequest(r)
	changes, err := s.runner.History(username, historyLimit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	head := ""
	if len(changes) > 0 {
		head = changes[0].Hash
	}
	t := s.page(r)
	template.Must(t.New("content").Funcs(template.FuncMap{"inc": func(i int) int { return i + 1 }}).Parse(`
<h2>History</h2>
<p>The latest changes to your tasks, newest first. An undo is recorded as a new change, so it can be undone as well.</p>
{{if .Changes}}
<table border="1" cellpadding="4" cellspacing="0">
  <thead><tr><th style="width:140px;">Time</th><th>Change</th><th style="width:220px;">Undo</th></tr></thead>
  <tbody>
  {{range $i, $c := .Changes}}
    <tr>
      <td>{{$c.Time.Format "2006-01-02 15:04"}}</td>
      <td class="text">{{$c.Summary}}</td>
      <td>{{if $c.Undoable}}<form method="post" action="/undo"{{if $i}} onsubmit="return confirm('Undo the latest {{inc $i}} changes?');"{{end}}>
        <input type="hidden" name="steps" value="{{inc $i}}"/>
        <input type="hidden" name="head" value="{{$.Head}}"/>
        <button type="submit">{{if $i}}Undo latest {{inc $i}}<span class="wide"> changes</span>{{else}}Undo<span class="wide"> this change</span>{{end}}</button>
      </form>{{else}}<span title="A sync merge or the first change cannot be undone">not possible</span>{{end}}</td>
    </tr>
  {{end}}
  </tbody>
</table>
{{else}}<p>No changes yet.</p>{{end}}
`))
	show, entries, moreURL, canMore, ret := s.footerData(r, username)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = t.Execute(w, map[string]any{"Changes": changes, "Head": head, "Active": activeFromPath(r.URL.Path), "Flash": s.getFlash(r),
		"ShowCmdLog": show, "CmdEntries": entries, "MoreURL": moreURL, "CanShowMore": canMore, "ReturnURL": ret})
}

func (s *Server) undoHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	steps := 1
	if v := r.FormValue("steps"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > historyLimit {
			http.Error(w, "invalid steps", http.StatusBadRequest)
			return
		}
		steps = n
	}
	username, _ := auth.UsernameFromRequest(r)
	last := ""
	if changes, err := s.runner.History(username, 1); err == nil && len(changes) > 0 {
		last = changes[0].Summary
	}
	s.cmdStore.Append(username, "Undo", []string{"undo", strconv.Itoa(steps)})
	if err := s.runner.Undo(username, steps, r.FormValue("head")); err != nil {
		s.setFlash(w, "error", "The change could not be undone: "+stripANSI(err.Error()))
	} else {
		msg := withTitle("Undone", last)
		if steps > 1 {
			msg = fmt.Sprintf("Last %d changes undone", steps)
		}
		s.setFlash(w, "success", msg)
		s.autoSync(username)
	}
	http.Redirect(w, r, localURL(r, r.Header.Get("Referer"), "/open?html=1"), http.StatusSeeOther)
}

// runTaskAction runs an action on a task and returns why it failed, if it did.
func (s *Server) runTaskAction(username, action, id, note string) error {
	args, err := taskActionArgs(action, id, note)
	if err != nil {
		return err
	}
	return s.explain(username, resultError(s.runner.Run(username, 10*time.Second, args...)))
}

// explain replaces the error of a failed change if a missing Git identity is
// the cause, which is common on a new computer.
func (s *Server) explain(username string, err error) error {
	if err == nil {
		return nil
	}
	if cause := s.runner.CheckGitIdentity(username); cause != nil {
		return cause
	}
	return err
}
