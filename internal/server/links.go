package server

import (
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// summaryHTML renders a task summary as link to the task. URLs in the summary
// stay separate links. Without an ID (resolved tasks have none) only the URLs
// are linked.
func summaryHTML(id, summary string) template.HTML {
	if id == "" || id == "0" {
		return linkifyURLs(summary)
	}
	open := `<a class="task" href="/tasks/` + template.HTMLEscapeString(url.PathEscape(id)) + `/edit" title="Open task">`
	return linkify(summary, func(text string) string {
		if strings.TrimSpace(text) == "" {
			return text
		}
		return open + template.HTMLEscapeString(text) + `</a>`
	})
}

// projectOperator returns the filter for a project as typed into the filter field.
func projectOperator(project string) string {
	if strings.ContainsAny(project, " \t") {
		return `project:"` + project + `"`
	}
	return "project:" + project
}

// filterURL returns the URL of the current list with an additional filter operator.
func filterURL(r *http.Request, operator string) string {
	q := r.URL.Query()
	text := strings.TrimSpace(q.Get("q"))
	if !slices.Contains(queryTokenRe.FindAllString(text, -1), operator) {
		text = strings.TrimSpace(text + " " + operator)
	}
	q.Set("q", text)
	q.Set("html", "1")
	q.Del("page")
	return r.URL.Path + "?" + q.Encode()
}

// activeContext returns the dstask context that limits the current list.
func (s *Server) activeContext(r *http.Request, username string) string {
	if r.URL.Path == "/unorganised" { // ignores the context
		return ""
	}
	res := s.runner.Run(username, 5*time.Second, "context")
	if resultError(res) != nil {
		return ""
	}
	return strings.TrimSpace(stripANSI(res.Stdout))
}

// listURL returns the URL of the open tasks that match a filter operator.
func listURL(operator string) string {
	return "/open?" + url.Values{"html": {"1"}, "q": {operator}}.Encode()
}

// navPhone reports whether the active page is in the "More" menu only on phones.
func navPhone(page any) bool {
	active, _ := page.(string)
	return slices.Contains([]string{"paused", "resolved", "tags", "projects"}, active)
}

// navMore returns the label of the active page if it is in the "More" menu of
// the navigation. Some pages do not set an active page.
func navMore(page any) string {
	active, _ := page.(string)
	switch active {
	case "unorganised", "templates", "context", "history", "time", "sources", "connect", "help", "version":
		return strings.ToUpper(active[:1]) + active[1:]
	}
	return ""
}
