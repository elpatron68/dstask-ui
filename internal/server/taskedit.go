package server

import (
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/elpatron68/dstask-ui/internal/dstask"
)

// findByID returns the task with the given ID (or UUID) from dstask JSON output.
func findByID(raw, id string) map[string]any {
	tasks, _ := decodeTasksJSONFlexible(raw)
	for _, t := range tasks {
		if str(firstOf(t, "id", "ID", "Id", "uuid", "UUID")) == id {
			return t
		}
	}
	return nil
}

// findTask returns the task with the given ID from the output of a dstask
// command. `dstask <id>` finds any unresolved task regardless of the context;
// templates are only listed by show-templates.
func (s *Server) findTask(username, id, command string) map[string]any {
	res := s.runner.Run(username, 5*time.Second, command)
	if resultError(res) != nil {
		return nil
	}
	return findByID(res.Stdout, id)
}

// taskTags returns the tags of a task from dstask JSON.
func taskTags(task map[string]any) []string {
	var tags []string
	switch v := firstOf(task, "tags", "Tags").(type) {
	case []any:
		for _, t := range v {
			if tag := str(t); tag != "" {
				tags = append(tags, tag)
			}
		}
	case string:
		for _, t := range strings.Split(v, ",") {
			if tag := strings.TrimSpace(t); tag != "" {
				tags = append(tags, tag)
			}
		}
	}
	return tags
}

// taskDue splits a due value into a date for the date picker and a free text
// that is only set if the value is not a date.
func taskDue(task map[string]any) (date, text string) {
	due := sanitizeDueValue(trimQuotes(str(firstOf(task, "due", "Due", "dueDate", "DueDate"))))
	if t := parseTimeOrZero(due); !t.IsZero() {
		return t.Format("2006-01-02"), ""
	}
	return "", due
}

// formTags collects the tags of a form (checkboxes and comma-separated input)
// without leading '+'. dstask stores tags in lower case.
func formTags(form url.Values) []string {
	var tags []string
	for _, t := range append(append([]string{}, form["tagsExisting"]...), strings.Split(form.Get("tags"), ",")...) {
		if tag := strings.ToLower(strings.TrimPrefix(normalizeTag(t), "+")); tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}

// modifyArgs compares an edit form with the current task and returns the
// operators for `dstask <id> modify`. A value is only removed if the form
// contains its field, so partial requests leave other attributes alone.
func modifyArgs(form url.Values, task map[string]any) []string {
	var args []string

	// Tags
	current, wanted := map[string]bool{}, map[string]bool{}
	for _, t := range taskTags(task) {
		current[strings.ToLower(t)] = true
	}
	for _, t := range formTags(form) {
		if !current[t] && !wanted[t] {
			args = append(args, "+"+t)
		}
		wanted[t] = true
	}
	if form.Has("tags") {
		for _, t := range taskTags(task) {
			if !wanted[strings.ToLower(t)] {
				args = append(args, "-"+t)
			}
		}
	}

	// Project: a newly typed name takes precedence over the preselected one
	currentProject := str(firstOf(task, "project", "Project"))
	project := strings.TrimSpace(form.Get("projectSelect"))
	if typed := strings.TrimSpace(form.Get("project")); typed != "" && (project == "" || typed != trimQuotes(currentProject)) {
		project = typed
	}
	if project != "" && !strings.EqualFold(project, currentProject) {
		args = append(args, "project:"+project)
	} else if project == "" && form.Has("project") && currentProject != "" {
		args = append(args, "-project:"+currentProject)
	}

	// Priority
	if p := strings.TrimSpace(form.Get("priority")); p != "" && p != str(firstOf(task, "priority", "Priority")) {
		args = append(args, p)
	}

	// Due: a typed value takes precedence over the prefilled date picker
	currentDate, currentText := taskDue(task)
	date := strings.TrimSpace(form.Get("dueDate"))
	text := sanitizeDueValue(form.Get("due"))
	switch {
	case text != "" && text != currentText:
		args = append(args, "due:"+text)
	case date != "" && date != currentDate:
		args = append(args, "due:"+date)
	case text == "" && date == "" && (form.Has("due") || form.Has("dueDate")) && currentDate+currentText != "":
		args = append(args, "due:none")
	}
	return args
}

// changedFields returns the attributes that dstask modify cannot set.
func changedFields(form url.Values, task map[string]any) map[string]string {
	fields := map[string]string{}
	if v := strings.TrimSpace(form.Get("summary")); v != "" && v != trimQuotes(str(firstOf(task, "summary", "Summary"))) {
		fields["summary"] = v
	}
	if form.Has("notes") {
		// Browsers submit CRLF line breaks
		v := strings.TrimSpace(strings.ReplaceAll(form.Get("notes"), "\r\n", "\n"))
		if v != trimQuotes(str(firstOf(task, "notes", "Notes"))) {
			fields["notes"] = v
		}
	}
	return fields
}

// applyEdit applies an edit form to a task or template. The error text is safe
// to show to the user.
func (s *Server) applyEdit(username, id, logContext string, form url.Values, task map[string]any) error {
	if args := modifyArgs(form, task); len(args) > 0 {
		args = append([]string{id, "modify"}, args...)
		res := s.runner.Run(username, 10*time.Second, args...)
		s.cmdStore.Append(username, logContext, args)
		if err := resultError(res); err != nil {
			return err
		}
	}
	if fields := changedFields(form, task); len(fields) > 0 {
		return s.runner.UpdateTaskFields(username, str(firstOf(task, "uuid", "UUID")), fields)
	}
	return nil
}

func resultError(res dstask.Result) error {
	if res.TimedOut {
		return errors.New("dstask did not answer in time, please try again")
	}
	if res.Err == nil && res.ExitCode == 0 {
		return nil
	}
	if msg := strings.TrimSpace(stripANSI(res.Stderr)); msg != "" {
		return errors.New(explainDstask(msg))
	}
	return errors.New("dstask failed without giving a reason")
}
