package dstask

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	applog "github.com/elpatron68/dstask-ui/internal/log"
	"github.com/elpatron68/dstask-ui/internal/music"
)

const gitTimeout = 10 * time.Second

// Change is a commit in the user's task repository.
type Change struct {
	Hash    string
	Time    time.Time
	Summary string
	// Undoable is false from the first merge (made by sync) or the initial
	// commit on: git revert, and so dstask undo, cannot go beyond these.
	Undoable bool

	stations bool // only contains stations, see stationCommit
}

// History returns the latest changes, newest first, without those that only
// contain stations.
func (r *Runner) History(username string, limit int) ([]Change, error) {
	commits, err := r.commits(username, limit)
	var changes []Change
	for _, c := range commits {
		if !c.stations && len(changes) < limit {
			changes = append(changes, c)
		}
	}
	return changes, err
}

// commits returns the latest commits, newest first. They contain at least limit
// changes for the history, unless there are unusually many station commits.
func (r *Runner) commits(username string, limit int) ([]Change, error) {
	if _, err := r.git(username, "rev-parse", "-q", "--verify", "HEAD"); err != nil {
		return nil, nil // no commits yet
	}
	out, err := r.git(username, "log", "--first-parent", "-n", strconv.Itoa(3*limit+50), "--format=%H%x1f%P%x1f%ct%x1f%s")
	if err != nil {
		return nil, err
	}
	var changes []Change
	undoable := true
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.SplitN(line, "\x1f", 4)
		if len(f) != 4 {
			continue
		}
		sec, _ := strconv.ParseInt(f[2], 10, 64)
		undoable = undoable && len(strings.Fields(f[1])) == 1
		changes = append(changes, Change{Hash: f[0], Time: time.Unix(sec, 0), Summary: strings.TrimSpace(f[3]), Undoable: undoable,
			stations: strings.Contains(f[3], stationCommit)})
	}
	return changes, nil
}

// Undo reverts the latest steps changes with dstask undo. head is the newest
// change the user has seen; if it is set and there are newer ones, nothing is
// undone. A partly completed undo is rolled back. Stations are not changed.
func (r *Runner) Undo(username string, steps int, head string) error {
	if steps < 1 {
		return errors.New("invalid number of changes")
	}
	defer r.Lock(username)()
	all, err := r.commits(username, steps)
	if err != nil {
		return err
	}
	// dstask undo counts commits, including those that only contain stations
	var changes []Change
	count := 0
	for _, c := range all {
		if len(changes) == steps {
			break
		}
		count++
		if !c.stations {
			changes = append(changes, c)
		}
	}
	if len(changes) == 0 {
		return errors.New("there is nothing to undo")
	}
	if head != "" && head != changes[0].Hash {
		return errors.New("there are newer changes, please check the history again")
	}
	if len(changes) < steps || !changes[steps-1].Undoable {
		return errors.New("a sync merge or the first change cannot be undone")
	}
	repo, err := r.RepoDirForUser(username)
	if err != nil {
		return err
	}
	if revertInProgress(repo) {
		return errors.New("an unfinished git revert exists in the task repository, please resolve it first")
	}
	// Task commits may contain stations, too. Git refuses to revert them if there
	// are newer, unrecorded stations.
	stationFile := filepath.Join(repo, music.FileName)
	stations, stationsErr := os.ReadFile(stationFile)
	newest := all[0].Hash
	if err := r.commitStations(username); err != nil {
		return err
	}
	if head, err := r.git(username, "rev-parse", "HEAD"); err != nil {
		return err
	} else if strings.TrimSpace(head) != newest {
		count++
	}
	if stationsErr == nil {
		defer func() {
			if err := os.WriteFile(stationFile, stations, 0o644); err != nil {
				applog.Warnf("restoring the stations of %s after undo failed: %v", username, err)
			}
		}()
	}
	res := r.run(username, time.Minute, nil, "undo", strconv.Itoa(count))
	if res.Err == nil && res.ExitCode == 0 && !res.TimedOut {
		return nil
	}
	msg := "dstask undo failed"
	if s := strings.TrimSpace(res.Stderr); s != "" {
		msg = s
	}
	if revertInProgress(repo) {
		if _, err := r.git(username, "revert", "--abort"); err != nil {
			return fmt.Errorf("%s; rolling back the partial undo also failed: %w", msg, err)
		}
	}
	return errors.New(msg)
}

func revertInProgress(repo string) bool {
	for _, name := range []string{"REVERT_HEAD", "sequencer"} {
		if _, err := os.Stat(filepath.Join(repo, ".git", name)); err == nil {
			return true
		}
	}
	return false
}

// git runs git in the user's task repository and returns its output.
func (r *Runner) git(username string, args ...string) (string, error) {
	return r.gitWithTimeout(gitTimeout, username, args...)
}

func (r *Runner) gitWithTimeout(timeout time.Duration, username string, args ...string) (string, error) {
	repo, err := r.RepoDirForUser(username)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
	// Without a terminal nobody could answer a question for a password
	cmd.Env = append(r.userEnv(username), "GIT_TERMINAL_PROMPT=0")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}
