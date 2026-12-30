package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/elpatron68/dstask-ui/internal/auth"
)

// taskListHandler shows the output of a dstask list command: as plain text by
// default, as filterable table with ?html=1. status limits the table to tasks
// with that status; empty means all unresolved tasks.
func (s *Server) taskListHandler(title, logContext, command, status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username, _ := auth.UsernameFromRequest(r)
		s.cmdStore.Append(username, logContext, []string{command})
		res := s.runner.Run(username, 5_000_000_000, command)
		if res.Err != nil && !res.TimedOut {
			http.Error(w, res.Stderr, http.StatusBadGateway)
			return
		}
		q := r.URL.Query()
		if q.Get("html") != "1" {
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
		rows = applyQueryFilter(rows, q.Get("q"))
		rows = applyDueFilter(rows, buildDueFilterToken(q))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		s.renderExportTable(w, r, title, rows)
	}
}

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
