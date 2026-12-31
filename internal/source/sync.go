package source

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/elpatron68/dstask-ui/internal/dstask"
)

// ReportDelay is the time after which a completed task is reported to the
// source. Until then, the user can undo it without others noticing.
const ReportDelay = 30 * time.Second

// Syncer syncs the tasks of a user with a source. The rules:
//
//   - New open items become tasks, unless the task was removed before.
//   - Title and due date follow the source until they are changed in dstask.
//     Everything else belongs to the user.
//   - The next occurrence of a repeating item reopens its task.
//   - An Entry holds the latest state that both sides agreed on. The side that
//     differs from it has changed. If both have, they agree again, because an
//     item is either open or done.
type Syncer struct {
	Store    *Store
	Runner   *dstask.Runner
	Username string
	Config   Config
	Delay    time.Duration // see ReportDelay
}

// Result is what a sync changed, or would change.
type Result struct {
	// Titles and references, such as "Title (owner/name#1)"
	Created, Updated    []string
	Resolved, Reopened  []string // tasks that follow the source
	Closed, OpenedAgain []string // items that follow the task
	// Waiting is set if changes are to be reported after the delay
	Waiting bool
}

// Changed reports whether tasks were changed.
func (r Result) Changed() bool {
	return len(r.Created)+len(r.Updated)+len(r.Resolved)+len(r.Reopened) > 0
}

// Preview returns what the first sync would do, without changing anything.
func (s *Syncer) Preview(ctx context.Context) (Result, error) { return s.sync(ctx, true) }

// Sync syncs tasks and source. An error may concern single items only, so the
// result is valid in any case.
func (s *Syncer) Sync(ctx context.Context) (Result, error) { return s.sync(ctx, false) }

func (s *Syncer) sync(ctx context.Context, preview bool) (Result, error) {
	var result Result
	provider, err := s.Config.Open()
	if err != nil {
		return result, err
	}
	entries, err := s.Store.Entries(s.Username, s.Config)
	if err != nil {
		return result, err
	}
	listed, err := provider.List(ctx)
	if err != nil {
		return result, err
	}
	items := map[string]Item{}
	for _, it := range listed {
		if it.ID == "" {
			return result, errors.New("the source returned an item without ID")
		}
		items[it.ID] = it.clean()
	}

	// Known items that are not listed are done, no longer assigned, or gone
	var missing []Item
	err = s.Runner.ReadTaskFiles(s.Username, func(files *dstask.TaskFiles) error {
		for id, e := range entries {
			if _, ok := items[id]; ok {
				continue
			}
			task, err := files.Task(s.Config.TaskUUID(id))
			if err != nil {
				return err
			}
			if task != nil && !(e.Done && task.Resolved()) {
				missing = append(missing, Item{ID: id, Ref: e.Ref})
			}
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	if len(missing) > 0 {
		found, err := provider.Get(ctx, missing)
		if err != nil {
			return result, err
		}
		for _, it := range found {
			if _, known := entries[it.ID]; known {
				items[it.ID] = it.clean()
			}
		}
	}

	ids := make([]string, 0, len(items))
	for id := range items {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(a, b int) bool {
		x, y := items[ids[a]], items[ids[b]]
		if !x.Created.Equal(y.Created) {
			return x.Created.Before(y.Created)
		}
		return ids[a] < ids[b]
	})

	reportErr := s.report(ctx, provider, ids, items, entries, &result, preview)

	change := func(files *dstask.TaskFiles) error {
		for _, id := range ids {
			if err := s.apply(files, id, items[id], entries, &result, preview); err != nil {
				return err
			}
		}
		return nil
	}
	if preview {
		return result, errors.Join(reportErr, s.Runner.ReadTaskFiles(s.Username, change))
	}
	if _, err := s.Runner.ChangeTaskFiles(s.Username, "Import from "+s.Config.Name(), change); err != nil {
		// Changes in the source stay as they are and are recognized next time
		return Result{Closed: result.Closed, OpenedAgain: result.OpenedAgain}, errors.Join(reportErr, err)
	}
	return result, errors.Join(reportErr, s.Store.SaveEntries(s.Username, s.Config, entries))
}

// report tells the source about tasks that were completed or reopened.
func (s *Syncer) report(ctx context.Context, provider Provider, ids []string, items map[string]Item, entries map[string]Entry, result *Result, preview bool) error {
	if !s.Config.Close {
		return nil
	}
	type change struct {
		id   string
		done bool
	}
	var changes []change
	err := s.Runner.ReadTaskFiles(s.Username, func(files *dstask.TaskFiles) error {
		for _, id := range ids {
			task, err := files.Task(s.Config.TaskUUID(id))
			if err != nil {
				return err
			}
			if task == nil || items[id].ReadOnly {
				continue
			}
			agreed := items[id].Done // of a task imported by another computer
			if e, known := entries[id]; known {
				agreed = e.Done
			}
			if task.Resolved() == agreed || items[id].Done != agreed {
				continue
			}
			if !preview && time.Since(task.Changed) < s.Delay {
				result.Waiting = true
				continue
			}
			changes = append(changes, change{id, task.Resolved()})
		}
		return nil
	})
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range changes {
		it := items[c.id]
		if !preview {
			if err := provider.SetDone(ctx, it, c.done); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", it.label(it.Title), err))
				continue
			}
		}
		if c.done {
			result.Closed = append(result.Closed, it.label(it.Title))
		} else {
			result.OpenedAgain = append(result.OpenedAgain, it.label(it.Title))
		}
		if !preview {
			it.Done = c.done
			items[c.id] = it
		}
	}
	if len(errs) > 3 {
		errs = append(errs[:3], fmt.Errorf("and %d more", len(errs)-3))
	}
	return errors.Join(errs...)
}

// apply changes the task of an item, and the entry accordingly.
func (s *Syncer) apply(files *dstask.TaskFiles, id string, it Item, entries map[string]Entry, result *Result, preview bool) error {
	uuid := s.Config.TaskUUID(id)
	task, err := files.Task(uuid)
	if err != nil {
		return err
	}
	e, known := entries[id]
	if task == nil {
		if known || it.Done {
			return nil // removed by the user, or never imported
		}
		if existed, err := files.Existed(uuid); err != nil || existed {
			return err
		}
		result.Created = append(result.Created, it.label(it.Title))
		if preview {
			return nil
		}
		t := dstask.NewTask{UUID: uuid, Summary: it.Title, Notes: it.notes(), Tags: []string{s.Config.Tag()},
			Project: it.Project, Created: it.Created, Due: it.Due}
		if err := files.Create(t); err != nil {
			return err
		}
		entries[id] = Entry{Ref: it.Ref, URL: it.URL, Title: it.Title, Due: it.Due, ReadOnly: it.ReadOnly}
		return nil
	}
	if !known { // imported by another computer
		e = Entry{Title: it.Title, Due: it.Due, Done: it.Done}
	}

	// Unless the due date shows that another computer has already done it
	next := it.Repeats && !it.Done && task.Resolved() && it.Due.After(e.Due) && task.Due.Equal(e.Due)
	if it.Done != e.Done && it.Done != task.Resolved() || next {
		if it.Done {
			result.Resolved = append(result.Resolved, it.label(task.Summary))
		} else {
			result.Reopened = append(result.Reopened, it.label(task.Summary))
		}
		if !preview {
			if err := files.SetResolved(task, it.Done); err != nil {
				return err
			}
			if task, err = files.Task(uuid); err != nil {
				return err
			}
		}
	}
	summary, due := task.Summary, task.Due
	if it.Title != e.Title && task.Summary == e.Title {
		summary = it.Title
	}
	if !it.Due.Equal(e.Due) && task.Due.Equal(e.Due) {
		due = it.Due
	}
	if summary != task.Summary || !due.Equal(task.Due) {
		result.Updated = append(result.Updated, it.label(summary))
		if !preview {
			if err := files.Update(task, summary, due); err != nil {
				return err
			}
		}
	}
	if !preview {
		entries[id] = Entry{Ref: it.Ref, URL: it.URL, Title: it.Title, Due: it.Due, Done: it.Done, ReadOnly: it.ReadOnly}
	}
	return nil
}

func (it Item) label(title string) string {
	name := it.List
	if name == "" {
		name = it.Ref
	}
	if name == "" {
		return title
	}
	return title + " (" + name + ")"
}

// HasChanges reports whether tasks were completed or reopened since the latest
// sync, without connecting to the source.
func (s *Syncer) HasChanges() (bool, error) {
	entries, err := s.Store.Entries(s.Username, s.Config)
	if err != nil || !s.Config.Close {
		return false, err
	}
	changed := false
	err = s.Runner.ReadTaskFiles(s.Username, func(files *dstask.TaskFiles) error {
		for id, e := range entries {
			if e.ReadOnly {
				continue
			}
			task, err := files.Task(s.Config.TaskUUID(id))
			if err != nil {
				return err
			}
			changed = changed || task != nil && task.Resolved() != e.Done
		}
		return nil
	})
	return changed, err
}
