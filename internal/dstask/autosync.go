package dstask

import (
	"slices"
	"strings"
	"sync"
	"time"
)

// changingCommands are the dstask commands that write to the task repository.
var changingCommands = []string{"add", "log", "start", "stop", "done", "resolve", "remove", "rm",
	"note", "notes", "modify", "template", "edit", "undo", "git", "sync"}

func changesRepo(args []string) bool {
	return slices.ContainsFunc(args, func(arg string) bool { return slices.Contains(changingCommands, arg) })
}

// Lock keeps others from writing to the user's task repository until the
// returned function is called. Git and dstask fail if two of them write at the
// same time. Run, Undo, UpdateTaskFields and the sync functions lock themselves.
func (r *Runner) Lock(username string) (unlock func()) {
	key, err := r.RepoDirForUser(username)
	if err != nil {
		key = username
	}
	mu, _ := r.locks.LoadOrStore(key, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

// AutoSync syncs in the background of other changes. Unlike dstask sync, it
// does not block them during network access, unless the remote has news.
func (r *Runner) AutoSync(username string) Result {
	failed := func(err error) Result { return Result{Err: err, ExitCode: -1, Stderr: err.Error()} }
	count := func(commits string) (bool, error) {
		out, err := r.git(username, "rev-list", "--count", commits)
		return strings.TrimSpace(out) != "0", err
	}
	for attempt := 1; ; attempt++ {
		if err := r.PrepareSync(username); err != nil {
			return failed(err)
		}
		if _, err := r.gitWithTimeout(networkTimeout, username, "fetch"); err != nil {
			return failed(err)
		}
		if news, err := count("HEAD..@{u}"); err != nil {
			return failed(err)
		} else if news {
			return r.Sync(username, 30*time.Second)
		}
		if changes, err := count("@{u}..HEAD"); err != nil {
			return failed(err)
		} else if !changes {
			return Result{}
		}
		_, err := r.gitWithTimeout(networkTimeout, username, "-c", "push.default=upstream", "push")
		if err == nil {
			return Result{}
		}
		// Another computer may have pushed since the fetch
		if attempt == 2 {
			return failed(err)
		}
	}
}
