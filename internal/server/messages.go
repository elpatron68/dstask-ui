package server

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	applog "github.com/elpatron68/dstask-ui/internal/log"
)

// maxMessageTitle limits titles in messages, in characters.
const maxMessageTitle = 80

// actionResults describes a successful action, for example "Task started".
var actionResults = map[string]string{
	"start": "started", "stop": "paused", "done": "completed", "remove": "removed", "log": "logged",
}

// withTitle adds the title of a task or template to a message, if it is known.
func withTitle(message, title string) string {
	title = strings.Join(strings.Fields(trimQuotes(title)), " ")
	if title == "" {
		return message
	}
	if r := []rune(title); len(r) > maxMessageTitle {
		title = strings.TrimSpace(string(r[:maxMessageTitle])) + "…"
	}
	return message + ": " + title
}

// taskCreated starts a new task if the form asks for it, and tells the user the
// result. id is its number, if known. err means that dstask has saved the task,
// but not committed it.
func (s *Server) taskCreated(w http.ResponseWriter, r *http.Request, username, id, summary string, err error) {
	kind, message := "success", withTitle("Task created", summary)
	problem := func(text string) { kind, message = "warning", "Task created, but "+text }
	if id != "" && strings.TrimSpace(r.FormValue("music_url")) != "" {
		musicErr := errors.New("the new task was not found")
		if uuid := s.taskUUID(username, id); uuid != "" {
			musicErr = s.saveTaskMusic(username, uuid, r.Form)
		}
		if musicErr != nil {
			applog.Warnf("failed to save music for task %s: %v", id, musicErr)
			problem("the music station could not be saved")
		}
	}
	if err != nil {
		problem("the change could not be recorded: " + err.Error())
	} else if r.FormValue("start") != "" {
		startErr := errors.New("the new task was not found")
		if id != "" {
			startErr = s.runTaskAction(username, "start", id, "")
		}
		if startErr == nil {
			if kind == "success" {
				message = withTitle("Task created and started", summary)
			} else {
				message = strings.Replace(message, "created", "created and started", 1)
			}
			s.setFlash(w, kind, withMusicToken(s.musicToken(username, "start", s.musicTasks(username, "start")[id]), message))
			return
		}
		applog.Warnf("starting the new task %s failed: %v", id, startErr)
		problem("it could not be started: " + startErr.Error())
	}
	if id != "" {
		kind += "#" + id
	}
	s.setFlash(w, kind, message)
}

// actionMessage tells the user what an action has done with a task.
func actionMessage(action, title string) string {
	if action == "note" {
		return withTitle("Note added", title)
	}
	return withTitle("Task "+actionResults[action], title)
}

// actionError tells the user which action failed with a task.
func actionError(action string, err error) string {
	if action == "note" {
		return "The note could not be added: " + err.Error()
	}
	return fmt.Sprintf("The task could not be %s: %v", actionResults[action], err)
}

// batchMessage summarizes an action for several tasks, and reports whether it
// worked for all of them.
func batchMessage(action string, ok, skipped, failed int) (kind, message string) {
	tasks := fmt.Sprintf("%d tasks", ok)
	if ok == 1 {
		tasks = "1 task"
	}
	if action == "note" {
		message = "Note added to " + tasks
	} else if result := actionResults[action]; result != "" {
		message = tasks + " " + result
	} else {
		return "error", "Unknown batch action"
	}
	if skipped > 0 {
		message += fmt.Sprintf(", %d skipped", skipped)
		if action == "note" {
			message += " because the note is empty"
		}
	}
	if failed > 0 {
		message += fmt.Sprintf(", %d failed", failed)
	}
	if skipped+failed > 0 {
		return "warning", message
	}
	return "success", message
}

// taskTitle returns the summary of an unresolved task, or "". Call it before
// an action, because completed tasks can no longer be found by their ID.
func (s *Server) taskTitle(username, id string) string {
	if id == "" || strings.Trim(id, "0123456789") != "" {
		return ""
	}
	return str(firstOf(s.findTask(username, id, id), "summary", "Summary"))
}

// dstaskErrors explains common errors of dstask, whose wording differs a little
// between its versions. $1 and $2 are parts of the original text.
var dstaskErrors = []struct {
	pattern *regexp.Regexp
	text    string
}{
	{regexp.MustCompile(`(?is)refusing to resolve task with incomplete tasklist.*`),
		"its notes contain open checkboxes (- [ ]). Tick them off first."},
	{regexp.MustCompile(`(?is)no open task with ID (\d+) exists.*`),
		"there is no open task with the number $1. It may have been completed or removed in the meantime."},
	{regexp.MustCompile(`(?is)invalid due date format: ([^\n]*).*`),
		`"$1" is not a valid due date. Use a date such as 2030-12-31, or words such as friday or next-monday.`},
	{regexp.MustCompile(`(?is)invalid state transition: (\w+) -> (\w+).*`),
		"its status is $1 and cannot change to $2."},
	{regexp.MustCompile(`(?is)context cannot contain text.*`),
		"it can only contain tags, projects, priorities and due dates, such as +work or project:garden."},
}

// explainDstask replaces common errors of dstask with a text that tells the
// user what to do. Other errors stay as they are.
func explainDstask(text string) string {
	for _, e := range dstaskErrors {
		if m := e.pattern.FindStringSubmatchIndex(text); m != nil {
			return string(e.pattern.ExpandString(nil, e.text, text, m))
		}
	}
	return text
}

// taskGone shows the open tasks instead of the page of a task that does not
// exist any more.
func (s *Server) taskGone(w http.ResponseWriter, r *http.Request) {
	s.setFlash(w, "warning", "This task is no longer open. It may have been completed or removed in the meantime.")
	http.Redirect(w, r, "/open?html=1", http.StatusSeeOther)
}
