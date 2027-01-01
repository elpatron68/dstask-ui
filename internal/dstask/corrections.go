package dstask

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// correctionDir contains the corrections of phases in the task repository.
// Every correction is a file of its own that never changes, and the newest one
// for a phase counts. So they cannot conflict when two computers sync, and an
// undo simply removes the file. dstask ignores the directory.
const correctionDir = "time"

// Correction changes the recorded times of a phase, or excludes it.
type Correction struct {
	Task  string    `yaml:"task"`
	Began time.Time `yaml:"began"` // recorded start, identifies the phase
	// Start and End replace the recorded times if they are set
	Start    time.Time `yaml:"start,omitempty"`
	End      time.Time `yaml:"end,omitempty"`
	Excluded bool      `yaml:"excluded,omitempty"`
	Restored bool      `yaml:"restored,omitempty"` // the recorded times count again
	Made     time.Time `yaml:"made"`
}

// AddCorrection saves a correction.
func (f *TaskFiles) AddCorrection(c Correction) error {
	if !IsUUID(c.Task) {
		return errors.New("invalid task UUID")
	}
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	return f.write(filepath.Join(f.repo, correctionDir, c.Task+"-"+strings.ToLower(rand.Text())+".yml"), data)
}

type phaseKey struct {
	uuid  string
	began int64
}

// readCorrections returns the newest correction of each phase. Files that
// cannot be read are ignored, like other files that somebody puts there.
func readCorrections(repo string) map[phaseKey]Correction {
	dir := filepath.Join(repo, correctionDir)
	entries, err := os.ReadDir(dir) // sorted by name
	if err != nil {
		return nil
	}
	corrections := map[phaseKey]Correction{}
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".yml") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var c Correction
		if yaml.Unmarshal(data, &c) != nil || !IsUUID(c.Task) {
			continue
		}
		key := phaseKey{c.Task, c.Began.Unix()}
		if old, ok := corrections[key]; !ok || !c.Made.Before(old.Made) {
			corrections[key] = c
		}
	}
	return corrections
}

// correctPhases applies the corrections and sorts the phases again.
func correctPhases(phases []Phase, corrections map[phaseKey]Correction) []Phase {
	for i := range phases {
		p := &phases[i]
		p.Began, p.Ended = p.Start, p.End
		c, ok := corrections[phaseKey{p.UUID, p.Start.Unix()}]
		if !ok || c.Restored {
			continue
		}
		start, end := p.Start, p.End
		if !c.Start.IsZero() {
			start = c.Start.Local()
		}
		if !c.End.IsZero() && !p.End.IsZero() {
			end = c.End.Local()
		}
		if !end.IsZero() && end.Before(start) {
			continue // e.g. only the start was corrected, and the task stopped before it
		}
		p.Start, p.End, p.Excluded, p.Corrected = start, end, c.Excluded, true
		p.Confirmed = c.Excluded || !c.End.IsZero()
	}
	slices.SortStableFunc(phases, func(a, b Phase) int { return a.Start.Compare(b.Start) })
	return phases
}
