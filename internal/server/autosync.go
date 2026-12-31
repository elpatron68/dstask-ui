package server

import (
	"strings"
	"time"

	applog "github.com/elpatron68/dstask-ui/internal/log"
)

// syncDelay combines quick changes, such as moving the volume slider, in one sync.
const syncDelay = 2 * time.Second

// syncState is the state of the automatic sync of a user, guarded by Server.syncMu.
type syncState struct {
	timer   *time.Timer
	running bool
	again   bool   // changes were made during the sync
	failed  bool   // the latest sync failed
	message string // failure that the user has not seen yet
}

func (s *Server) syncStateLocked(username string) *syncState {
	st := s.syncs[username]
	if st == nil {
		st = &syncState{}
		s.syncs[username] = st
	}
	return st
}

// autoSync syncs the user's tasks and stations in the background if there is a
// remote repository, and with their sources. Call it after every change.
func (s *Server) autoSync(username string) {
	s.sourcesChanged(username)
	s.syncRepo(username)
}

// syncRepo syncs the user's task repository in the background.
func (s *Server) syncRepo(username string) {
	if !s.cfg.AutoSync || username == "" {
		return
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	st := s.syncStateLocked(username)
	switch {
	case st.running:
		st.again = true
	case st.timer != nil:
		st.timer.Reset(s.syncDelay)
	default:
		st.timer = time.AfterFunc(s.syncDelay, func() { s.runAutoSync(username) })
	}
}

func (s *Server) runAutoSync(username string) {
	s.syncMu.Lock()
	st := s.syncStateLocked(username)
	st.timer = nil
	if st.running {
		st.again = true
		s.syncMu.Unlock()
		return
	}
	st.running = true
	s.syncMu.Unlock()

	var err error
	remote, _ := s.runner.GitRemoteURL(username)
	if strings.TrimSpace(remote) != "" {
		err = s.explain(username, resultError(s.runner.AutoSync(username)))
		s.cmdStore.Append(username, "Auto sync", []string{"sync"})
		if err != nil {
			applog.Warnf("auto sync failed for %s: %v", username, err)
		} else {
			applog.Infof("auto sync completed for %s", username)
		}
	}
	s.setSyncResult(username, err)

	s.syncMu.Lock()
	st.running = false
	again := st.again
	st.again = false
	s.syncMu.Unlock()
	if again {
		s.syncRepo(username)
	}
}

// setSyncResult remembers a failure for the next page. Further failures, for
// example while the computer is offline, are not reported until a sync succeeds.
func (s *Server) setSyncResult(username string, err error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	st := s.syncStateLocked(username)
	if err == nil {
		st.message = ""
	} else if !st.failed {
		st.message = "Automatic sync failed. Your changes are saved on this computer and will be synced with the next change. " + truncate(err.Error(), 500)
	}
	st.failed = err != nil
}

// takeSyncFailure returns a failure of the automatic sync once, or "".
func (s *Server) takeSyncFailure(username string) string {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	st := s.syncs[username]
	if st == nil {
		return ""
	}
	message := st.message
	st.message = ""
	return message
}
