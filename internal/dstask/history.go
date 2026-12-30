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
}

// History returns the latest changes, newest first.
func (r *Runner) History(username string, limit int) ([]Change, error) {
	if _, err := r.git(username, "rev-parse", "-q", "--verify", "HEAD"); err != nil {
		return nil, nil // no commits yet
	}
	out, err := r.git(username, "log", "--first-parent", "-n", strconv.Itoa(limit), "--format=%H%x1f%P%x1f%ct%x1f%s")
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
		changes = append(changes, Change{Hash: f[0], Time: time.Unix(sec, 0), Summary: strings.TrimSpace(f[3]), Undoable: undoable})
	}
	return changes, nil
}

// Undo reverts the latest steps changes with dstask undo. head is the newest
// change the user has seen; if it is set and there are newer ones, nothing is
// undone. A partly completed undo is rolled back.
func (r *Runner) Undo(username string, steps int, head string) error {
	if steps < 1 {
		return errors.New("invalid number of changes")
	}
	changes, err := r.History(username, steps)
	if err != nil {
		return err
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
	res := r.Run(username, time.Minute, "undo", strconv.Itoa(steps))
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
