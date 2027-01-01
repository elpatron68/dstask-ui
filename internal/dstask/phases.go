package dstask

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Phase is a time in which a task was active.
type Phase struct {
	UUID  string
	Start time.Time
	End   time.Time // zero while the task is still active

	Began, Ended time.Time // as recorded, before a correction
	Corrected    bool      // also if the user has confirmed the recorded times
	Confirmed    bool      // the user has checked the end, too
	Excluded     bool      // does not count
}

// Until returns the end of the phase, or now if it still lasts.
func (p Phase) Until(now time.Time) time.Time {
	if p.End.IsZero() {
		return now
	}
	return p.End
}

// phaseCache keeps the phases of a user until there is a new commit.
type phaseCache struct {
	head   string
	phases []Phase
}

// Phases returns when the user's tasks were active, oldest first. dstask does
// not measure time, but it moves the file of a task to the directory "active"
// when the task is started, and commits this.
func (r *Runner) Phases(username string) ([]Phase, error) {
	head, err := r.git(username, "rev-parse", "-q", "--verify", "HEAD")
	if err != nil {
		return nil, nil // no commits yet
	}
	r.phasesMu.Lock()
	cached, ok := r.phases[username]
	r.phasesMu.Unlock()
	if ok && cached.head == head {
		return slices.Clone(cached.phases), nil
	}
	// The full history also contains what other computers did before a sync.
	// Merges themselves are not listed: they only repeat these changes.
	out, err := r.gitWithTimeout(time.Minute, username, "log", strings.TrimSpace(head), "--full-history", "--topo-order", "--reverse",
		"--no-renames", "--name-status", "--format=%x1e%H%x1f%at%x1f%b%x1f", "--", "active")
	if err != nil {
		return nil, err
	}
	active, err := r.git(username, "ls-tree", "--name-only", strings.TrimSpace(head), "active/")
	if err != nil {
		return nil, err
	}
	repo, err := r.RepoDirForUser(username)
	if err != nil {
		return nil, err
	}
	phases := correctPhases(parsePhases(out, active), readCorrections(repo))
	r.phasesMu.Lock()
	defer r.phasesMu.Unlock()
	if r.phases == nil {
		r.phases = map[string]phaseCache{}
	}
	r.phases[username] = phaseCache{head, phases}
	return slices.Clone(phases), nil
}

var revertRe = regexp.MustCompile(`(?m)^This reverts commit ([0-9a-f]{40,64})`)

// taskUUIDOfPath returns the UUID of a task file in the directory "active".
func taskUUIDOfPath(path string) string {
	name, ok := strings.CutPrefix(strings.TrimSpace(path), "active/")
	if !ok {
		return ""
	}
	uuid, ok := strings.CutSuffix(name, ".yml")
	if !ok || !IsUUID(uuid) {
		return ""
	}
	return uuid
}

// parsePhases evaluates the output of git log, oldest commit first, and the
// list of the tasks that are active now.
func parsePhases(log, activeNow string) []Phase {
	type event struct {
		uuid  string
		start bool
		at    time.Time
	}
	type commit struct {
		hash, reverts string
		events        []event
	}
	var commits []commit
	for _, record := range strings.Split(log, "\x1e") {
		f := strings.Split(record, "\x1f")
		if len(f) != 4 {
			continue
		}
		sec, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			continue
		}
		c := commit{hash: f[0]}
		if m := revertRe.FindStringSubmatch(f[2]); m != nil {
			c.reverts = m[1]
		}
		for _, line := range strings.Split(f[3], "\n") {
			kind, path, _ := strings.Cut(line, "\t")
			if uuid := taskUUIDOfPath(path); uuid != "" && (kind == "A" || kind == "D") {
				c.events = append(c.events, event{uuid, kind == "A", time.Unix(sec, 0)})
			}
		}
		commits = append(commits, c)
	}
	// An undo takes a start or stop back as if it had never happened. The undo
	// may have been undone as well, so the latest one decides.
	undone := map[string]bool{}
	var events []event
	for _, c := range slices.Backward(commits) {
		if c.reverts != "" {
			if !undone[c.hash] {
				undone[c.reverts] = true
			}
			continue
		}
		if !undone[c.hash] {
			events = append(events, c.events...)
		}
	}
	slices.Reverse(events)
	slices.SortStableFunc(events, func(a, b event) int { return a.at.Compare(b.at) })

	var phases []Phase
	open := map[string]int{} // index of the phase that has not ended
	for _, e := range events {
		i, running := open[e.uuid]
		switch {
		case e.start && !running: // otherwise also started on another computer
			open[e.uuid] = len(phases)
			phases = append(phases, Phase{UUID: e.uuid, Start: e.at})
		case !e.start && running:
			phases[i].End = e.at
			delete(open, e.uuid)
		}
	}
	active := map[string]bool{}
	for _, path := range strings.Split(activeNow, "\n") {
		active[taskUUIDOfPath(path)] = true
	}
	return slices.DeleteFunc(phases, func(p Phase) bool {
		// Without an end although the task is not active: a merge decided so
		return p.End.IsZero() && !active[p.UUID]
	})
}

// TaskInfos returns the files of the given tasks by UUID. Tasks that were
// removed or cannot be read are missing.
func (r *Runner) TaskInfos(username string, uuids []string) (map[string]*TaskFile, error) {
	files, err := r.taskFiles(username)
	if err != nil {
		return nil, err
	}
	files.readOnly = true
	infos := map[string]*TaskFile{}
	for _, uuid := range uuids {
		if t, err := files.Task(uuid); err == nil && t != nil {
			infos[uuid] = t
		}
	}
	return infos, nil
}
