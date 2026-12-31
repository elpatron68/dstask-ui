package server

import (
	"crypto/rand"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxDrafts     = 5 // per user
	draftLifetime = time.Hour
)

const summaryMissing = "please enter a summary."

// draft is the input of a form that could not be saved.
type draft struct {
	token, page string
	form        url.Values
	created     time.Time
}

// draftStore keeps drafts in memory, so that the form can show the input again
// after the redirect.
type draftStore struct {
	mu     sync.Mutex
	byUser map[string][]draft
}

func (d *draftStore) add(username, page string, form url.Values) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.byUser == nil {
		d.byUser = map[string][]draft{}
	}
	now := time.Now()
	drafts := slices.DeleteFunc(d.byUser[username], func(old draft) bool { return now.Sub(old.created) > draftLifetime })
	if len(drafts) >= maxDrafts {
		drafts = slices.Delete(drafts, 0, len(drafts)-maxDrafts+1)
	}
	token := rand.Text()
	d.byUser[username] = append(drafts, draft{token, page, maps.Clone(form), now})
	return token
}

// get returns nil if there is no such draft of this user for the page.
func (d *draftStore) get(username, page, token string) url.Values {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, dr := range d.byUser[username] {
		if dr.token == token && dr.page == page && time.Since(dr.created) <= draftLifetime {
			return dr.form
		}
	}
	return nil
}

// formFailed shows an error on the page of a task or template form and keeps
// the input. The page must call fillForm.
func (s *Server) formFailed(w http.ResponseWriter, r *http.Request, username, page, message string) {
	token := s.drafts.add(username, page, r.PostForm)
	s.setFlash(w, "error", message)
	http.Redirect(w, r, page+"?draft="+token, http.StatusSeeOther)
}

// fillForm completes the data of a page with a task or template form: with the
// input of a failed attempt if there is one, otherwise with empty fields.
func (s *Server) fillForm(r *http.Request, username string, data map[string]any) {
	form := s.drafts.get(username, r.URL.Path, r.URL.Query().Get("draft"))
	set := func(key string, value any) {
		if _, exists := data[key]; form != nil || !exists {
			data[key] = value
		}
	}
	tags := map[string]bool{}
	for _, tag := range form["tagsExisting"] {
		tags[tag] = true
	}
	selected := strings.TrimSpace(form.Get("projectSelect"))
	project := selected
	if project == "" {
		project = form.Get("project")
	}
	set("Project", project)
	set("HasProjectInSelect", selected != "")
	set("ExistingTags", tags)
	set("SelectedTemplate", form.Get("template"))
	for key, field := range map[string]string{
		"Summary": "summary", "NewTags": "tags", "DueDate": "dueDate", "Due": "due", "Priority": "priority",
		"Notes": "notes", "MusicName": "music_name", "MusicURL": "music_url",
	} {
		set(key, form.Get(field))
	}
	if back := form.Get("return_to"); back != "" {
		data["Referer"] = localURL(r, back, "/open?html=1")
	}
}
