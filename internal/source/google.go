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

// googleTest is the address of a simulated service, see UseGoogleServer.
var googleTest string

// UseGoogleServer makes tests use a simulated service. It returns a function
// that restores the real one.
func UseGoogleServer(address string) (restore func()) {
	googleTest = address
	return func() { googleTest = "" }
}

func googleAPI(accessToken string) apiClient {
	base := "https://tasks.googleapis.com"
	if googleTest != "" {
		base = googleTest
	}
	return apiClient{client: httpClient, base: base + "/tasks/v1", header: map[string]string{"Authorization": "Bearer " + accessToken}}
}

func googleLogin() *oauth {
	o := &oauth{authURL: "https://accounts.google.com/o/oauth2/v2/auth", tokenURL: "https://oauth2.googleapis.com/token",
		scope: "https://www.googleapis.com/auth/tasks", params: url.Values{"access_type": {"offline"}, "prompt": {"consent"}},
		// The scope does not reveal the account, but its default list is unique
		account: func(ctx context.Context, accessToken string) (string, error) {
			var list googleList
			err := googleAPI(accessToken).do(ctx, http.MethodGet, "/users/@me/lists/@default", nil, &list)
			return list.ID, err
		}}
	if googleTest != "" {
		o.authURL, o.tokenURL = googleTest+"/auth", googleTest+"/token"
	}
	return o
}

// google connects to Google Tasks. Item.Ref is "list/task".
type google struct {
	config Config
	api    *apiClient // set by connect
}

func newGoogle(c Config) (Provider, error) {
	if c.ClientID == "" {
		return nil, errors.New("the client is missing")
	}
	return &google{config: c}, nil
}

func (g *google) connect(ctx context.Context) error {
	if g.api != nil {
		return nil
	}
	token, err := googleLogin().accessToken(ctx, g.config)
	if err != nil {
		return err
	}
	api := googleAPI(token)
	g.api = &api
	return nil
}

type googleList struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type googleTask struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Notes   string    `json:"notes"`
	Status  string    `json:"status"`
	Due     string    `json:"due"` // only the date matters
	Updated time.Time `json:"updated"`
	Link    string    `json:"webViewLink"`
	Deleted bool      `json:"deleted"`
}

func (t googleTask) item(list googleList) (Item, error) {
	if t.ID == "" || t.Status != "needsAction" && t.Status != "completed" {
		return Item{}, errors.New("the answer of Google Tasks was not as expected")
	}
	it := Item{ID: t.ID, Ref: list.ID + "/" + t.ID, Title: t.Title, Body: t.Notes, Project: list.Title, List: list.Title,
		Created: t.Updated, Done: t.Status == "completed"}
	if strings.HasPrefix(t.Link, "https://") {
		it.URL = t.Link
	}
	if len(t.Due) >= 10 {
		if due, err := time.ParseInLocation("2006-01-02", t.Due[:10], time.Local); err == nil {
			it.Due = due
		}
	}
	return it, nil
}

// googlePages calls load for all pages of a list; it returns the next page.
func googlePages(load func(query string) (next string, err error)) error {
	next := ""
	for page := 0; page < maxPages; page++ {
		var err error
		if next, err = load("maxResults=100&pageToken=" + url.QueryEscape(next)); err != nil || next == "" {
			return err
		}
	}
	return errors.New("there are too many open tasks")
}

func (g *google) lists(ctx context.Context) ([]googleList, error) {
	var lists []googleList
	err := googlePages(func(query string) (string, error) {
		var page struct {
			Items []googleList `json:"items"`
			Next  string       `json:"nextPageToken"`
		}
		err := g.api.do(ctx, http.MethodGet, "/users/@me/lists?"+query, nil, &page)
		lists = append(lists, page.Items...)
		return page.Next, err
	})
	return lists, err
}

func (g *google) List(ctx context.Context) ([]Item, error) {
	if err := g.connect(ctx); err != nil {
		return nil, err
	}
	lists, err := g.lists(ctx)
	if err != nil {
		return nil, err
	}
	var items []Item
	seen := map[string]bool{}
	for _, list := range lists {
		err := googlePages(func(query string) (string, error) {
			var page struct {
				Items []googleTask `json:"items"`
				Next  string       `json:"nextPageToken"`
			}
			// showAssigned: tasks from Google Docs and Chat
			if err := g.api.do(ctx, http.MethodGet, "/lists/"+url.PathEscape(list.ID)+"/tasks?showCompleted=false&showAssigned=true&"+query, nil, &page); err != nil {
				return "", err
			}
			for _, t := range page.Items {
				it, err := t.item(list)
				if err != nil {
					return "", err
				}
				if !t.Deleted && !it.Done && !seen[it.ID] {
					seen[it.ID] = true
					items = append(items, it)
				}
			}
			return page.Next, nil
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", list.Title, err)
		}
	}
	return items, nil
}

func googlePath(ref string) (path, list string, err error) {
	list, task, _ := strings.Cut(ref, "/")
	if list == "" || task == "" || strings.HasPrefix(list, ".") || strings.HasPrefix(task, ".") {
		return "", "", fmt.Errorf("invalid task %s", strconv.Quote(ref))
	}
	return "/lists/" + url.PathEscape(list) + "/tasks/" + url.PathEscape(task), list, nil
}

func (g *google) Get(ctx context.Context, known []Item) ([]Item, error) {
	if err := g.connect(ctx); err != nil {
		return nil, err
	}
	var items []Item
	for _, k := range known {
		path, list, err := googlePath(k.Ref)
		if err != nil {
			return nil, err
		}
		var t googleTask
		// 403 also means that there were too many requests
		if err := g.api.do(ctx, http.MethodGet, path, nil, &t); isStatus(err, http.StatusNotFound, http.StatusGone) {
			continue
		} else if err != nil {
			return nil, err
		}
		it, err := t.item(googleList{ID: list})
		if err != nil {
			return nil, err
		}
		if !t.Deleted && it.ID == k.ID {
			items = append(items, it)
		}
	}
	return items, nil
}

func (g *google) SetDone(ctx context.Context, item Item, done bool) error {
	path, _, err := googlePath(item.Ref)
	if err != nil {
		return err
	}
	if err := g.connect(ctx); err != nil {
		return err
	}
	change := map[string]any{"status": "needsAction", "completed": nil}
	if done {
		change = map[string]any{"status": "completed"}
	}
	var t googleTask
	if err := g.api.do(ctx, http.MethodPatch, path, change, &t); err != nil {
		return err
	}
	if (t.Status == "completed") != done {
		return errors.New("the task was not changed by Google Tasks")
	}
	return nil
}
