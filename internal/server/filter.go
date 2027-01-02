package server

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// duePeriods are the due filters that need no date.
var duePeriods = []string{"overdue", "this-week", "next-week", "this-month", "next-month", "none", "any"}

// noTags is the value of the tag filter for tasks without tags. It is an
// operator of dstask, and thus never the name of a tag.
const noTags = "-*"

var priorities = []string{"P0", "P1", "P2", "P3"}

// queryTokenRe splits a filter text at spaces, except within double quotes.
var queryTokenRe = regexp.MustCompile(`(?:[^\s"]|"[^"]*"?)+`)

// listFilter turns the filter form into dstask operators and plain search
// words. dstask evaluates the operators, so they behave as on the command line.
// Words are not passed on: dstask would read some of them as IDs or commands.
func listFilter(q url.Values) (operators, words []string) {
	for _, token := range queryTokenRe.FindAllString(q.Get("q"), -1) {
		token = strings.ReplaceAll(token, `"`, "")
		if isFilterOperator(token) {
			operators = append(operators, token)
		} else if token != "" {
			words = append(words, token)
		}
	}
	if tag := strings.TrimSpace(q.Get("tag")); tag != "" {
		if tag != noTags {
			tag = "+" + tag
		}
		if !slices.Contains(operators, tag) {
			operators = append(operators, tag)
		}
	}
	for _, p := range q["priority"] {
		if slices.Contains(priorities, p) && !slices.Contains(operators, p) {
			operators = append(operators, p)
		}
	}
	return append(operators, dueOperators(q)...), words
}

func isFilterOperator(token string) bool {
	if slices.Contains(priorities, token) {
		return true
	}
	lower := strings.ToLower(token)
	for _, prefix := range []string{"project:", "due:", "due."} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return len(token) > 1 && token != "--" && (token[0] == '+' || token[0] == '-')
}

func dueOperators(q url.Values) []string {
	kind := q.Get("dueFilterType")
	from, to := strings.TrimSpace(q.Get("dueFilterDate")), strings.TrimSpace(q.Get("dueFilterTo"))
	if slices.Contains(duePeriods, kind) {
		return []string{"due:" + kind}
	}
	var ops []string
	switch kind {
	case "before", "after", "on":
		if from != "" {
			ops = append(ops, "due."+kind+":"+from)
		}
	case "between":
		if from != "" {
			ops = append(ops, "due.after:"+from)
		}
		if to != "" {
			ops = append(ops, "due.before:"+to)
		}
	}
	return ops
}

// filterOption is an entry of a selection in the filter form.
type filterOption struct {
	Name, Label string
	Selected    bool
}

// tagOptions returns the entries of the tag filter, or none without tags. The
// selected tag stays visible even if no task has it anymore.
func tagOptions(tags []string, selected string) []filterOption {
	selected = strings.TrimSpace(selected)
	var options []filterOption
	if selected != "" && selected != noTags && !slices.Contains(tags, selected) {
		options = append(options, filterOption{selected, selected, true})
	}
	for _, tag := range tags {
		options = append(options, filterOption{tag, tag, tag == selected})
	}
	if len(options) == 0 && selected == "" {
		return nil
	}
	return append(options, filterOption{noTags, "(no tags)", selected == noTags})
}

// isFiltered reports whether the filter form limits the list.
func isFiltered(q url.Values) bool {
	return slices.ContainsFunc([]string{"q", "tag", "priority", "dueFilterType", "source"}, func(name string) bool { return q.Get(name) != "" })
}

// resolvedTags returns the tags of all resolved tasks. rows are those of the
// current list, which are sufficient unless it is filtered.
func (s *Server) resolvedTags(username string, q url.Values, rows []map[string]string) []string {
	if isFiltered(q) {
		res := s.runner.Run(username, 5*time.Second, "show-resolved")
		if resultError(res) != nil {
			return nil
		}
		tasks, _ := decodeTaskArray(res.Stdout)
		rows = buildRowsFromTasks(tasks, "resolved")
	}
	var tags []string
	for _, row := range rows {
		if row["tags"] != "" {
			tags = append(tags, strings.Split(row["tags"], ", ")...)
		}
	}
	slices.Sort(tags)
	return slices.Compact(tags)
}

// filterWords keeps the rows whose summary contains all words.
func filterWords(rows []map[string]string, words []string) []map[string]string {
	return slices.DeleteFunc(rows, func(row map[string]string) bool {
		summary := strings.ToLower(row["summary"])
		return slices.ContainsFunc(words, func(w string) bool {
			return !strings.Contains(summary, strings.ToLower(w))
		})
	})
}
