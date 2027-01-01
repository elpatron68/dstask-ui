package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/elpatron68/dstask-ui/internal/auth"
	applog "github.com/elpatron68/dstask-ui/internal/log"
	"github.com/elpatron68/dstask-ui/internal/source"
)

const (
	sourceInterval = 15 * time.Minute
	sourceTimeout  = 3 * time.Minute
	// sourceRetry is the time until the second attempt if a server cannot be
	// reached. After a restart of the computer, the app may be faster than the network.
	sourceRetry = time.Minute
)

// sourceSync syncs tasks with other services, see package source.
type sourceSync struct {
	store *source.Store
	delay time.Duration // see source.ReportDelay

	mu       sync.Mutex
	running  map[string]*sync.Mutex  // by user
	timers   map[string]*time.Timer  // by user
	statuses map[string]sourceStatus // by user and source ID
	failures map[string]string       // by user, not shown yet
	logins   map[string]func()       // by user, cancels a login that is not finished
}

// sourceStatus is the result of the latest sync of a source.
type sourceStatus struct {
	When   time.Time
	Error  string
	Result string
}

// UseDataDir enables sources and stores them in a directory.
func (s *Server) UseDataDir(dir string) {
	s.sources = &sourceSync{store: source.NewStore(dir), delay: source.ReportDelay, running: map[string]*sync.Mutex{},
		timers: map[string]*time.Timer{}, statuses: map[string]sourceStatus{}, failures: map[string]string{}, logins: map[string]func(){}}
}

// RunSources syncs the sources of all users regularly. It does not return.
func (s *Server) RunSources() {
	for {
		s.syncAllSources(time.Sleep)
	}
}

// syncAllSources syncs the sources of all users, tries those again that could
// not be reached, and waits until the next sync is due.
func (s *Server) syncAllSources(wait func(time.Duration)) {
	users, err := s.sources.store.Users()
	if err != nil {
		applog.Warnf("reading the sources failed: %v", err)
	}
	unreachable := map[string][]string{} // source IDs by user
	for _, username := range users {
		if ids := s.syncSources(username, false); len(ids) > 0 {
			unreachable[username] = ids
		}
	}
	if len(unreachable) == 0 {
		wait(sourceInterval)
		return
	}
	wait(sourceRetry)
	for username, ids := range unreachable {
		for _, id := range ids {
			_, _ = s.syncSource(username, id)
		}
	}
	wait(sourceInterval - sourceRetry)
}

// isUnreachable reports whether there was no connection to the server at all.
func isUnreachable(err error) bool {
	var dns *net.DNSError
	var op *net.OpError
	return errors.As(err, &dns) || errors.As(err, &op) && op.Op == "dial"
}

// lock keeps two syncs of a user from running at the same time.
func (y *sourceSync) lock(username string) (unlock func()) {
	y.mu.Lock()
	mu := y.running[username]
	if mu == nil {
		mu = &sync.Mutex{}
		y.running[username] = mu
	}
	y.mu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func (s *Server) syncer(username string, c source.Config) *source.Syncer {
	s.sources.mu.Lock()
	delay := s.sources.delay
	s.sources.mu.Unlock()
	return &source.Syncer{Store: s.sources.store, Runner: s.runner, Username: username, Config: c, Delay: delay}
}

// syncSources syncs the active sources of a user. After changes of tasks, only
// sources that have to be told about them are synced.
func (s *Server) syncSources(username string, onlyChanged bool) (unreachable []string) {
	configs, err := s.sources.store.Sources(username)
	if err != nil {
		applog.Warnf("reading the sources of %s failed: %v", username, err)
		return nil
	}
	for _, c := range configs {
		if !c.Confirmed || c.Paused {
			continue
		}
		if onlyChanged {
			if changed, err := s.syncer(username, c).HasChanges(); err != nil {
				applog.Warnf("checking the tasks from %s failed for %s: %v", c.Name(), username, err)
				continue
			} else if !changed {
				continue
			}
		}
		if _, err := s.syncSource(username, c.ID); isUnreachable(err) {
			unreachable = append(unreachable, c.ID)
		}
	}
	return unreachable
}

// syncSource syncs one source and remembers the result.
func (s *Server) syncSource(username, id string) (string, error) {
	y := s.sources
	defer y.lock(username)()
	// The source may have been changed while another sync was running
	c, err := s.sourceConfig(username, id)
	if err != nil {
		return "", err
	}
	if !c.Confirmed || c.Paused {
		return "", errors.New("the source is not active")
	}
	ctx, cancel := context.WithTimeout(context.Background(), sourceTimeout)
	defer cancel()
	result, err := s.syncer(username, c).Sync(ctx)
	text := describeResult(result, false)
	if err != nil {
		applog.Warnf("sync with %s failed for %s: %v", c.Name(), username, err)
	} else {
		applog.Infof("sync with %s for %s: %s", c.Name(), username, text)
	}
	if result.Changed() {
		s.syncRepo(username)
	}
	if result.Waiting {
		s.sourcesChanged(username)
	}

	y.mu.Lock()
	defer y.mu.Unlock()
	key := username + "\x00" + id
	status := sourceStatus{When: time.Now(), Result: text}
	failure := "Sync with " + c.Name() + " failed: "
	if err == nil && strings.HasPrefix(y.failures[username], failure) {
		delete(y.failures, username) // it works again before the user has seen it
	}
	if err != nil {
		status.Error = truncate(err.Error(), 500)
		if y.statuses[key].Error == "" { // report it once, until it works again
			y.failures[username] = failure + status.Error
		}
	}
	y.statuses[key] = status
	return text, err
}

// sourcesChanged reports completed tasks to their source after a while. Call it
// after changes of tasks.
func (s *Server) sourcesChanged(username string) {
	y := s.sources
	if y == nil || username == "" {
		return
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.timers[username] != nil {
		return // further changes must not delay it; those too recent wait for the next one
	}
	y.timers[username] = time.AfterFunc(y.delay+time.Second, func() {
		y.mu.Lock()
		delete(y.timers, username)
		y.mu.Unlock()
		s.syncSources(username, true)
	})
}

// takeSourceFailure returns a failure of a background sync once, or "".
func (s *Server) takeSourceFailure(username string) string {
	if s.sources == nil {
		return ""
	}
	s.sources.mu.Lock()
	defer s.sources.mu.Unlock()
	message := s.sources.failures[username]
	delete(s.sources.failures, username)
	return message
}

func (s *Server) sourceConfig(username, id string) (source.Config, error) {
	configs, err := s.sources.store.Sources(username)
	if err != nil {
		return source.Config{}, err
	}
	for _, c := range configs {
		if c.ID == id {
			return c, nil
		}
	}
	return source.Config{}, errors.New("this source does not exist")
}

// changeSource changes one source; change returns false to remove it.
func (s *Server) changeSource(username, id string, change func(*source.Config) bool) error {
	return s.sources.store.Change(username, func(configs []source.Config) ([]source.Config, error) {
		for i := range configs {
			if configs[i].ID == id {
				if !change(&configs[i]) {
					configs = slices.Delete(configs, i, i+1)
				}
				return configs, nil
			}
		}
		return nil, errors.New("this source does not exist")
	})
}

// sourceLink returns the source and page of the item that a task belongs to.
func (s *Server) sourceLink(username, uuid string) (name, link string) {
	if s.sources == nil || uuid == "" {
		return "", ""
	}
	configs, _ := s.sources.store.Sources(username)
	for _, c := range configs {
		entries, _ := s.sources.store.Entries(username, c)
		for id, e := range entries {
			if c.TaskUUID(id) == uuid {
				if u, err := url.Parse(e.URL); err == nil && c.Type == "caldav" {
					return u.Host, e.URL // the link of a task may lead anywhere
				}
				return c.Name(), e.URL
			}
		}
	}
	return "", ""
}

// ownTasks is the source filter for tasks that no source has imported.
const ownTasks = "none"

// sourceNames returns the sources for the filter of the task lists. Equal
// names, such as those of two Google accounts, are numbered.
func (s *Server) sourceNames(username string) (options [][2]string) {
	if s.sources == nil {
		return nil
	}
	configs, _ := s.sources.store.Sources(username)
	count := map[string]int{}
	for _, c := range configs {
		if !c.Confirmed {
			continue
		}
		name := c.Name()
		if count[name]++; count[name] > 1 {
			name = fmt.Sprintf("%s (%d)", name, count[name])
		}
		options = append(options, [2]string{c.ID, name})
	}
	return options
}

// filterSource keeps the tasks of a source, or those of none (ownTasks). A
// source that does not exist (anymore) does not filter.
func (s *Server) filterSource(username, id string, rows []map[string]string) []map[string]string {
	if s.sources == nil || id == "" {
		return rows
	}
	configs, _ := s.sources.store.Sources(username)
	found, uuids := id == ownTasks, map[string]bool{}
	for _, c := range configs {
		if id != ownTasks && c.ID != id {
			continue
		}
		found = true
		entries, err := s.sources.store.Entries(username, c)
		if err != nil {
			applog.Warnf("reading the tasks from %s failed for %s: %v", c.Name(), username, err)
		}
		for item := range entries {
			uuids[c.TaskUUID(item)] = true
		}
	}
	if !found {
		return rows
	}
	return slices.DeleteFunc(rows, func(row map[string]string) bool { return uuids[row["uuid"]] == (id == ownTasks) })
}

func describeResult(r source.Result, preview bool) string {
	var parts []string
	add := func(titles []string, done, planned string) {
		if n := len(titles); n > 0 {
			noun, text := "tasks", done
			if n == 1 {
				noun = "task"
			}
			if preview {
				text = planned
			}
			parts = append(parts, fmt.Sprintf("%d %s %s", n, noun, text))
		}
	}
	add(r.Created, "added", "will be added")
	add(r.Updated, "updated", "will be updated")
	add(r.Resolved, "completed", "will be completed")
	add(r.Reopened, "reopened", "will be reopened")
	add(r.Closed, "closed in the source", "will be closed in the source")
	add(r.OpenedAgain, "reopened in the source", "will be reopened in the source")
	if len(parts) == 0 {
		return "no changes"
	}
	return strings.Join(parts, ", ")
}

func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	username, _ := auth.UsernameFromRequest(r)
	if s.sources == nil {
		http.Error(w, "sources are not available", http.StatusNotFound)
		return
	}
	id, action, _ := strings.Cut(strings.Trim(strings.TrimPrefix(r.URL.Path, "/sources"), "/"), "/")
	switch {
	case r.Method == http.MethodGet && id == "":
		s.showSources(w, r, username)
	case r.Method == http.MethodGet && action == "preview":
		s.showSourcePreview(w, r, username, id)
	case r.Method == http.MethodGet:
		http.NotFound(w, r)
	case r.Method != http.MethodPost:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	case id == "":
		s.addSource(w, r, username)
	default:
		s.sourceAction(w, r, username, id, action)
	}
}

func (s *Server) addSource(w http.ResponseWriter, r *http.Request, username string) {
	fail := func(err error) {
		s.setFlash(w, "error", "The source was not added: "+err.Error())
		http.Redirect(w, r, "/sources", http.StatusSeeOther)
	}
	t := source.TypeOf(r.PostFormValue("type"))
	if t == nil {
		fail(errors.New("please select a type"))
		return
	}
	server, err := source.NormalizeServer(r.PostFormValue("server"))
	if err != nil {
		fail(err)
		return
	}
	if !t.UsesToken() {
		server = ""
	}
	if server == "" && t.NeedsServer {
		fail(errors.New("please enter the server address"))
		return
	}
	if t.ID == "github" && server == "https://api.github.com" || len(t.Servers) > 0 && !t.NeedsServer && server == t.Servers[0] {
		server = ""
	}
	random := make([]byte, 6)
	if _, err := rand.Read(random); err != nil {
		fail(err)
		return
	}
	c := source.Config{ID: hex.EncodeToString(random), Type: t.ID, Server: server,
		User: strings.TrimSpace(r.PostFormValue("user")), Token: strings.TrimSpace(r.PostFormValue("token")), Close: r.PostFormValue("close") != ""}
	if !t.NeedsUser {
		c.User = ""
	}
	if t.HasRepos {
		if c.Repos, err = c.ParseRepos(r.PostFormValue("repos")); err != nil {
			fail(err)
			return
		}
	}
	if t.IsPlugin() {
		c.Token = ""
		if err := c.SetFields(func(id string) string { return r.PostFormValue("field-" + t.ID + "-" + id) }); err != nil {
			fail(err)
			return
		}
	}
	if t.HasLogin() {
		c.Token = ""
		if err = c.ParseClient(r.PostFormValue("client")); err == nil {
			err = s.startLogin(w, r, username, c)
		}
		if err != nil {
			fail(err)
		}
		return
	}
	if t.UsesToken() && r.PostFormValue("accept") != "" {
		err = acceptCertificate(r.Context(), &c)
	} else if err = checkSource(r.Context(), c); isUntrusted(err) {
		err = fmt.Errorf("%w. If this is your own server, select \"Accept a self-signed certificate\"", err)
	}
	if err != nil {
		fail(err)
		return
	}
	if err := s.saveNewSource(username, c); err != nil {
		fail(err)
		return
	}
	http.Redirect(w, r, "/sources/"+c.ID+"/preview", http.StatusSeeOther)
}

func (s *Server) saveNewSource(username string, c source.Config) error {
	return s.sources.store.Change(username, func(configs []source.Config) ([]source.Config, error) {
		for _, other := range configs {
			if other.Key() == c.Key() {
				return nil, fmt.Errorf("%s is already set up", c.Name())
			}
		}
		return append(configs, c), nil
	})
}

// checkSource reports whether the source answers with this token.
func checkSource(ctx context.Context, c source.Config) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	provider, err := c.Open()
	if err == nil {
		_, err = provider.List(ctx)
	}
	return err
}

func isUntrusted(err error) bool {
	var untrusted *source.UntrustedError
	return errors.As(err, &untrusted)
}

// acceptCertificate checks the source and accepts the current certificate of
// its server, if the computer does not trust it anyway.
func acceptCertificate(ctx context.Context, c *source.Config) error {
	c.Certificate = ""
	err := checkSource(ctx, *c)
	var untrusted *source.UntrustedError
	if errors.As(err, &untrusted) {
		c.Certificate = untrusted.PEM()
		err = checkSource(ctx, *c)
	}
	return err
}

func (s *Server) sourceAction(w http.ResponseWriter, r *http.Request, username, id, action string) {
	c, err := s.sourceConfig(username, id)
	message := ""
	change := func(text string, f func(*source.Config) bool) {
		message = text
		err = s.changeSource(username, id, f)
	}
	if err == nil {
		switch action {
		case "confirm":
			var repos []string
			if repos, err = c.ParseRepos(r.PostFormValue("repos")); err != nil {
				break
			}
			change("", func(c *source.Config) bool { c.Confirmed, c.Repos = true, repos; return true })
			if c.Paused {
				message = "Saved. The source is paused."
			} else if err == nil {
				message, err = s.syncSource(username, id)
			}
		case "sync":
			message, err = s.syncSource(username, id)
		case "pause":
			change("Paused.", func(c *source.Config) bool { c.Paused = true; return true })
		case "resume":
			change("Resumed.", func(c *source.Config) bool { c.Paused = false; return true })
		case "close":
			on := r.PostFormValue("close") != ""
			text := "Completed tasks stay open in the source."
			if on {
				text = "Completed tasks are closed in the source."
			}
			change(text, func(c *source.Config) bool { c.Close = on; return true })
		case "login":
			if err = s.startLogin(w, r, username, c); err == nil {
				return
			}
		case "token":
			if t := source.TypeOf(c.Type); t != nil && !t.UsesToken() {
				http.NotFound(w, r)
				return
			}
			c.Token = strings.TrimSpace(r.PostFormValue("token"))
			if err = checkSource(r.Context(), c); err == nil {
				change("The new token or password works.", func(old *source.Config) bool { old.Token = c.Token; return true })
			}
		case "fields":
			if err = c.SetFields(func(id string) string { return r.PostFormValue("field-" + c.Type + "-" + id) }); err == nil {
				err = checkSource(r.Context(), c)
			}
			if err == nil {
				change("The new settings work.", func(old *source.Config) bool { old.Fields = c.Fields; return true })
			}
		case "certificate":
			if err = acceptCertificate(r.Context(), &c); err == nil {
				text := "The computer trusts the certificate."
				if c.Certificate != "" {
					text = "Accepted the certificate " + c.CertificateInfo() + "."
				}
				change(text, func(old *source.Config) bool { old.Certificate = c.Certificate; return true })
			}
		case "remove":
			change("Source removed. Its tasks are kept.", func(*source.Config) bool { return false })
		default:
			http.NotFound(w, r)
			return
		}
	}
	if err != nil {
		s.takeSourceFailure(username) // it is shown right now
		s.setFlash(w, "error", c.Name()+": "+err.Error())
	} else {
		s.setFlash(w, "success", c.Name()+": "+message)
	}
	http.Redirect(w, r, "/sources", http.StatusSeeOther)
}

type sourceRow struct {
	source.Config
	Kind   source.Type
	Label  string
	Status sourceStatus
	Synced string
}

func (s *Server) showSources(w http.ResponseWriter, r *http.Request, username string) {
	configs, err := s.sources.store.Sources(username)
	if err != nil {
		http.Error(w, "reading the sources failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	var rows []sourceRow
	s.sources.mu.Lock()
	for _, c := range configs {
		row := sourceRow{Config: c, Label: c.Type, Status: s.sources.statuses[username+"\x00"+c.ID]}
		if t := source.TypeOf(c.Type); t != nil {
			row.Kind, row.Label = *t, t.Name
		}
		if !row.Status.When.IsZero() {
			row.Synced = row.Status.When.Format("2006-01-02 15:04")
		}
		rows = append(rows, row)
	}
	s.sources.mu.Unlock()
	s.renderSources(w, r, username, sourcesTemplate, map[string]any{"Rows": rows, "Types": source.AllTypes()})
}

func (s *Server) showSourcePreview(w http.ResponseWriter, r *http.Request, username, id string) {
	c, err := s.sourceConfig(username, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	data := map[string]any{}
	// Another selection of repositories is only saved with the confirmation
	if r.URL.Query().Has("repos") {
		c.Repos, err = c.ParseRepos(r.URL.Query().Get("repos"))
	}
	data["Source"], data["Repos"] = c, strings.Join(c.Repos, " ")
	if t := source.TypeOf(c.Type); t != nil {
		data["Kind"] = *t
	} else {
		data["Kind"] = source.Type{}
	}
	var result source.Result
	if err == nil {
		result, err = s.syncer(username, c).Preview(ctx)
	}
	if err != nil {
		data["Error"] = err.Error()
	} else {
		data["Summary"] = describeResult(result, true)
		var groups []map[string]any
		add := func(label string, titles []string) {
			if len(titles) > 0 {
				more := max(len(titles)-20, 0)
				groups = append(groups, map[string]any{"Label": label, "Titles": titles[:len(titles)-more], "More": more})
			}
		}
		add("New tasks", result.Created)
		add("Tasks to be updated", result.Updated)
		add("Tasks to be completed", result.Resolved)
		add("Tasks to be reopened", result.Reopened)
		add("To be closed in the source", result.Closed)
		add("To be reopened in the source", result.OpenedAgain)
		data["Groups"] = groups
	}
	s.renderSources(w, r, username, sourcePreviewTemplate, data)
}

func (s *Server) renderSources(w http.ResponseWriter, r *http.Request, username, content string, data map[string]any) {
	t := s.page(r)
	template.Must(t.New("content").Parse(content))
	data["Active"], data["Flash"] = "sources", s.getFlash(r)
	data["ShowCmdLog"], data["CmdEntries"], data["MoreURL"], data["CanShowMore"], data["ReturnURL"] = s.footerData(r, username)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		applog.Warnf("rendering the sources failed: %v", err)
	}
}

const sourcesTemplate = `<h2>Sources</h2>
<p>Import open issues and the tasks of other apps as tasks. They are checked every 15 minutes.</p>
{{range $row := .Rows}}<section class="source" style="border:1px solid var(--border);border-radius:6px;padding:12px;margin:12px 0;">
<h3 style="margin-top:0">{{.Name}}{{if ne .Name .Label}} <small>({{.Label}})</small>{{end}}{{if .Paused}} – paused{{end}}</h3>
{{if not .Confirmed}}<div class="flash warning">Not active yet, so nothing is synced. Check the preview and activate the source there.</div>
{{else if .Status.Error}}<div class="flash error">{{.Synced}}: {{.Status.Error}}</div>
{{else if .Synced}}<p>Latest sync: {{.Synced}}, {{.Status.Result}}</p>{{else}}<p>Not synced since the app was started.</p>{{end}}
<div style="display:flex;flex-wrap:wrap;gap:8px;align-items:center">
{{if not .Confirmed}}<form method="get" action="/sources/{{.ID}}/preview"><button type="submit">Show preview and activate</button></form>{{end}}
{{if and .Confirmed (not .Paused)}}<form method="post" action="/sources/{{.ID}}/sync"><button type="submit">Sync now</button></form>{{end}}
{{if .Confirmed}}<form method="post" action="/sources/{{.ID}}/{{if .Paused}}resume{{else}}pause{{end}}"><button type="submit">{{if .Paused}}Resume{{else}}Pause{{end}}</button></form>{{end}}
<form method="post" action="/sources/{{.ID}}/remove" onsubmit="return confirm('Remove this source? Its tasks are kept.')"><button type="submit">Remove</button></form>
</div>
{{if .Kind.HasRepos}}<form method="get" action="/sources/{{.ID}}/preview" style="margin-top:8px"><label>All issues of these repositories: <input name="repos" size="40" value="{{range $i, $r := .Repos}}{{if $i}} {{end}}{{$r}}{{end}}" placeholder="owner/name, owner/name" autocomplete="off"></label> <button type="submit">Preview</button></form>{{end}}
{{if not .Kind.ReadOnly}}<form method="post" action="/sources/{{.ID}}/close" style="margin-top:8px"><label><input type="checkbox" name="close" value="1" {{if .Close}}checked{{end}}> When I complete a task, complete it in the source, too</label> <button type="submit">Save</button></form>{{end}}
{{with .CertificateInfo}}<details style="margin-top:8px"><summary>Accepted certificate</summary><p style="overflow-wrap:anywhere">{{.}}</p>
<form method="post" action="/sources/{{$row.ID}}/certificate" onsubmit="return confirm('Accept the current certificate of this server? Only do this if you know that it was renewed.')"><button type="submit">Accept the current certificate</button></form></details>{{end}}
{{if .Kind.HasLogin}}<form method="post" action="/sources/{{.ID}}/login" target="_self" style="margin-top:8px"><button type="submit">Log in again</button> <small>Only necessary if the login has expired or was revoked.</small></form>
{{else if .Kind.IsPlugin}}{{if .Kind.Fields}}<details style="margin-top:8px"><summary>Settings</summary>
<form method="post" action="/sources/{{.ID}}/fields">{{range .Kind.Fields}}{{if .Key}}<p>{{.Label}}: {{index $row.Fields .ID}}</p>{{else}}<div><label>{{.Label}}:<br><input {{if .Secret}}type="password" placeholder="unchanged"{{else}}value="{{index $row.Fields .ID}}"{{if .Required}} required{{end}}{{end}} name="field-{{$row.Type}}-{{.ID}}" size="40" autocomplete="off"></label></div>{{end}}{{end}}
{{if .Kind.HasSettings}}<button type="submit">Save</button>{{end}}</form></details>{{end}}
{{else if .Kind.ID}}<details style="margin-top:8px"><summary>Replace access token or password</summary>
<form method="post" action="/sources/{{.ID}}/token"><input type="password" name="token" required autocomplete="off" aria-label="New access token or password"> <button type="submit">Save</button></form>
<p>{{with .TokenURL}}<a href="{{.}}" target="_blank" rel="noopener noreferrer">Create a token</a>{{end}}</p></details>{{end}}
</section>{{end}}
<h3>Add source</h3>
<form method="post" action="/sources" id="add-source">
<div><label>Type:<br><select name="type">{{range .Types}}<option value="{{.ID}}">{{.Name}}</option>{{end}}</select></label></div>
<div data-types="{{range .Types}}{{if .UsesToken}}{{.ID}} {{end}}{{end}}"><label>Server:<br><input name="server" size="40" autocomplete="off" placeholder="https://"></label></div>
<div data-types="{{range .Types}}{{if .NeedsUser}}{{.ID}} {{end}}{{end}}"><label>User name:<br><input name="user" size="40" autocomplete="off"></label></div>
<div data-types="{{range .Types}}{{if .UsesToken}}{{.ID}} {{end}}{{end}}"><label>Access token or app password:<br><input type="password" name="token" size="40" required autocomplete="off"></label></div>
<div data-types="{{range .Types}}{{if .HasRepos}}{{.ID}} {{end}}{{end}}"><label>Also import all issues of these repositories, not only yours (optional):<br><input name="repos" size="40" autocomplete="off" placeholder="owner/name, owner/name"></label></div>
{{range .Types}}{{$type := .}}<div class="source-help" data-type="{{.ID}}" data-path="{{.TokenPath}}" style="margin:8px 0;padding:8px 12px;border-left:3px solid var(--accent);background:var(--subtle)">
<strong>{{.Name}}</strong><br>{{if .Steps}}<ol style="margin:4px 0;padding-left:20px">{{range .Steps}}<li>{{.Text}}{{if .URL}} <a href="{{.URL}}" target="_blank" rel="noopener noreferrer">{{.Link}}</a>{{end}}</li>{{end}}</ol>{{else if .ServerHint}}Server: {{.ServerHint}}<br>{{end}}
{{if .TokenPath}}Create a token: {{range $i, $server := .Servers}}{{if $i}} · {{end}}<a href="{{$server}}{{$type.TokenPath}}" target="_blank" rel="noopener noreferrer">{{$server}}</a>{{end}}<span class="own" hidden> · <a target="_blank" rel="noopener noreferrer"></a></span><br>{{end}}
{{.TokenHint}}{{with .HelpURL}} <a href="{{.}}" target="_blank" rel="noopener noreferrer">{{.}}</a>{{end}}{{if .IsPlugin}}<br><small>This is a plugin, not a part of dstask-web. It receives what you enter here.</small>{{end}}</div>{{end}}
{{range .Types}}{{if .Fields}}{{$type := .}}<div data-types="{{.ID}}">{{range .Fields}}<div><label>{{.Label}}{{if not .Required}} (optional){{end}}:<br><input {{if .Secret}}type="password" {{end}}name="field-{{$type.ID}}-{{.ID}}" size="40" {{if .Required}}required {{end}}autocomplete="off"></label></div>{{end}}</div>{{end}}{{end}}
<div data-types="{{range .Types}}{{if .HasLogin}}{{.ID}} {{end}}{{end}}" data-login><label>JSON file of your client: <input type="file" id="client-file" accept=".json,application/json"></label><br>
<label>or its content:<br><textarea name="client" rows="3" cols="60" required autocomplete="off" spellcheck="false"></textarea></label></div>
<p><small>Tokens and passwords are stored on this computer only, in <code>~/.dstask-ui/sources.yaml</code>.</small></p>
<div><label><input type="checkbox" name="close" value="1" checked> When I complete a task, complete it in the source, too (closes issues)</label></div>
<div data-types="{{range .Types}}{{if .UsesToken}}{{.ID}} {{end}}{{end}}"><label><input type="checkbox" name="accept" value="1"> Accept a self-signed certificate (only for your own servers)</label></div>
<div style="margin-top:8px"><button type="submit">Connect and show preview</button></div>
</form>
<script>
(function(){
  // Shows the help for the selected type, with a link to the entered server
  const form = document.getElementById('add-source');
  const update = ()=>{
    let server = form.server.value.trim();
    if (server && !server.includes('://')) server = 'https://' + server;
    let url = null;
    try { url = new URL(server); } catch (e) {}
    form.querySelectorAll('[data-types]').forEach(field=>{
      field.hidden = !field.dataset.types.split(' ').includes(form.type.value);
      // A required field that is not visible would block the form
      field.querySelectorAll('input,textarea').forEach(input=>{ input.disabled = field.hidden; });
    });
    // A login leaves this site, which the script in navigation.go cannot follow
    if (form.querySelector('[data-login]').hidden) form.removeAttribute('target'); else form.target = '_self';
    document.querySelectorAll('.source-help').forEach(help=>{
      help.hidden = help.dataset.type !== form.type.value;
      const own = help.querySelector('.own');
      if (!own) return;
      const link = own.querySelector('a');
      const base = url && /^https?:$/.test(url.protocol) && url.hostname ? url.origin + url.pathname.replace(/\/+$/, '') : '';
      own.hidden = !base || Array.from(help.querySelectorAll('a')).some(a=>a !== link && a.textContent === base);
      if (base) { link.href = base + help.dataset.path; link.textContent = base; }
    });
  };
  document.getElementById('client-file').addEventListener('change', async e=>{
    if (e.target.files.length) form.client.value = await e.target.files[0].text();
  });
  form.addEventListener('input', update);
  update();
})();
</script>`

const sourcePreviewTemplate = `<h2>Preview: {{.Source.Name}}</h2>
{{if .Error}}<div class="flash error">{{.Error}}</div>
<p><a href="/sources">Back</a></p>
{{else}}<p>{{if .Kind.HasRepos}}Issues assigned to you{{range .Source.Repos}}, and all of <strong>{{.}}</strong>{{end}}.{{else if .Kind.IsPlugin}}Open tasks from the plugin.{{else}}Open tasks of all your lists.{{end}}</p>
{{with .Source.CertificateInfo}}<div class="flash warning" style="overflow-wrap:anywhere">This computer does not trust the certificate of the server. Compare it with the one that your browser shows for the server: {{.}}</div>{{end}}
{{if .Groups}}<p>Nothing has been changed yet: <strong>{{.Summary}}</strong>.</p>
{{else if .Source.Confirmed}}<p><strong>There is nothing new to import at the moment.</strong></p>
{{else}}<p><strong>There is nothing to import at the moment.</strong> {{if .Kind.HasRepos}}No open issue is assigned to you, or the token does not cover its repository. {{else}}There are no open tasks. {{end}}Activate the source anyway to import them as soon as there are any.</p>{{end}}
{{range .Groups}}<h3>{{.Label}}</h3><ul>{{range .Titles}}<li>{{.}}</li>{{end}}{{if .More}}<li>and {{.More}} more</li>{{end}}</ul>{{end}}
{{if .Kind.ReadOnly}}<p>Completing these tasks does not change the source.</p>{{else if .Source.Close}}<p>When you complete one of these tasks, {{if .Kind.HasRepos}}its issue is closed about 30 seconds later. Others may see that.{{else}}it is completed in the source about 30 seconds later.{{if not .Kind.HasLogin}} This does not apply to repeating tasks and read-only lists: they are only imported.{{end}}{{end}}</p>{{end}}
<div style="display:flex;gap:8px"><form method="post" action="/sources/{{.Source.ID}}/confirm"><input type="hidden" name="repos" value="{{.Repos}}"><button type="submit">{{if .Source.Confirmed}}Save and sync{{else if .Groups}}Import and activate{{else}}Activate{{end}}</button></form>
{{if .Source.Confirmed}}<form method="get" action="/sources"><button type="submit">Cancel</button></form>
{{else}}<form method="post" action="/sources/{{.Source.ID}}/remove"><button type="submit">Cancel</button></form>{{end}}</div>{{end}}`
