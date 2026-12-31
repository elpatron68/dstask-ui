package dstask

import (
	"errors"
	"fmt"
	"strings"
	"time"

	applog "github.com/elpatron68/dstask-ui/internal/log"
)

// networkTimeout is long enough for a login dialog of a Git credential helper.
const networkTimeout = 60 * time.Second

// PrepareSync records changed stations and makes the first dstask sync
// possible, which needs a commit and an upstream branch.
func (r *Runner) PrepareSync(username string) error {
	defer r.Lock(username)()
	if _, err := r.git(username, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); err != nil {
		if err := r.prepareFirstSync(username); err != nil {
			return err
		}
	}
	return r.commitStations(username)
}

// prepareFirstSync links the local branch with the remote:
//
//   - An empty remote, such as a new GitHub repository, receives the tasks.
//   - A new local repository without tasks takes over the tasks of the remote.
//   - Otherwise the local branch is linked with the branch of the remote.
func (r *Runner) prepareFirstSync(username string) error {
	out, err := r.git(username, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return err
	}
	branch := strings.TrimSpace(out)

	if _, err := r.gitWithTimeout(networkTimeout, username, "fetch", "origin"); err != nil {
		return fmt.Errorf("the remote repository is not reachable: %w", err)
	}
	remote, err := r.remoteBranch(username, branch)
	if err != nil {
		return err
	}

	if _, err := r.git(username, "rev-parse", "--verify", "-q", "HEAD"); err != nil {
		// No commit yet: dstask was just initialized, or could not commit so far
		files, err := r.git(username, "status", "--porcelain")
		if err != nil {
			return err
		}
		if strings.TrimSpace(files) == "" {
			if remote == "" {
				return errors.New("there is nothing to sync yet: neither this computer nor the remote repository has tasks")
			}
			applog.Infof("first sync for %s: taking over origin/%s", username, remote)
			_, err := r.git(username, "checkout", "-B", remote, "--track", "origin/"+remote)
			return err
		}
		if err := r.CheckGitIdentity(username); err != nil {
			return err
		}
		if _, err := r.git(username, "add", "."); err != nil {
			return err
		}
		if _, err := r.git(username, "commit", "--no-gpg-sign", "-m", "Initial commit via web UI"); err != nil {
			return err
		}
	}

	if remote == "" {
		applog.Infof("first sync for %s: pushing %s to the empty remote", username, branch)
		_, err := r.gitWithTimeout(networkTimeout, username, "push", "-u", "origin", branch)
		return err
	}
	_, err = r.git(username, "branch", "--set-upstream-to=origin/"+remote, branch)
	return err
}

// remoteBranch returns the fetched branch of the remote to sync with: the one
// with the preferred name, else the default or only one. It returns "" if the
// remote has no branches.
func (r *Runner) remoteBranch(username, preferred string) (string, error) {
	out, err := r.git(username, "for-each-ref", "--format=%(refname:lstrip=3)", "refs/remotes/origin")
	if err != nil {
		return "", err
	}
	var branches []string
	for _, b := range strings.Fields(out) {
		if b == preferred {
			return b, nil
		}
		if b != "HEAD" {
			branches = append(branches, b)
		}
	}
	switch len(branches) {
	case 0:
		return "", nil
	case 1:
		return branches[0], nil
	}
	return r.GitRemoteHeadBranch(username)
}
