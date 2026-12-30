package dstask

import "errors"

// ErrNoGitIdentity explains why dstask cannot commit without a Git user.
var ErrNoGitIdentity = errors.New("your name and email are not set in Git, so changes cannot be recorded; " +
	`run these commands once: git config --global user.name "Your Name" and git config --global user.email "you@example.com"`)

// CheckGitIdentity returns ErrNoGitIdentity if Git would refuse to commit in
// the user's task repository because it does not know who the user is.
func (r *Runner) CheckGitIdentity(username string) error {
	// Independent of the language of Git's messages; fails if "git" itself does
	if _, err := r.git(username, "rev-parse", "--git-dir"); err != nil {
		return nil
	}
	for _, v := range []string{"GIT_AUTHOR_IDENT", "GIT_COMMITTER_IDENT"} {
		if _, err := r.git(username, "var", v); err != nil {
			return ErrNoGitIdentity
		}
	}
	return nil
}
