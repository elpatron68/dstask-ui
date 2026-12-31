package source

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// Entry is an item as of the latest agreement between task and source.
type Entry struct {
	Ref   string    `json:"ref"`
	URL   string    `json:"url,omitempty"`
	Title string    `json:"title"`
	Due   time.Time `json:"due"`
	Done  bool      `json:"done"`
	// ReadOnly is Item.ReadOnly
	ReadOnly bool `json:"readOnly,omitempty"`
}

// Store keeps the sources of all users and what was synced on this computer.
// The files contain access tokens, so they do not belong in the task repository.
type Store struct {
	dir string
	mu  sync.Mutex
}

// NewStore returns a store in a directory, such as ~/.dstask-ui.
func NewStore(dir string) *Store { return &Store{dir: dir} }

func (s *Store) configPath() string { return filepath.Join(s.dir, "sources.yaml") }
func (s *Store) statePath() string  { return filepath.Join(s.dir, "sources-state.json") }

func (s *Store) readConfigs() (map[string][]Config, error) {
	all := map[string][]Config{}
	data, err := os.ReadFile(s.configPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return all, err
	}
	err = yaml.Unmarshal(data, &all)
	if all == nil { // empty file
		all = map[string][]Config{}
	}
	return all, err
}

// Users returns the users that have sources.
func (s *Store) Users() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.readConfigs()
	var users []string
	for user, configs := range all {
		if len(configs) > 0 {
			users = append(users, user)
		}
	}
	return users, err
}

// Sources returns the sources of a user.
func (s *Store) Sources(username string) ([]Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.readConfigs()
	return all[username], err
}

// Change replaces the sources of a user by the result of change.
func (s *Store) Change(username string, change func([]Config) ([]Config, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.readConfigs()
	if err != nil {
		return err
	}
	configs, err := change(all[username])
	if err != nil {
		return err
	}
	if all[username] = configs; len(configs) == 0 {
		delete(all, username)
	}
	data, err := yaml.Marshal(all)
	if err != nil {
		return err
	}
	return writePrivate(s.configPath(), data)
}

// states contains the entries by user, Config.Key and item ID.
type states map[string]map[string]map[string]Entry

func (s *Store) readStates() (states, error) {
	all := states{}
	data, err := os.ReadFile(s.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return all, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &all)
	}
	return all, err
}

// Entries returns what is known about the items of a source.
func (s *Store) Entries(username string, c Config) (map[string]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.readStates()
	entries := all[username][c.Key()]
	if entries == nil {
		entries = map[string]Entry{}
	}
	return entries, err
}

// SaveEntries replaces what is known about the items of a source.
func (s *Store) SaveEntries(username string, c Config, entries map[string]Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.readStates()
	if err != nil {
		return err
	}
	if all[username] == nil {
		all[username] = map[string]map[string]Entry{}
	}
	all[username][c.Key()] = entries
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return writePrivate(s.statePath(), data)
}

// writePrivate replaces a file that only the user may read.
func writePrivate(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // creates it with 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
