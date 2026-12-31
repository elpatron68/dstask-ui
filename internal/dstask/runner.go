package dstask

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/elpatron68/dstask-ui/internal/config"
	applog "github.com/elpatron68/dstask-ui/internal/log"
	"gopkg.in/yaml.v3"
)

type Runner struct {
	cfg   *config.Config
	locks sync.Map // see Lock

	phasesMu sync.Mutex // guards phases
	phases   map[string]phaseCache
}

func NewRunner(cfg *config.Config) *Runner {
	return &Runner{cfg: cfg}
}

type Result struct {
	Stdout   string
	Stderr   string
	Err      error
	ExitCode int
	TimedOut bool
}

// RunWithStdin führt dstask mit gegebenen Argumenten und stdin-Input aus.
func (r *Runner) RunWithStdin(username string, timeout time.Duration, stdin string, args ...string) Result {
	bin := r.cfg.DstaskBin
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)

	// Starte mit vererbter Umgebung, damit PATH/GIT etc. vorhanden sind
	env := os.Environ()
	// HOME/USERPROFILE für den Nutzer ggf. überschreiben
	if home, ok := config.ResolveHomeForUsername(r.cfg, username); ok && home != "" {
		replacedHome := false
		replacedUser := false
		for i, e := range env {
			if strings.HasPrefix(e, "HOME=") {
				env[i] = "HOME=" + home
				replacedHome = true
				continue
			}
			if strings.HasPrefix(e, "USERPROFILE=") {
				env[i] = "USERPROFILE=" + home
				replacedUser = true
			}
		}
		if !replacedHome {
			env = append(env, "HOME="+home)
		}
		if !replacedUser {
			env = append(env, "USERPROFILE="+home)
		}
		cmd.Dir = home
	}
	cmd.Env = env

	// Set stdin
	stdinReader := strings.NewReader(stdin)
	cmd.Stdin = stdinReader

	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	applog.Infof("dstask run (stdin): %s %s, stdin length: %d, stdin preview: %q", bin, strings.Join(args, " "), len(stdin), truncate(stdin, 200))
	runErr := cmd.Run()
	res := Result{
		Stdout: normalizeNewlines(outBuf.String()),
		Stderr: normalizeNewlines(errBuf.String()),
		Err:    runErr,
	}
	if ctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
	}
	if exitErr, ok := runErr.(*exec.ExitError); ok {
		res.ExitCode = exitErr.ExitCode()
	} else if runErr == nil {
		res.ExitCode = 0
	} else {
		res.ExitCode = -1
	}
	if res.ExitCode != 0 || res.TimedOut {
		applog.Warnf("dstask exit (stdin): code=%d timeout=%v stderr=%q", res.ExitCode, res.TimedOut, truncate(res.Stderr, 300))
	} else {
		applog.Debugf("dstask exit (stdin): code=%d", res.ExitCode)
	}
	return res
}

// Run führt dstask mit gegebenen Argumenten für einen Benutzer aus.
// timeout bestimmt die maximale Laufzeit.
func (r *Runner) Run(username string, timeout time.Duration, args ...string) Result {
	if changesRepo(args) {
		defer r.Lock(username)()
	}
	return r.run(username, timeout, nil, args...)
}

// run is Run with additional environment variables.
func (r *Runner) run(username string, timeout time.Duration, extraEnv []string, args ...string) Result {
	bin := r.cfg.DstaskBin
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)

	// Starte mit vererbter Umgebung, damit PATH/GIT etc. vorhanden sind
	env := os.Environ()
	// HOME/USERPROFILE für den Nutzer ggf. überschreiben
	if home, ok := config.ResolveHomeForUsername(r.cfg, username); ok && home != "" {
		// ersetzen oder anhängen
		replacedHome := false
		replacedUser := false
		for i, e := range env {
			if strings.HasPrefix(e, "HOME=") {
				env[i] = "HOME=" + home
				replacedHome = true
				continue
			}
			if strings.HasPrefix(e, "USERPROFILE=") {
				env[i] = "USERPROFILE=" + home
				replacedUser = true
			}
		}
		if !replacedHome {
			env = append(env, "HOME="+home)
		}
		if !replacedUser {
			env = append(env, "USERPROFILE="+home)
		}
		// Arbeitsverzeichnis optional auf HOME setzen
		cmd.Dir = home
	}
	cmd.Env = append(env, extraEnv...)

	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	applog.Debugf("dstask run: %s %s", bin, strings.Join(args, " "))
	runErr := cmd.Run()
	res := Result{
		Stdout: normalizeNewlines(outBuf.String()),
		Stderr: normalizeNewlines(errBuf.String()),
		Err:    runErr,
	}
	if ctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
	}
	if exitErr, ok := runErr.(*exec.ExitError); ok {
		res.ExitCode = exitErr.ExitCode()
	} else if runErr == nil {
		res.ExitCode = 0
	} else {
		res.ExitCode = -1
	}
	if res.ExitCode != 0 || res.TimedOut {
		applog.Warnf("dstask exit: code=%d timeout=%v stderr=%q", res.ExitCode, res.TimedOut, truncate(res.Stderr, 300))
	} else {
		applog.Debugf("dstask exit: code=%d", res.ExitCode)
	}
	return res
}

func normalizeNewlines(s string) string {
	// Vereinheitliche Zeilenenden auf \n
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

// Helper zum sicheren Zusammenbauen einer Summary-Zeile (Whitelist wird später ergänzt)
func JoinArgs(parts ...string) string {
	cleaned := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		cleaned = append(cleaned, p)
	}
	return strings.Join(cleaned, " ")
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

// IsUUID reports whether s is the UUID of a task, not its number.
func IsUUID(s string) bool { return uuidRe.MatchString(s) }

// UpdateTaskFields sets string fields of a task or template (e.g. summary, notes)
// by editing its YAML file and committing the change. dstask offers no
// non-interactive way: modify cannot change the summary, and note only appends.
func (r *Runner) UpdateTaskFields(username, uuid string, fields map[string]string) error {
	if !uuidRe.MatchString(uuid) {
		return errors.New("invalid task UUID")
	}
	defer r.Lock(username)()
	repoDir, err := r.RepoDirForUser(username)
	if err != nil {
		return err
	}
	relPath := ""
	for _, status := range taskStatuses {
		candidate := filepath.Join(status, uuid+".yml")
		if _, err := os.Stat(filepath.Join(repoDir, candidate)); err == nil {
			relPath = candidate
			break
		}
	}
	if relPath == "" {
		return errors.New("task file not found")
	}
	path := filepath.Join(repoDir, relPath)
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	updated, err := setYAMLFields(data, fields)
	if err != nil {
		return err
	}
	if bytes.Equal(data, updated) {
		return nil
	}
	if err := os.WriteFile(path, updated, 0644); err != nil {
		return err
	}

	for _, args := range [][]string{
		{"add", "--", relPath},
		{"commit", "-m", "Edited task via web UI", "--", relPath},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = r.userEnv(username)
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			applog.Warnf("git %s failed: %v: %s", args[0], err, truncate(string(out), 300))
			return fmt.Errorf("task saved, but git %s failed", args[0])
		}
	}
	return nil
}

// setYAMLFields replaces top-level string values and keeps the order of the keys.
func setYAMLFields(data []byte, fields map[string]string) ([]byte, error) {
	nodes := map[string]*yaml.Node{}
	for key, value := range fields {
		nodes[key] = stringNode(value)
	}
	return setYAMLNodes(data, nodes)
}

func setYAMLNodes(data []byte, fields map[string]*yaml.Node) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("unexpected task file format")
	}
	root := doc.Content[0]
	for key, value := range fields {
		found := false
		for i := 0; i+1 < len(root.Content); i += 2 {
			if root.Content[i].Value == key {
				root.Content[i+1] = value
				found = true
			}
		}
		if !found {
			root.Content = append(root.Content, stringNode(key), value)
		}
	}
	return yaml.Marshal(root)
}

// userEnv returns the process environment with HOME/USERPROFILE of the user.
func (r *Runner) userEnv(username string) []string {
	env := os.Environ()
	if home, ok := config.ResolveHomeForUsername(r.cfg, username); ok && home != "" {
		// exec uses the last value of duplicate keys
		env = append(env, "HOME="+home, "USERPROFILE="+home)
	}
	return env
}
