package dstask

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/elpatron68/dstask-ui/internal/music"
)

const (
	// stationCommit is the message of commits that only contain stations. The
	// history hides them, and undo does not count them.
	stationCommit = "Save radio stations (dstask-web)"

	// MergeStationsCommand is the argument that makes this program act as Git
	// merge driver for the station file, followed by the three files.
	MergeStationsCommand = "merge-stations"
	mergeDriver          = "dstask-web-stations"
)

// commitStations records changed stations. dstask itself only does so along
// with the next change of a task, too late for a sync.
func (r *Runner) commitStations(username string) error {
	out, err := r.git(username, "status", "--porcelain", "--", music.FileName)
	if err != nil || strings.TrimSpace(out) == "" {
		return err
	}
	if err := r.CheckGitIdentity(username); err != nil {
		return err
	}
	if _, err := r.git(username, "add", "--", music.FileName); err != nil {
		return err
	}
	_, err = r.git(username, "commit", "--no-gpg-sign", "-m", stationCommit, "--", music.FileName)
	return err
}

// Sync runs dstask sync. dstask can only merge tasks and gives up if the
// station file was changed on two computers, so this program merges that file.
// Call PrepareSync first.
func (r *Runner) Sync(username string, timeout time.Duration) Result {
	defer r.Lock(username)()
	env, err := r.mergeDriverEnv(username)
	if err != nil {
		return Result{Err: err, ExitCode: -1, Stderr: err.Error()}
	}
	return r.run(username, timeout, env, "sync")
}

// mergeDriverEnv assigns the merge driver to the station file and returns the
// environment that defines it. The definition is not stored in the repository,
// because the program may be moved. Without it, Git merges the file as text.
func (r *Runner) mergeDriverEnv(username string) ([]string, error) {
	repo, err := r.RepoDirForUser(username)
	if err != nil {
		return nil, err
	}
	out, err := r.git(username, "rev-parse", "--git-path", "info/attributes")
	if err != nil {
		return nil, nil // not a Git repository: dstask explains it
	}
	path := filepath.FromSlash(strings.TrimSpace(out))
	if !filepath.IsAbs(path) {
		path = filepath.Join(repo, path)
	}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	line := music.FileName + " merge=" + mergeDriver
	if !strings.Contains(string(data), line) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		if len(data) > 0 && data[len(data)-1] != '\n' {
			data = append(data, '\n')
		}
		if err := os.WriteFile(path, append(data, line+"\n"...), 0o644); err != nil {
			return nil, err
		}
	}

	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	// Git runs the command in a shell, on Windows too, and replaces %O, %A and %B
	exe = strings.NewReplacer("'", `'\''`, "%", "%%").Replace(filepath.ToSlash(exe))
	n, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
	return []string{
		fmt.Sprintf("GIT_CONFIG_COUNT=%d", n+1),
		fmt.Sprintf("GIT_CONFIG_KEY_%d=merge.%s.driver", n, mergeDriver),
		fmt.Sprintf("GIT_CONFIG_VALUE_%d='%s' %s %%O %%A %%B", n, exe, MergeStationsCommand),
	}, nil
}
