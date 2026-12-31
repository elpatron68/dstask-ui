package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/elpatron68/dstask-ui/internal/source/davtest"
)

func TestCalDAV(t *testing.T) {
	srv := davtest.New(t)
	ctx := context.Background()
	open := func(server, password string) Provider {
		t.Helper()
		p, err := Config{Type: "caldav", Server: server, User: davtest.User, Token: password}.Open()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	full := strings.Join([]string{"BEGIN:VCALENDAR", "VERSION:2.0", "X-ODD;A=\"x;y:z\":1", "BEGIN:VTODO", "UID:one", "DTSTAMP:20260101T000000Z",
		`SUMMARY;LANGUAGE=de:Milk\, bread `, ` and more`, `DESCRIPTION:First\nSecond \\ third`, "DUE;TZID=Europe/Berlin:20260701T120000",
		"URL:https://example.com/x", "STATUS:IN-PROCESS", "PERCENT-COMPLETE:40", "X-KEEP;P=\"a:b\":folded ", "\tvalue", "X-WITHOUT-COLON",
		"BEGIN:VALARM", "ACTION:DISPLAY", "STATUS:X", "END:VALARM", "BEGIN:X-OTHER", "UID:inner", "END:X-OTHER", "END:VTODO", "END:VCALENDAR", ""}, "\r\n")
	one := davtest.Home + "1.ics"
	srv.Set(one, full)
	srv.Set(davtest.Home+"2.ics", davtest.Todo("two", "Weekly", "RRULE:FREQ=WEEKLY", "DUE;VALUE=DATE:20260703"))
	srv.Set(davtest.Home+"3.ics", davtest.Todo("three", "Cancelled", "STATUS:CANCELLED"))
	srv.Set(davtest.Home+"4.ics", "BEGIN:VCALENDAR\r\nbroken")
	srv.Set(davtest.Shared+"5.ics", davtest.Todo("five", "Not mine"))
	srv.Set("/dav/cal/me%40example.com/events/6.ics", davtest.Todo("six", "Not listed"))

	for _, server := range []string{srv.URL, srv.URL + "/dav", srv.URL + "/wrong"} {
		items, err := open(server, davtest.Password).List(ctx)
		got := map[string]Item{}
		for _, it := range items {
			got[it.ID] = it
		}
		if err != nil || len(items) != 3 {
			t.Fatalf("%s: %+v %v", server, items, err)
		}
		it := got["one"]
		if it.Title != "Milk, bread and more" || it.Body != "First\nSecond \\ third" || it.URL != "https://example.com/x" || it.Project != "My Home" ||
			!it.Due.Equal(time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)) || it.ReadOnly || it.Done {
			t.Errorf("item: %+v", it)
		}
		if two := got["two"]; !two.ReadOnly || !two.Due.Equal(time.Date(2026, 7, 3, 0, 0, 0, 0, time.Local)) {
			t.Errorf("repeating task: %+v", two)
		}
		if five := got["five"]; !five.ReadOnly || five.List != "Shared" {
			t.Errorf("task of a read-only list: %+v", five)
		}
	}

	p := open(srv.URL, davtest.Password)
	items, _ := p.List(ctx)
	item := func(id string) Item {
		for _, it := range items {
			if it.ID == id {
				return it
			}
		}
		t.Fatalf("%s missing", id)
		return Item{}
	}
	// Another program changes the task between reading and writing
	srv.BeforePut = func() { srv.Set(one, strings.Replace(full, "X-KEEP", "X-NEWER", 1)) }
	if err := p.SetDone(ctx, item("one"), true); err != nil {
		t.Fatal(err)
	}
	lines := func(data string) (kept []string, changed map[string]string) {
		changed = map[string]string{}
		nested := false
		for _, l := range strings.SplitAfter(data, "\r\n") {
			name, value, _ := strings.Cut(strings.TrimSpace(l), ":")
			nested = name == "BEGIN" && value != "VTODO" && value != "VCALENDAR" || nested && name != "END"
			switch name {
			case "STATUS", "COMPLETED", "PERCENT-COMPLETE", "DTSTAMP", "LAST-MODIFIED":
				if !nested {
					changed[name] = value
					continue
				}
			}
			kept = append(kept, l)
		}
		return kept, changed
	}
	before, _ := lines(strings.Replace(full, "X-KEEP", "X-NEWER", 1))
	after, changed := lines(srv.Object(one))
	if strings.Join(before, "") != strings.Join(after, "") {
		t.Errorf("other lines changed:\n%s", srv.Object(one))
	}
	if changed["STATUS"] != "COMPLETED" || changed["PERCENT-COMPLETE"] != "100" || changed["COMPLETED"] == "" {
		t.Errorf("not completed: %v", changed)
	}
	found, err := p.Get(ctx, []Item{item("one"), {ID: "gone", Ref: davtest.Home + "gone.ics"}, {ID: "other", Ref: one}})
	if err != nil || len(found) != 1 || !found[0].Done || found[0].List != "My Home" {
		t.Errorf("Get: %+v %v", found, err)
	}
	if err := p.SetDone(ctx, item("one"), false); err != nil {
		t.Error(err)
	}
	if _, changed := lines(srv.Object(one)); changed["STATUS"] != "NEEDS-ACTION" || len(changed) != 3 {
		t.Errorf("not reopened: %v", changed)
	}
	if err := p.SetDone(ctx, item("two"), true); err == nil {
		t.Error("repeating task completed")
	}
	srv.Truncate = true
	if items, err := p.List(ctx); err == nil || items != nil || !strings.Contains(err.Error(), "incomplete") {
		t.Errorf("incomplete list: %v %v", items, err)
	}
	if _, err := open(srv.URL, "wrong").List(ctx); err == nil || !strings.Contains(err.Error(), "password") {
		t.Errorf("wrong password: %v", err)
	}
}

func TestCalDAVKeepsPassword(t *testing.T) {
	var leaked []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = append(leaked, r.URL.Path) }))
	defer other.Close()
	otherHost := strings.Replace(strings.TrimPrefix(other.URL, "http://"), "127.0.0.1", "localhost", 1)
	for name, handler := range map[string]http.HandlerFunc{
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://"+otherHost+"/dav/", http.StatusTemporaryRedirect)
		},
		"path": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/.//"+otherHost+"/dav/")
			w.WriteHeader(http.StatusTemporaryRedirect)
		},
		"loop": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/again", http.StatusFound) },
		"page": func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>")) },
		"truncated": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`<multistatus xmlns="DAV:"><response><href>/</href><status>HTTP/1.1 507 Insufficient Storage</status></response></multistatus>`))
		},
	} {
		srv := httptest.NewServer(handler)
		p, _ := Config{Type: "caldav", Server: srv.URL, User: "u", Token: "p"}.Open()
		if items, err := p.List(context.Background()); err == nil {
			t.Errorf("%s: no error, %v", name, items)
		} else if name == "redirect" && !strings.Contains(err.Error(), "the server refers to "+otherHost) {
			t.Errorf("redirect: %v", err)
		}
		srv.Close()
	}
	if len(leaked) > 0 {
		t.Errorf("another host was asked: %v", leaked)
	}
	server, _ := url.Parse("https://a.example")
	d := &caldav{server: server}
	if u, err := d.url("//b.example/x"); err != nil || u.Host != "a.example" || !strings.HasPrefix(u.String(), "https://a.example//b") {
		t.Errorf("%v %v", u, err)
	}
}

func TestICalTime(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]time.Time{
		"DUE:20260102T030405Z":                                  time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		"DUE:20260102T030405":                                   time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local),
		"DUE;TZID=/mozilla.org/1/Europe/Berlin:20260102T0304":   {},
		"DUE;TZID=/mozilla.org/1/Europe/Berlin:20260102T030405": time.Date(2026, 1, 2, 3, 4, 5, 0, berlin),
		"DUE;TZID=\"My: Zone\":20260102T030405":                 time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local),
		"DUE:nonsense":                                          {},
	} {
		if got := parseICal(line)[0].time(); !got.Equal(want) {
			t.Errorf("%s: %v", line, got)
		}
	}
}

func TestCalDAVKey(t *testing.T) {
	a := Config{Type: "caldav", Server: "https://a.example"}
	b := Config{Type: "caldav", Server: "https://a.example/remote.php/dav"}
	if a.TaskUUID("x") != b.TaskUUID("x") || a.Key() == (Config{Type: "caldav", Server: "https://b.example"}).Key() {
		t.Error("the key must consist of scheme and host")
	}
	if _, err := (Config{Type: "caldav", Server: "https://a.example", Token: "x"}).Open(); err == nil {
		t.Error("user name not required")
	}
	if a.TokenURL() != "" {
		t.Error("unknown page linked")
	}
}
