package server

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	applog "github.com/elpatron68/dstask-ui/internal/log"
)

// statusMaxAge limits how often /status starts programs: it needs no login.
const statusMaxAge = 15 * time.Second

// appStatus is the answer of /status. Everybody who reaches the app can read
// it, so it must not contain names, addresses, messages or versions.
type appStatus struct {
	// Status is "ok", "degraded" if only other servers are affected, or "error"
	Status  string       `json:"status"`
	Checks  statusChecks `json:"checks"`
	Checked time.Time    `json:"checked"`
}

// statusChecks has the values "ok", "failed" and "off".
type statusChecks struct {
	Dstask  string `json:"dstask"`  // the program can be started
	Tasks   string `json:"tasks"`   // the task repositories can be read
	Sync    string `json:"sync"`    // latest automatic sync with the Git remote
	Sources string `json:"sources"` // latest sync of the sources
}

type statusCache struct {
	mu     sync.Mutex // also keeps checks from running at the same time
	latest appStatus
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.status.mu.Lock()
	if time.Since(s.status.latest.Checked) > statusMaxAge {
		s.status.latest = s.checkStatus()
	}
	status := s.status.latest
	s.status.mu.Unlock()

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if status.Status == "error" {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(status)
}

func (s *Server) checkStatus() appStatus {
	checks := statusChecks{Dstask: "ok", Tasks: "ok", Sync: s.syncStatus(), Sources: s.sourcesStatus()}
	for _, username := range s.Users {
		if err := resultError(s.runner.Run(username, 5*time.Second, "version")); err != nil {
			applog.Warnf("status: dstask cannot be started: %v", err)
			checks.Dstask = "failed"
		}
		if err := s.runner.CheckRepo(username); err != nil {
			applog.Warnf("status: the tasks of %s cannot be read: %v", username, err)
			checks.Tasks = "failed"
		}
	}
	status := appStatus{Status: "ok", Checks: checks, Checked: time.Now().UTC().Truncate(time.Second)}
	if checks.Sync == "failed" || checks.Sources == "failed" {
		status.Status = "degraded"
	}
	if checks.Dstask == "failed" || checks.Tasks == "failed" {
		status.Status = "error"
	}
	return status
}

func (s *Server) syncStatus() string {
	if !s.cfg.AutoSync {
		return "off"
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	for _, st := range s.syncs {
		if st.failed {
			return "failed"
		}
	}
	return "ok"
}

func (s *Server) sourcesStatus() string {
	if s.sources == nil {
		return "off"
	}
	users, err := s.sources.store.Users()
	if err != nil {
		return "failed"
	}
	result := "off"
	for _, username := range users {
		configs, err := s.sources.store.Sources(username)
		if err != nil {
			return "failed"
		}
		for _, c := range configs {
			if !c.Confirmed || c.Paused {
				continue
			}
			s.sources.mu.Lock()
			failed := s.sources.statuses[username+"\x00"+c.ID].Error != ""
			s.sources.mu.Unlock()
			if failed {
				return "failed"
			}
			result = "ok"
		}
	}
	return result
}
