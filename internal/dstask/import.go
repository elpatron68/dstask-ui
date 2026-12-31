package dstask

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// taskStatuses are the directories of the task repository.
var taskStatuses = []string{"active", "pending", "paused", "delegated", "deferred", "recurring", "template", "resolved"}

// TaskFile is a task as stored in the repository.
type TaskFile struct {
	Status  string
	Summary string    `yaml:"summary"`
	Project string    `yaml:"project"`
	Due     time.Time `yaml:"due"`
	Changed time.Time `yaml:"-"` // when the file was written

	path string
	data []byte
}

// Resolved reports whether the task is completed.
func (t *TaskFile) Resolved() bool { return t.Status == "resolved" }

// NewTask is a task to be created with a given UUID, which dstask add cannot do.
type NewTask struct {
	UUID         string    `yaml:"-"`
	Summary      string    `yaml:"summary"`
	Notes        string    `yaml:"notes"`
	Tags         []string  `yaml:"tags"`
	Project      string    `yaml:"project"`
	Priority     string    `yaml:"priority"`
	DelegatedTo  string    `yaml:"delegatedto"`
	Subtasks     []string  `yaml:"subtasks"`
	Dependencies []string  `yaml:"dependencies"`
	Created      time.Time `yaml:"created"`
	Resolved     time.Time `yaml:"resolved"`
	Due          time.Time `yaml:"due"`
}

// TaskFiles gives access to the task files by UUID, for changes that dstask
// commands cannot make or would record in many commits.
type TaskFiles struct {
	repo      string
	readOnly  bool
	known     func() (map[string]bool, error)
	originals map[string][]byte // files before the change; nil if they did not exist
}

// Task returns a task, or nil if there is none.
func (f *TaskFiles) Task(uuid string) (*TaskFile, error) {
	if !IsUUID(uuid) {
		return nil, errors.New("invalid task UUID")
	}
	for _, status := range taskStatuses {
		path := filepath.Join(f.repo, status, uuid+".yml")
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		t := &TaskFile{}
		if err := yaml.Unmarshal(data, t); err != nil {
			return nil, fmt.Errorf("task %s: %w", uuid, err)
		}
		t.Status, t.path, t.data = status, path, data
		if info, err := os.Stat(path); err == nil {
			t.Changed = info.ModTime()
		}
		return t, nil
	}
	return nil, nil
}

// Existed reports whether there ever was a task with this UUID, also if it was
// removed on another computer.
func (f *TaskFiles) Existed(uuid string) (bool, error) {
	known, err := f.known()
	return known[uuid], err
}

func (f *TaskFiles) write(path string, data []byte) error {
	if f.readOnly {
		return errors.New("the task files are read-only here")
	}
	if _, saved := f.originals[path]; !saved {
		original, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		f.originals[path] = original
	}
	if data == nil {
		return os.Remove(path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// Create adds an open task.
func (f *TaskFiles) Create(t NewTask) error {
	if existing, err := f.Task(t.UUID); err != nil || existing != nil {
		return errors.Join(err, errors.New("the task cannot be created"))
	}
	if t.Priority == "" {
		t.Priority = "P2"
	}
	data, err := yaml.Marshal(t)
	if err != nil {
		return err
	}
	return f.write(filepath.Join(f.repo, "pending", t.UUID+".yml"), data)
}

// Update sets the summary and due date of a task.
func (f *TaskFiles) Update(t *TaskFile, summary string, due time.Time) error {
	fields := map[string]*yaml.Node{}
	if summary != t.Summary {
		fields["summary"] = stringNode(summary)
	}
	if !due.Equal(t.Due) {
		fields["due"] = timeNode(due)
	}
	if len(fields) == 0 {
		return nil
	}
	data, err := setYAMLNodes(t.data, fields)
	if err != nil {
		return err
	}
	return f.write(t.path, data)
}

// SetResolved completes a task or makes it pending again.
func (f *TaskFiles) SetResolved(t *TaskFile, resolved bool) error {
	if t.Resolved() == resolved {
		return nil
	}
	status, when := "pending", time.Time{}
	if resolved {
		status, when = "resolved", time.Now()
	}
	data, err := setYAMLNodes(t.data, map[string]*yaml.Node{"resolved": timeNode(when)})
	if err != nil {
		return err
	}
	if err := f.write(filepath.Join(f.repo, status, filepath.Base(t.path)), data); err != nil {
		return err
	}
	return f.write(t.path, nil)
}

func stringNode(s string) *yaml.Node {
	n := &yaml.Node{}
	n.SetString(s)
	return n
}

func timeNode(t time.Time) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!timestamp", Value: t.Format(time.RFC3339Nano)}
}

func (r *Runner) taskFiles(username string) (*TaskFiles, error) {
	repo, err := r.RepoDirForUser(username)
	if err != nil {
		return nil, err
	}
	var known map[string]bool
	return &TaskFiles{repo: repo, originals: map[string][]byte{}, known: func() (map[string]bool, error) {
		if known != nil {
			return known, nil
		}
		result := map[string]bool{}
		if _, err := r.git(username, "rev-parse", "-q", "--verify", "HEAD"); err == nil {
			out, err := r.gitWithTimeout(time.Minute, username, "log", "--no-renames", "--diff-filter=A", "--name-only", "--format=")
			if err != nil {
				return nil, err
			}
			for _, line := range strings.Split(out, "\n") {
				name := line[strings.LastIndex(line, "/")+1:]
				if uuid, ok := strings.CutSuffix(name, ".yml"); ok && IsUUID(uuid) {
					result[uuid] = true
				}
			}
		}
		known = result
		return known, nil
	}}, nil
}

// ReadTaskFiles calls read with the task files, which it must not change.
func (r *Runner) ReadTaskFiles(username string, read func(*TaskFiles) error) error {
	defer r.Lock(username)()
	files, err := r.taskFiles(username)
	if err != nil {
		return err
	}
	files.readOnly = true
	return read(files)
}

// ChangeTaskFiles calls change with the task files and records all changes in
// one commit. If anything fails, no file is changed. change must not call
// other functions of the Runner that lock the repository.
func (r *Runner) ChangeTaskFiles(username, message string, change func(*TaskFiles) error) (changed bool, err error) {
	defer r.Lock(username)()
	files, err := r.taskFiles(username)
	if err != nil {
		return false, err
	}
	if revertInProgress(files.repo) {
		return false, errors.New("an unfinished git revert exists in the task repository, please resolve it first")
	}
	if err := r.CheckGitIdentity(username); err != nil {
		return false, err
	}
	err = change(files)
	if err == nil && len(files.originals) == 0 {
		return false, nil
	}
	if err == nil {
		// Like dstask, which also records everything
		if _, err = r.git(username, "add", "-A", "."); err == nil {
			_, err = r.git(username, "commit", "--no-gpg-sign", "-m", message)
		}
	}
	if err == nil {
		return true, nil
	}
	for path, data := range files.originals {
		var restoreErr error
		if data == nil {
			restoreErr = os.Remove(path)
		} else {
			restoreErr = os.WriteFile(path, data, 0o600)
		}
		if restoreErr != nil && !os.IsNotExist(restoreErr) {
			err = errors.Join(err, restoreErr)
		}
	}
	_, _ = r.git(username, "reset", "-q")
	return false, err
}
