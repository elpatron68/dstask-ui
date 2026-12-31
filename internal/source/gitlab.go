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

// gitlab connects to the issues of GitLab. Item.Ref is the full reference, such
// as "group/subgroup/project#1".
type gitlab struct {
	api      apiClient
	projects []string
}

func newGitLab(c Config) (Provider, error) {
	server := c.Server
	if server == "" {
		server = "https://gitlab.com"
	}
	client, err := c.client(httpClient)
	if err != nil {
		return nil, err
	}
	return &gitlab{projects: c.Repos,
		api: apiClient{client: client, base: server + "/api/v4", header: map[string]string{"PRIVATE-TOKEN": c.Token}}}, nil
}

type gitlabIssue struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	State       string    `json:"state"`
	WebURL      string    `json:"web_url"`
	CreatedAt   time.Time `json:"created_at"`
	DueDate     string    `json:"due_date"`
	References  struct {
		Full string `json:"full"`
	} `json:"references"`
}

func (i gitlabIssue) item() (Item, error) {
	if _, err := gitlabPath(i.References.Full); err != nil || i.ID == 0 || i.State != "opened" && i.State != "closed" {
		return Item{}, errors.New("the server did not answer as expected, please check the address")
	}
	project, _, _ := strings.Cut(i.References.Full, "#")
	it := Item{ID: strconv.FormatInt(i.ID, 10), Ref: i.References.Full, Title: i.Title, Body: i.Description,
		Project: project[strings.LastIndex(project, "/")+1:], Created: i.CreatedAt, Done: i.State == "closed"}
	if strings.HasPrefix(i.WebURL, "https://") || strings.HasPrefix(i.WebURL, "http://") {
		it.URL = i.WebURL
	}
	if due, err := time.ParseInLocation("2006-01-02", i.DueDate, time.Local); err == nil {
		it.Due = due
	}
	return it, nil
}

// gitlabPath returns the path of an issue in the API.
func gitlabPath(ref string) (string, error) {
	project, number, _ := strings.Cut(ref, "#")
	if n, err := strconv.ParseInt(number, 10, 64); err != nil || n <= 0 || !strings.Contains(project, "/") {
		return "", fmt.Errorf("invalid issue %q", ref)
	}
	return "/projects/" + url.PathEscape(project) + "/issues/" + number, nil
}

func (g *gitlab) List(ctx context.Context) ([]Item, error) {
	var items []Item
	seen := map[string]bool{}
	list := func(path string) error {
		for page := 1; page <= maxPages; page++ {
			var issues []gitlabIssue
			if err := g.api.do(ctx, http.MethodGet, path+"state=opened&per_page=100&page="+strconv.Itoa(page), nil, &issues); err != nil {
				return err
			}
			if len(issues) == 0 {
				return nil
			}
			for _, i := range issues {
				it, err := i.item()
				if err != nil {
					return err
				}
				if !seen[it.ID] {
					seen[it.ID] = true
					items = append(items, it)
				}
			}
		}
		return errors.New("there are too many open issues")
	}
	if err := list("/issues?scope=assigned_to_me&"); err != nil {
		return nil, err
	}
	for _, project := range g.projects {
		if err := list("/projects/" + url.PathEscape(project) + "/issues?"); err != nil {
			return nil, fmt.Errorf("%s: %w", project, err)
		}
	}
	return items, nil
}

func (g *gitlab) Get(ctx context.Context, known []Item) ([]Item, error) {
	var items []Item
	for _, k := range known {
		path, err := gitlabPath(k.Ref)
		if err != nil {
			return nil, err
		}
		var issue gitlabIssue
		err = g.api.do(ctx, http.MethodGet, path, nil, &issue)
		if isStatus(err, http.StatusForbidden, http.StatusNotFound, http.StatusGone) {
			continue
		}
		if err != nil {
			return nil, err
		}
		it, err := issue.item()
		if err != nil {
			return nil, err
		}
		if it.ID == k.ID {
			items = append(items, it)
		}
	}
	return items, nil
}

func (g *gitlab) SetDone(ctx context.Context, item Item, done bool) error {
	path, err := gitlabPath(item.Ref)
	if err != nil {
		return err
	}
	event := "reopen"
	if done {
		event = "close"
	}
	var issue gitlabIssue
	if err := g.api.do(ctx, http.MethodPut, path, map[string]string{"state_event": event}, &issue); err != nil {
		return err
	}
	if (issue.State == "closed") != done {
		return errors.New("the server did not change the state of the issue")
	}
	return nil
}
