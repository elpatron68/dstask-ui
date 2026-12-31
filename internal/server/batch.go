package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/elpatron68/dstask-ui/internal/auth"
	applog "github.com/elpatron68/dstask-ui/internal/log"
)

// batchEdit is the batch action that changes attributes of several tasks.
const batchEdit = "edit"

// batchNone removes the project or due date of the tasks.
const batchNone = "none"

// batchArgs returns the operators for the fields of the batch form. Empty
// fields change nothing. noProject reports that the project shall be removed:
// dstask needs its name for that, which differs between the tasks.
func batchArgs(form url.Values) (args []string, noProject bool, err error) {
	tags := func(field string) []string { return formTags(url.Values{"tags": {form.Get(field)}}) }
	add, remove := tags("addTags"), tags("removeTags")
	for _, t := range add {
		if slices.Contains(remove, t) {
			return nil, false, fmt.Errorf("the tag %q cannot be added and removed at the same time", t)
		}
		args = append(args, "+"+t)
	}
	for _, t := range remove {
		args = append(args, "-"+t)
	}
	if project := strings.TrimSpace(form.Get("project")); strings.EqualFold(project, batchNone) {
		noProject = true
	} else if project != "" {
		args = append(args, "project:"+project)
	}
	if p := form.Get("priority"); slices.Contains(priorities, p) {
		args = append(args, p)
	}
	if due := sanitizeDueValue(form.Get("due")); due != "" {
		args = append(args, "due:"+due)
	}
	if len(args) == 0 && !noProject {
		return nil, false, errors.New("enter what to change")
	}
	return args, noProject, nil
}

// openTasks returns all unresolved tasks, regardless of the context.
func (s *Server) openTasks(username string) ([]map[string]any, error) {
	res := s.runner.Run(username, 5*time.Second, "show-open", "--")
	if err := resultError(res); err != nil {
		return nil, err
	}
	tasks, _ := decodeTaskArray(res.Stdout)
	return tasks, nil
}

// batchEditTasks changes the attributes of several tasks and returns a message
// for the user. changed is the number of changed tasks.
func (s *Server) batchEditTasks(username string, ids []string, form url.Values) (message string, changed int, err error) {
	args, noProject, err := batchArgs(form)
	if err != nil {
		return "", 0, err
	}
	projects := map[string]string{}
	if noProject {
		tasks, err := s.openTasks(username)
		if err != nil {
			return "", 0, err
		}
		for _, t := range tasks {
			projects[str(firstOf(t, "id", "ID"))] = str(firstOf(t, "project", "Project"))
		}
	}
	unchanged, failed := 0, 0
	for _, id := range ids {
		taskArgs := append([]string{id, "modify"}, args...)
		if p := projects[id]; p != "" {
			taskArgs = append(taskArgs, "-project:"+p)
		}
		if len(taskArgs) == 2 {
			unchanged++
			continue
		}
		res := s.runner.Run(username, 10*time.Second, taskArgs...)
		s.cmdStore.Append(username, "Batch edit", taskArgs)
		if e := resultError(res); e != nil {
			applog.Warnf("batch edit failed for task %s: %v", id, e)
			failed++
			if err == nil {
				err = fmt.Errorf("task %s: %w", id, e)
			}
			if changed+unchanged == 0 && failed == 3 {
				break // most likely an invalid value, which fails for all of them
			}
		} else if strings.Contains(res.Stdout+res.Stderr, "No changes detected") {
			unchanged++
		} else {
			changed++
		}
	}
	message = fmt.Sprintf("%d of %d tasks changed", changed, len(ids))
	if unchanged > 0 {
		message += fmt.Sprintf(", %d already as requested", unchanged)
	}
	if err != nil {
		return "", changed, fmt.Errorf("%s. %w", message, err)
	}
	if changed > 1 {
		message += `. "More" → "History" can undo them together`
	}
	return message, changed, nil
}

// batchHandler applies an action to the selected tasks of a list.
func (s *Server) batchHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	// Back to the list with its filter
	back := func(kind, message string) {
		s.setFlash(w, kind, message)
		http.Redirect(w, r, localURL(r, r.Header.Get("Referer"), "/open?html=1"), http.StatusSeeOther)
	}
	if !validateCSRFToken(r, r.PostFormValue("csrf_token")) {
		back("error", "Invalid security token. Please refresh the page and try again.")
		return
	}
	var ids []string
	for _, id := range r.PostForm["ids"] {
		// A further operator or a missing ID would change other tasks
		if id = strings.TrimSpace(id); id == "" || strings.Trim(id, "0123456789") != "" {
			http.Error(w, "invalid task ID", http.StatusBadRequest)
			return
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		back("warning", "Select at least one task first.")
		return
	}
	username, _ := auth.UsernameFromRequest(r)
	action, note := strings.TrimSpace(r.PostFormValue("action")), r.PostFormValue("note")

	if action == batchEdit {
		message, changed, err := s.batchEditTasks(username, ids, r.PostForm)
		if changed > 0 {
			s.autoSync(username)
		}
		if err != nil {
			back("error", "The tasks could not all be changed: "+err.Error())
			return
		}
		back("success", message)
		return
	}

	tasks := s.musicTasks(username, action)
	var ok, skipped, failed int
	reason := ""
	var changed []string
	for _, id := range ids {
		if _, err := taskActionArgs(action, id, note); err != nil {
			skipped++
		} else if err := s.runTaskAction(username, action, id, note); err != nil {
			applog.Warnf("batch %s failed for task %s: %v", action, id, err)
			failed++
			if reason == "" {
				reason = fmt.Sprintf(". Task %s: %v", id, err)
			}
		} else {
			ok++
			changed = append(changed, tasks[id])
		}
	}
	if ok > 0 {
		s.autoSync(username)
	}
	kind, msg := batchMessage(action, ok, skipped, failed)
	back(kind, withMusicToken(s.musicToken(username, action, changed...), msg+reason))
}
