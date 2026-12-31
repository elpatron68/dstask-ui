package source

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// forge connects to the issues of GitHub or Gitea and its forks, whose APIs
// are nearly the same.
type forge struct {
	api      apiClient
	repos    []string
	assigned string // path of the open issues assigned to the user
	open     string // query for the open issues of a repository
	closed   map[string]string
}

func newGitHub(c Config) (Provider, error) {
	base := "https://api.github.com"
	if c.Server != "" && c.Server != "https://github.com" {
		base = c.Server + "/api/v3"
	}
	client, err := c.client(httpClient)
	if err != nil {
		return nil, err
	}
	return &forge{
		api: apiClient{client: client, base: base, header: map[string]string{
			"Authorization": "Bearer " + c.Token, "Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28"}},
		repos:    c.Repos,
		assigned: "/issues?filter=assigned&state=open&per_page=100",
		open:     "?state=open&per_page=100",
		closed:   map[string]string{"state": "closed", "state_reason": "completed"},
	}, nil
}

func newGitea(c Config) (Provider, error) {
	if c.Server == "" {
		return nil, errors.New("the server address is missing")
	}
	client, err := c.client(httpClient)
	if err != nil {
		return nil, err
	}
	return &forge{
		api:      apiClient{client: client, base: c.Server + "/api/v1", header: map[string]string{"Authorization": "token " + c.Token}},
		repos:    c.Repos,
		assigned: "/repos/issues/search?assigned=true&type=issues&state=open&limit=50",
		open:     "?type=issues&state=open&limit=50",
		closed:   map[string]string{"state": "closed"},
	}, nil
}

type forgeIssue struct {
	ID          int64      `json:"id"`
	Number      int64      `json:"number"`
	Title       string     `json:"title"`
	Body        string     `json:"body"`
	HTMLURL     string     `json:"html_url"`
	State       string     `json:"state"`
	CreatedAt   time.Time  `json:"created_at"`
	DueDate     *time.Time `json:"due_date"`
	PullRequest any        `json:"pull_request"`
	Repository  struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

func (i forgeIssue) item(repo string) (Item, error) {
	if i.ID == 0 || i.Number == 0 || i.State != "open" && i.State != "closed" || strings.Count(repo, "/") != 1 {
		return Item{}, errors.New("the server did not answer as expected, please check the address")
	}
	_, name, _ := strings.Cut(repo, "/")
	it := Item{ID: strconv.FormatInt(i.ID, 10), Ref: fmt.Sprintf("%s#%d", repo, i.Number), Title: i.Title, Body: i.Body,
		Project: name, Created: i.CreatedAt, Done: i.State == "closed"}
	if strings.HasPrefix(i.HTMLURL, "https://") || strings.HasPrefix(i.HTMLURL, "http://") {
		it.URL = i.HTMLURL
	}
	if i.DueDate != nil && !i.DueDate.IsZero() {
		// Only the day matters; Gitea sets the time to the end of the day
		y, m, d := i.DueDate.Date()
		it.Due = time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	}
	return it, nil
}

func (f *forge) List(ctx context.Context) ([]Item, error) {
	var items []Item
	seen := map[string]bool{}
	add := func(it Item) {
		// The pages shift if an issue is created meanwhile, and an issue of a
		// selected repository may also be assigned to the user
		if !seen[it.ID] {
			seen[it.ID] = true
			items = append(items, it)
		}
	}
	if err := f.list(ctx, f.assigned, "", add); err != nil {
		return nil, err
	}
	for _, repo := range f.repos {
		path, err := repoPath(repo)
		if err == nil {
			err = f.list(ctx, path+"/issues"+f.open, repo, add)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", repo, err)
		}
	}
	return items, nil
}

// list calls add for all issues of a list. repo is the repository, unless the
// issues contain it.
func (f *forge) list(ctx context.Context, path, repo string, add func(Item)) error {
	for page := 1; page <= maxPages; page++ {
		var issues []forgeIssue
		if err := f.api.do(ctx, http.MethodGet, path+"&page="+strconv.Itoa(page), nil, &issues); err != nil {
			return err
		}
		if len(issues) == 0 {
			return nil
		}
		for _, i := range issues {
			if i.PullRequest != nil {
				continue // GitHub lists them as issues, too
			}
			name := repo
			if name == "" {
				name = i.Repository.FullName
			}
			it, err := i.item(name)
			if err != nil {
				return err
			}
			add(it)
		}
	}
	return errors.New("there are too many open issues")
}

func repoPath(repo string) (string, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", fmt.Errorf("invalid repository %q", repo)
	}
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name), nil
}

func issuePath(ref string) (repo, path string, err error) {
	repo, number, _ := strings.Cut(ref, "#")
	path, err = repoPath(repo)
	if _, e := strconv.ParseInt(number, 10, 64); e != nil || err != nil {
		return "", "", fmt.Errorf("invalid issue %q", ref)
	}
	return repo, path + "/issues/" + number, nil
}

func (f *forge) Get(ctx context.Context, known []Item) ([]Item, error) {
	var items []Item
	for _, k := range known {
		repo, path, err := issuePath(k.Ref)
		if err != nil {
			return nil, err
		}
		var issue forgeIssue
		err = f.api.do(ctx, http.MethodGet, path, nil, &issue)
		if isStatus(err, http.StatusForbidden, http.StatusNotFound, http.StatusGone, http.StatusUnavailableForLegalReasons) {
			continue
		}
		if err != nil {
			return nil, err
		}
		it, err := issue.item(repo)
		if err != nil {
			return nil, err
		}
		if it.ID == k.ID { // else it was moved to another repository
			items = append(items, it)
		}
	}
	return items, nil
}

func (f *forge) SetDone(ctx context.Context, item Item, done bool) error {
	_, path, err := issuePath(item.Ref)
	if err != nil {
		return err
	}
	change := map[string]string{"state": "open"}
	if done {
		change = f.closed
	}
	var issue forgeIssue
	if err := f.api.do(ctx, http.MethodPatch, path, change, &issue); err != nil {
		return err
	}
	if (issue.State == "closed") != done {
		return errors.New("the server did not change the state of the issue")
	}
	return nil
}
