package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/elpatron68/dstask-ui/internal/source/googletest"
)

func TestDstask_SourcesGoogle(t *testing.T) {
	srv := googletest.New(t)
	srv.Set("home/a", map[string]any{"title": "Milk", "due": "2027-01-15T00:00:00.000Z"})
	srv.Set("work/b", map[string]any{"title": "Report"})
	s, post, run := newDstaskTestServer(t, t.TempDir())
	s.UseDataDir(t.TempDir())
	setReportDelay(s, 0)
	send := func(host, path string, form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://"+host+path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetBasicAuth("admin", "admin")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	follow := func(address string) (int, string) {
		t.Helper()
		res, err := client.Get(address)
		if err != nil {
			return 0, err.Error()
		}
		res.Body.Close()
		return res.StatusCode, res.Header.Get("Location")
	}
	form := url.Values{"type": {"google"}, "client": {googletest.Client}, "token": {"ignored"}, "server": {"https://ignored.example"}, "close": {"1"}}

	// The service leads back to this computer, so the browser must be there
	for _, host := range []string{"pc.example.ts.net", "192.168.1.2:8080"} {
		if w := send(host, "/sources", form); w.Header().Get("Location") != "/sources" || !strings.Contains(w.Header().Get("Set-Cookie"), "localhost") {
			t.Errorf("%s: %v", host, w.Header())
		}
	}
	if w := send("localhost:8080", "/sources", url.Values{"type": {"google"}, "client": {"x"}}); w.Header().Get("Location") != "/sources" {
		t.Errorf("invalid client: %v", w.Header())
	}

	login := func(path string, form url.Values) string {
		t.Helper()
		back, err := srv.Login(send("localhost:8080", path, form).Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return back
	}
	// Refused by the user
	back := login("/sources", form)
	u, _ := url.Parse(back)
	q := u.Query()
	u.RawQuery = url.Values{"state": {q.Get("state")}, "error": {"access_denied"}}.Encode()
	if code, to := follow(u.String()); code != 303 || to != "http://localhost:8080/sources" {
		t.Errorf("refused: %d %s", code, to)
	}
	if body := getAsAdmin(s.Handler(), "/sources").Body.String(); !strings.Contains(body, "access_denied") {
		t.Error("the refusal is not shown")
	}
	// A new login ends the previous one
	abandoned := login("/sources", form)
	back = login("/sources", form)
	time.Sleep(200 * time.Millisecond)
	if code, _ := follow(abandoned); code != 0 {
		t.Errorf("the previous login is still possible: %d", code)
	}
	if code, _ := follow(strings.Replace(back, "state=", "state=x", 1)); code != 404 {
		t.Errorf("wrong state: %d", code)
	}
	if configs, _ := s.sources.store.Sources("admin"); len(configs) != 0 {
		t.Fatalf("source added without login: %+v", configs)
	}
	code, to := follow(back)
	configs, _ := s.sources.store.Sources("admin")
	if len(configs) != 1 || configs[0].Token != "refresh" || configs[0].Server != "" || !configs[0].Close {
		t.Fatalf("source: %+v", configs)
	}
	id := configs[0].ID
	if code != 303 || to != "http://localhost:8080/sources/"+id+"/preview" {
		t.Errorf("login: %d %s", code, to)
	}
	if body := getAsAdmin(s.Handler(), "/sources/"+id+"/preview").Body.String(); !strings.Contains(body, "2 tasks will be added") || !strings.Contains(body, "Milk (My Home)") {
		t.Error("wrong preview")
	}
	post("/sources/"+id+"/confirm", nil)
	if out := run("show-open", "--"); !strings.Contains(out, "Milk") || !strings.Contains(out, "Report") || !strings.Contains(out, "2027-01-15") {
		t.Errorf("import: %s", out)
	}
	tasks, _ := decodeTasksJSONFlexible(run("show-open", "--"))
	for _, task := range tasks {
		if str(task["summary"]) == "Milk" {
			post("/tasks/"+str(firstOf(task, "id", "ID"))+"/done", nil)
		}
	}
	post("/sources/"+id+"/sync", nil)
	if srv.Status("home/a") != "completed" || srv.Status("work/b") != "needsAction" {
		t.Errorf("not reported: %s %s", srv.Status("home/a"), srv.Status("work/b"))
	}

	// The login expires, and the user logs in again
	srv.Revoked = true
	send("localhost:8080", "/sources/"+id+"/sync", nil)
	page := getAsAdmin(s.Handler(), "/sources").Body.String()
	if !strings.Contains(page, "log in again under") || !strings.Contains(page, `action="/sources/`+id+`/login"`) {
		t.Error("the expired login is not explained")
	}
	for _, secret := range []string{`"refresh"`, "client_secret&#34;:&#34;secret", "access\""} {
		if strings.Contains(page, secret) {
			t.Errorf("the page contains %s", secret)
		}
	}
	srv.Account = "other"
	follow(login("/sources/"+id+"/login", nil))
	if body := getAsAdmin(s.Handler(), "/sources").Body.String(); !strings.Contains(body, "another account") {
		t.Error("another account is not refused")
	}
	srv.Account = "home"
	if _, to := follow(login("/sources/"+id+"/login", nil)); to != "http://localhost:8080/sources" {
		t.Errorf("login again: %s", to)
	}
	if body := getAsAdmin(s.Handler(), "/sources").Body.String(); strings.Contains(body, "log in again under") {
		t.Error("the error is still shown")
	}
	if configs, _ := s.sources.store.Sources("admin"); len(configs) != 1 || !configs[0].Confirmed {
		t.Errorf("sources after the second login: %+v", configs)
	}
}
