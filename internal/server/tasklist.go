package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/elpatron68/dstask-ui/internal/auth"
)

// taskListHandler shows the output of a dstask list command: as plain text by
// default, as filterable table with ?html=1 (see listFilter). status limits the table to tasks
// with that status; empty means all unresolved tasks.
func (s *Server) taskListHandler(title, logContext, command, status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username, _ := auth.UsernameFromRequest(r)
		args := []string{command}
		var words []string
		html := r.URL.Query().Get("html") == "1"
		if html {
			var operators []string
			operators, words = listFilter(r.URL.Query())
			if command == "show-unorganised" && len(operators) > 0 {
				// show-unorganised accepts no filter: list untagged tasks in any
				// context instead; those with a project are removed below
				args = []string{"show-open", "--", "-*"}
			}
			args = append(args, operators...)
		}
		if !isLiveFilter(r) { // otherwise typing would fill the log
			s.cmdStore.Append(username, logContext, args)
		}
		res := s.runner.Run(username, 5_000_000_000, args...)
		if err := resultError(res); err != nil {
			if len(args) > 1 {
				// Most likely an invalid filter: keep the form so it can be corrected
				msg := err.Error()
				if strings.Contains(msg, "conflict") {
					msg = "The filter contradicts the active context: " + msg
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				w.WriteHeader(http.StatusBadRequest)
				s.renderExportTable(w, r, title, nil, msg)
				return
			}
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if !html {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte(res.Stdout))
			return
		}

		var rows []map[string]string
		if tasks, ok := decodeTaskArray(res.Stdout); ok {
			rows = buildRowsFromTasks(tasks, status)
		} else if rows = parseOpenPlain(res.Stdout); len(rows) == 0 {
			// Neither JSON nor a known table: show the output as it is
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			s.renderListHTML(w, r, title, res.Stdout)
			return
		}
		if command == "show-unorganised" {
			rows = slices.DeleteFunc(rows, func(row map[string]string) bool { return row["project"] != "" })
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		rows = s.filterSource(username, r.URL.Query().Get("source"), rows)
		s.renderExportTable(w, r, title, filterWords(rows, words), "")
	}
}

// isLiveFilter reports whether the filter form asks for the results while the
// user is typing. It then gets only the element #results.
func isLiveFilter(r *http.Request) bool { return r.Header.Get("X-Live-Filter") != "" }

// decodeTaskArray decodes a JSON array of tasks. Unlike the other decoders it
// accepts an empty array, so "no tasks" differs from "not JSON".
func decodeTaskArray(raw string) ([]map[string]any, bool) {
	var tasks []map[string]any
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&tasks); err != nil {
		return nil, false
	}
	return tasks, true
}
