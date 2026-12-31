package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/elpatron68/dstask-ui/internal/auth"
	"github.com/elpatron68/dstask-ui/internal/config"
)

func TestLogin(t *testing.T) {
	s := newTestServer(t)
	s.loginDelay = 0
	h := s.Handler()
	do := func(method, path, form string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}
	if rr := do("GET", "/now", ""); rr.Header().Get("Location") != "/login?next=%2Fnow" {
		t.Errorf("/now without login: %d %v", rr.Code, rr.Header())
	}
	if rr := do("GET", "/version", ""); rr.Code != http.StatusUnauthorized || rr.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("other pages must keep Basic Auth: %d", rr.Code)
	}
	if body := do("GET", `/login?user=a%22%3E%3Cb%3E`, "").Body.String(); !strings.Contains(body, `value="a&#34;&gt;&lt;b&gt;"`) {
		t.Errorf("user name missing or not escaped: %s", body)
	}
	if rr := do("POST", "/login", "user=admin&password=wrong"); rr.Code != http.StatusUnauthorized || len(rr.Result().Cookies()) > 0 {
		t.Errorf("wrong password: %d", rr.Code)
	}
	for next, want := range map[string]string{"": "/now", "/open?html=1": "/open?html=1", "//evil.example": "/now", "https://evil.example": "/now", `/\evil.example`: "/now", "/\t/evil.example": "/now", "now": "/now", "/": "/", "/%09/evil.example": "/%09/evil.example"} {
		rr := do("POST", "/login", url.Values{"user": {"admin"}, "password": {"admin"}, "next": {next}}.Encode())
		if got := rr.Header().Get("Location"); rr.Code != http.StatusSeeOther || got != want {
			t.Errorf("next %q leads to %q, want %q", next, got, want)
		}
	}
	session := do("POST", "/login", "user=admin&password=admin").Result().Cookies()[0]
	if rr := do("GET", "/connect", "", session); rr.Code != http.StatusOK {
		t.Errorf("session not accepted: %d", rr.Code)
	}
	if rr := do("GET", "/login?user=admin", "", session); rr.Header().Get("Location") != "/now" {
		t.Errorf("QR code asks for the password again: %d", rr.Code)
	}
	session.Value += "x"
	if rr := do("GET", "/open?html=1", "", session); !strings.HasPrefix(rr.Header().Get("Location"), "/login?next=%2Fopen") {
		t.Errorf("invalid session: %d %v", rr.Code, rr.Header())
	}
}

func TestConnectPage(t *testing.T) {
	s := newTestServer(t)
	password := "admin"
	page := func(host, query string) string {
		req := httptest.NewRequest(http.MethodGet, "/connect"+query, nil)
		req.Host = host
		req.SetBasicAuth("admin", password)
		rr := httptest.NewRecorder()
		s.Handler().ServeHTTP(rr, req)
		return rr.Body.String()
	}
	s.ListenAddr = config.DefaultListen
	if body := page("pc.example", ""); strings.Contains(body, "<svg class=\"qr\"") || !strings.Contains(body, "Set your own password first") {
		t.Error("QR code with the default password")
	}
	password = "own"
	if err := s.userStore.(*auth.InMemoryUserStore).AddUserPlain("admin", password); err != nil {
		t.Fatal(err)
	}
	if body := page("localhost:8080", ""); strings.Contains(body, "<svg class=\"qr\"") || !strings.Contains(body, "only available on this computer") {
		t.Error("QR code for an app that phones cannot reach")
	}
	if body := page("pc.example:8443", "?address=http://evil.example"); !strings.Contains(body, `href="http://pc.example:8443/login?user=admin"`) || !strings.Contains(body, "<svg class=\"qr\"") {
		t.Errorf("address of a proxy not used: %s", body)
	}
	s.ListenAddr = "[::]:8080"
	for _, ip := range networkIPs() {
		t.Logf("%s (%s)", ip.Base, ip.Name)
		if body := page("localhost:8080", "?address=http://"+ip.Base+":8080"); !strings.Contains(body, `href="http://`+ip.Base+`:8080/login?user=admin"`) {
			t.Errorf("address %s (%s) not selectable", ip.Base, ip.Name)
		}
	}
}

func TestDstask_Now(t *testing.T) {
	h, _, run := newDstaskServer(t)
	run("add", "Later", "P3")
	run("add", "Urgent", "P0")
	run("add", "Running", "/", "**bold** <script>alert(1)</script>")
	running, urgent := uuidOf(t, run, "Running"), uuidOf(t, run, "Urgent")
	post := func(uuid, action string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/now", strings.NewReader("uuid="+uuid+"&action="+action))
		req.SetBasicAuth("admin", "admin")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		flash, _ := url.QueryUnescape(rr.Header().Get("Set-Cookie"))
		return flash
	}
	sections := func() (active, next string) {
		t.Helper()
		active, next, _ = strings.Cut(getAsAdmin(h, "/now").Body.String(), "<h2>Next")
		return active, next
	}
	if f := post(running, "start"); f != "" {
		t.Fatalf("start: %s", f)
	}
	active, next := sections()
	if !strings.Contains(active, "Running") || !strings.Contains(active, "<strong>bold</strong>") || strings.Contains(active, "alert(1)") {
		t.Errorf("active task: %s", active)
	}
	if u, l := strings.Index(next, "Urgent"), strings.Index(next, "Later"); u < 0 || l < u || strings.Contains(next, "Running") {
		t.Errorf("next tasks: %s", next)
	}
	// Meanwhile, another task gets the number of a completed one
	if f := post(running, "done"); f != "" {
		t.Fatalf("done: %s", f)
	}
	run("add", "New")
	if f := post(running, "done"); !strings.Contains(f, "no longer open") {
		t.Errorf("outdated page: %q", f)
	}
	if _, next := sections(); !strings.Contains(next, "New") {
		t.Error("outdated page completed another task")
	}
	post(urgent, "start")
	if active, _ := sections(); !strings.Contains(active, "Urgent") {
		t.Error("task not started")
	}
}
