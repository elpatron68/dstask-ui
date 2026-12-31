// Package source connects tasks with other services, such as issue trackers.
// Items are imported as tasks; only their completion is reported back.
package source

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Item is an entry of a service, such as an issue.
type Item struct {
	ID      string // never changes and is unique on the server
	Ref     string // how the provider addresses the item; may change
	URL     string // page of the item for the user
	Title   string
	Body    string // Markdown
	Project string
	Created time.Time
	Due     time.Time
	Done    bool
	List    string // name of the task list, shown instead of Ref
	// ReadOnly items follow the source, but are never changed there
	ReadOnly bool
	// Repeats means that a later due date is a new occurrence
	Repeats bool
}

// Provider is the connection to a service.
type Provider interface {
	// List returns all open items of the user. It must fail rather than return
	// an incomplete list.
	List(ctx context.Context) ([]Item, error)
	// Get returns the current state of known items, open or not. Items that no
	// longer exist or are not accessible are left out.
	Get(ctx context.Context, items []Item) ([]Item, error)
	// SetDone completes or reopens an item.
	SetDone(ctx context.Context, item Item, done bool) error
}

// Config is a source as set up by the user.
type Config struct {
	ID     string `yaml:"id"`
	Type   string `yaml:"type"`
	Server string `yaml:"server,omitempty"`
	User   string `yaml:"user,omitempty"` // only for types with NeedsUser, or the ID of the account
	Token  string `yaml:"token"`          // access token, password or permanent token of a login
	// Client is registered by the user, for types with a login page
	ClientID     string `yaml:"clientId,omitempty"`
	ClientSecret string `yaml:"clientSecret,omitempty"`
	// Fields are the settings of a plugin
	Fields map[string]string `yaml:"fields,omitempty"`
	// Certificate is the certificate of the server (PEM), if the user accepted
	// one that the computer does not trust
	Certificate string `yaml:"certificate,omitempty"`
	// Repos are repositories whose issues are all imported, not only those
	// assigned to the user
	Repos []string `yaml:"repos,omitempty"`
	// Close reports completed and reopened tasks to the source
	Close bool `yaml:"close"`
	// Confirmed is set when the user has seen the preview of the first import
	Confirmed bool `yaml:"confirmed"`
	Paused    bool `yaml:"paused,omitempty"`
}

// Type describes a kind of source for the setup form.
type Type struct {
	ID, Name, ServerHint, TokenHint string
	NeedsServer, NeedsUser          bool
	HasRepos                        bool // see Config.Repos
	// Servers are well-known servers, the first one is the default
	Servers   []string
	TokenPath string // page of a server for creating access tokens, if it is known
	Steps     []Step // to register a client, for types with a login page
	login     func() *oauth
	// Only for plugins
	Fields   []Field
	HelpURL  string
	ReadOnly bool // completed tasks cannot be reported
	open     func(Config) (Provider, error)
}

// Step is an instruction with a link.
type Step struct{ Text, Link, URL string }

// Types lists the available kinds of sources.
var Types = []Type{
	{ID: "github", Name: "GitHub", HasRepos: true, ServerHint: "Only for GitHub Enterprise, otherwise leave it empty.",
		TokenHint: "Under \"Repository access\", select your repositories; the permission for issues is already filled in. Note the expiration date.",
		Servers:   []string{"https://github.com"},
		TokenPath: "/settings/personal-access-tokens/new?name=dstask-web&description=Import+issues+as+tasks&issues=write", open: newGitHub},
	{ID: "gitlab", Name: "GitLab", HasRepos: true, ServerHint: "Only for your own GitLab server, otherwise leave it empty.",
		TokenHint: "The scope \"api\" is already filled in; it is needed for closing issues. Note the expiration date.",
		Servers:   []string{"https://gitlab.com"},
		TokenPath: "/-/user_settings/personal_access_tokens?name=dstask-web&description=Import+issues+as+tasks&scopes=api", open: newGitLab},
	{ID: "gitea", Name: "Gitea, Forgejo or Codeberg", ServerHint: "Such as https://codeberg.org.", NeedsServer: true, HasRepos: true,
		TokenHint: "Under \"Select permissions\", choose \"Read\" for repositories and \"Read and write\" for issues.",
		Servers:   []string{"https://codeberg.org", "https://gitea.com"},
		TokenPath: "/user/settings/applications", open: newGitea},
	{ID: "caldav", Name: "CalDAV: OpenTodo, Nextcloud Tasks and others", ServerHint: "Such as https://cloud.example.com.", NeedsServer: true, NeedsUser: true,
		TokenHint: "Create an app password for dstask-web. OpenTodo: Settings, Integrations, Calendars, CalDAV apps; the user name is your email address, and the owner has to switch CalDAV on there first. Nextcloud: Settings, Security.", open: newCalDAV},
	{ID: "google", Name: "Google Tasks", login: googleLogin, open: newGoogle, Steps: []Step{
		{"Create your own client with the Google account that contains your tasks. Select \"Desktop app\" and download the JSON file; this is only possible once.", "Google Cloud: personal mode", "https://console.cloud.google.com/auth/overview/personal"},
		{"Enable the Google Tasks API for the same project.", "Google Tasks API", "https://console.cloud.google.com/apis/library/tasks.googleapis.com"},
		{"Select the JSON file below. You then log in to Google in this browser.", "", ""},
	}},
}

// IsPlugin reports whether the type belongs to a plugin.
func (t Type) IsPlugin() bool { return strings.HasPrefix(t.ID, pluginPrefix) }

// HasSettings reports whether a plugin has fields that can be changed later.
func (t Type) HasSettings() bool {
	return slices.ContainsFunc(t.Fields, func(f Field) bool { return !f.Key })
}

// UsesToken reports whether the user enters a server and a token.
func (t Type) UsesToken() bool { return !t.HasLogin() && !t.IsPlugin() }

// TypeOf returns the type of a source, or nil.
func TypeOf(id string) *Type {
	for i := range Types {
		if Types[i].ID == id {
			return &Types[i]
		}
	}
	pluginsMu.RLock()
	defer pluginsMu.RUnlock()
	for _, t := range plugins {
		if t.ID == id {
			return &t
		}
	}
	return nil
}

// Open returns the connection to a source.
func (c Config) Open() (Provider, error) {
	t := TypeOf(c.Type)
	if t == nil {
		if name, ok := strings.CutPrefix(c.Type, pluginPrefix); ok {
			return nil, fmt.Errorf("the plugin %q is not available, see the log of the app", name)
		}
		return nil, fmt.Errorf("unknown source type %q", c.Type)
	}
	if t.IsPlugin() {
		return t.open(c)
	}
	if c.Token == "" {
		return nil, errors.New("the access token or password is missing")
	}
	if t.NeedsUser && c.User == "" {
		return nil, errors.New("the user name is missing")
	}
	return t.open(c)
}

// Name returns a name for the user, such as "codeberg.org".
func (c Config) Name() string {
	if u, err := url.Parse(c.Server); err == nil && u.Host != "" {
		return u.Host
	}
	if t := TypeOf(c.Type); t != nil {
		return t.Name
	}
	return c.Tag()
}

// Tag returns the tag of imported tasks.
func (c Config) Tag() string { return strings.TrimPrefix(c.Type, pluginPrefix) }

// TokenURL returns the page for creating an access token, or "".
func (c Config) TokenURL() string {
	t := TypeOf(c.Type)
	if t == nil || t.TokenPath == "" {
		return ""
	}
	if c.Server == "" {
		return t.Servers[0] + t.TokenPath
	}
	return c.Server + t.TokenPath
}

// Key identifies the service. It is the same on all computers of the user.
func (c Config) Key() string {
	if c.Type == "caldav" {
		// There are several addresses that lead to the same tasks
		if u, err := url.Parse(c.Server); err == nil {
			return c.Type + " " + u.Scheme + "://" + u.Host
		}
	}
	if c.Type == "google" || strings.HasPrefix(c.Type, pluginPrefix) {
		return c.Type + " " + c.User
	}
	return c.Type + " " + c.Server
}

// TaskUUID returns the UUID of the task for an item. It is always the same, so
// that computers with a common task repository do not import items twice.
func (c Config) TaskUUID(itemID string) string {
	h := sha1.Sum([]byte("dstask-web\x00" + c.Key() + "\x00" + itemID))
	h[6] = h[6]&0x0f | 0x50 // version 5
	h[8] = h[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

var (
	repoName      = regexp.MustCompile(`^[\w-][\w.-]*/[\w.-]+$`)
	gitlabProject = regexp.MustCompile(`^[\w-][\w.-]*(/[\w-][\w.-]*)+$`) // with subgroups
)

const maxRepos = 50

// ParseRepos returns the repositories in a text, which may also contain their
// addresses on the server.
func (c Config) ParseRepos(text string) ([]string, error) {
	server := c.Server
	if t := TypeOf(c.Type); server == "" && t != nil && len(t.Servers) > 0 {
		server = t.Servers[0]
	}
	pattern := repoName
	if c.Type == "gitlab" {
		pattern = gitlabProject
	}
	var repos []string
	seen := map[string]bool{}
	for _, repo := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }) {
		name := strings.TrimPrefix(repo, server+"/")
		if c.Type == "gitlab" {
			name, _, _ = strings.Cut(name, "/-/")
		}
		name = strings.TrimSuffix(strings.TrimSuffix(strings.TrimRight(name, "/"), "/issues"), ".git")
		if !pattern.MatchString(name) || strings.HasSuffix(name, "/.") || strings.HasSuffix(name, "/..") {
			return nil, fmt.Errorf("%q is not a repository, please enter it as owner/name", shorten(repo, 100))
		}
		if key := strings.ToLower(name); !seen[key] {
			seen[key] = true
			repos = append(repos, name)
		}
	}
	if len(repos) > maxRepos {
		return nil, fmt.Errorf("please enter at most %d repositories", maxRepos)
	}
	return repos, nil
}

// NormalizeServer checks the address of a server and returns it in the form
// that Config.Server expects. Tokens are only sent encrypted.
func NormalizeServer(server string) (string, error) {
	server = strings.TrimSpace(server)
	if server == "" {
		return "", nil
	}
	if !strings.Contains(server, "://") {
		server = "https://" + server
	}
	u, err := url.Parse(server)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("the server address is not valid")
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	if u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(u.Hostname())) {
		return "", errors.New("the server address must start with https://, because the token would be sent unencrypted otherwise")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

const (
	maxTitle = 500
	maxBody  = 20000
)

var (
	openCheckbox = regexp.MustCompile(`(?m)^(\s*(?:[-*+]|\d+[.)])\s+)\[ \]`)
	doneCheckbox = regexp.MustCompile(`(?m)^(\s*(?:[-*+]|\d+[.)])\s+)\[[xX]\]`)
	notInName    = regexp.MustCompile(`[^\p{L}\p{N}._/-]+`)
)

// clean makes the text of an item suitable for a task.
func (it Item) clean() Item {
	it.Title = shorten(strings.Join(strings.Fields(withoutControl(it.Title)), " "), maxTitle)
	if it.Title == "" {
		it.Title = "(no title)"
	}
	body := withoutControl(strings.ReplaceAll(it.Body, "\r\n", "\n"))
	// dstask refuses to complete a task with open checkboxes, but these belong
	// to the item
	body = doneCheckbox.ReplaceAllString(openCheckbox.ReplaceAllString(body, "$1☐"), "$1☑")
	body = strings.ReplaceAll(body, "- [ ] ", "- ☐ ") // dstask searches for exactly this text
	it.Body = shorten(strings.TrimSpace(body), maxBody)
	it.Project = strings.Trim(notInName.ReplaceAllString(strings.ToLower(it.Project), "-"), "-")
	return it
}

// withoutControl removes control characters except line breaks and tabs.
func withoutControl(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' && r != '\t' || r == 0x7f {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
}

func (it Item) notes() string {
	return strings.TrimSpace(it.URL + "\n\n" + it.Body)
}

func shorten(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}
