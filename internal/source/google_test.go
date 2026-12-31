package source_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/elpatron68/dstask-ui/internal/source"
	"github.com/elpatron68/dstask-ui/internal/source/googletest"
)

func TestGoogle(t *testing.T) {
	srv := googletest.New(t)
	srv.Set("home/a", map[string]any{"title": "A", "notes": "text", "due": "2027-01-15T00:00:00.000Z", "webViewLink": "https://tasks.google.com/task/a", "updated": "2026-12-31T10:00:00.000Z"})
	srv.Set("home/b", map[string]any{"title": ""})
	srv.Set("home/c", map[string]any{"title": "C", "status": "completed"})
	srv.Set("work/d", map[string]any{"title": "D"})
	srv.Set("work/e", map[string]any{"title": "E", "deleted": true})
	ctx := context.Background()

	c := source.Config{Type: "google"}
	for text, want := range map[string]string{"x": "JSON", `{"web":{"client_id":"x"}}`: "Desktop app", `{}`: "Desktop app", "null": "Desktop app"} {
		if err := c.ParseClient(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("client %s: %v", text, err)
		}
	}
	if err := c.ParseClient(googletest.Client); err != nil {
		t.Fatal(err)
	}
	const redirect = "http://127.0.0.1:1/callback"
	page, err := c.LoginURL(redirect, "state", "verifier")
	if err != nil {
		t.Fatal(err)
	}
	if to, err := srv.Login(page); err != nil || !strings.HasPrefix(to, redirect+"?") || !strings.Contains(to, "state=state") {
		t.Fatalf("login: %s %v", to, err)
	}
	if err := c.FinishLogin(ctx, redirect, "code", "wrong"); err == nil || c.Token != "" {
		t.Errorf("wrong verifier accepted: %v", err)
	}
	if err := c.FinishLogin(ctx, redirect, "code", "verifier"); err != nil || c.Token != "refresh" || c.User != "home" {
		t.Fatalf("login: %+v %v", c, err)
	}
	srv.Account = "other"
	if err := c.FinishLogin(ctx, redirect, "code", "verifier"); err == nil || c.User != "home" {
		t.Errorf("another account accepted: %v", err)
	}

	open := func() source.Provider {
		p, err := c.Open()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	items, err := open().List(ctx)
	if err != nil || len(items) != 3 {
		t.Fatalf("list: %+v %v", items, err)
	}
	if a := items[0]; a.ID != "a" || a.Ref != "home/a" || a.Title != "A" || a.Body != "text" || a.Project != "My Home" || a.Done || a.Created.IsZero() ||
		a.URL != "https://tasks.google.com/task/a" || !a.Due.Equal(time.Date(2027, 1, 15, 0, 0, 0, 0, time.Local)) {
		t.Errorf("item %+v", a)
	}
	if items[2].Ref != "work/d" {
		t.Errorf("second list: %+v", items[2])
	}
	got, err := open().Get(ctx, []source.Item{{ID: "c", Ref: "home/c"}, {ID: "e", Ref: "work/e"}, {ID: "x", Ref: "home/x"}})
	if err != nil || len(got) != 1 || !got[0].Done {
		t.Errorf("get: %+v %v", got, err)
	}
	for _, done := range []bool{true, false} {
		if err := open().SetDone(ctx, items[0], done); err != nil || (srv.Status("home/a") == "completed") != done {
			t.Errorf("set done %v: %s %v", done, srv.Status("home/a"), err)
		}
	}
	for _, ref := range []string{"", "a", "a/", "/b", "../b", "a/.."} {
		if err := open().SetDone(ctx, source.Item{Ref: ref}, true); err == nil {
			t.Errorf("invalid reference %q accepted", ref)
		}
	}
	srv.Fail = "/lists/work/"
	if items, err := open().List(ctx); err == nil || items != nil || !strings.Contains(err.Error(), "Work: ") || !strings.Contains(err.Error(), "Rate Limit Exceeded") {
		t.Errorf("incomplete list: %v %v", items, err)
	}
	if _, err := open().Get(ctx, []source.Item{{ID: "d", Ref: "work/d"}}); err == nil {
		t.Error("a rejected request must not look like a missing task")
	}
	srv.Fail, srv.Revoked = "", true
	if _, err := open().List(ctx); err == nil || !strings.Contains(err.Error(), "log in again") {
		t.Errorf("expired login: %v", err)
	}
	other := c
	other.User = "other"
	if c.Key() == other.Key() || c.TaskUUID("a") == other.TaskUUID("a") {
		t.Error("two accounts have the same key")
	}
}
