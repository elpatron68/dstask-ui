package server

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// duePeriods are the due filters that need no date.
var duePeriods = []string{"overdue", "this-week", "next-week", "this-month", "next-month", "none", "any"}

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

// filterWords keeps the rows whose summary contains all words.
func filterWords(rows []map[string]string, words []string) []map[string]string {
	return slices.DeleteFunc(rows, func(row map[string]string) bool {
		summary := strings.ToLower(row["summary"])
		return slices.ContainsFunc(words, func(w string) bool {
			return !strings.Contains(summary, strings.ToLower(w))
		})
	})
}
