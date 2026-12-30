package dstask

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elpatron68/dstask-ui/internal/config"
)

func TestPrepareSync(t *testing.T) {
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "Test")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "test@example.com")
	}
	dir := t.TempDir()
	remote := filepath.Join(dir, "remote.git")
	git := func(repo string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(dir, "init", "-q", "--bare", "remote.git")
	cfg := config.Default()
	cfg.Repos = map[string]string{}
	r := NewRunner(cfg)
	newRepo := func(user, branch string) string {
		t.Helper()
		repo := filepath.Join(dir, user, ".dstask")
		if err := os.MkdirAll(repo, 0o755); err != nil {
			t.Fatal(err)
		}
		git(repo, "init", "-q")
		git(repo, "symbolic-ref", "HEAD", "refs/heads/"+branch)
		git(repo, "remote", "add", "origin", remote)
		cfg.Repos[user] = filepath.Join(dir, user)
		return repo
	}

	a := newRepo("a", "main")
	if err := r.PrepareSync("a"); err == nil {
		t.Error("nothing to sync, but no error")
	}
	// Tasks without any commit, and an empty remote
	if err := os.WriteFile(filepath.Join(a, "task.yml"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // the second call must not change anything
		if err := r.PrepareSync("a"); err != nil {
			t.Fatal(err)
		}
	}
	if local, pushed := git(a, "rev-parse", "HEAD"), git(remote, "rev-parse", "main"); local != pushed {
		t.Errorf("tasks not pushed: %s, %s", local, pushed)
	}

	// A second computer: new local repository, other branch name
	b := newRepo("b", "master")
	if err := r.PrepareSync("b"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b, "task.yml")); err != nil {
		t.Errorf("tasks of the remote missing: %v", err)
	}
	if up := git(b, "rev-parse", "--abbrev-ref", "@{u}"); up != "origin/main" {
		t.Errorf("upstream %q", up)
	}

	c := newRepo("c", "main")
	git(c, "remote", "set-url", "origin", filepath.Join(dir, "missing.git"))
	if err := r.PrepareSync("c"); err == nil || !strings.Contains(err.Error(), "not reachable") {
		t.Errorf("missing remote: %v", err)
	}
}
