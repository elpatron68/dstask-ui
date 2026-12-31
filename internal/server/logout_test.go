package server

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const firefox = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"

func TestLogout(t *testing.T) {
	s := newTestServer(t)
	s.loginDelay = 0
	jar := map[string]*http.Cookie{}
	// do sends a request like a browser that keeps cookies
	do := func(method, path, form string, header ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", firefox)
		req.Header.Set("Accept", "text/html,*/*;q=0.8")
		for i := 0; i < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		for _, c := range jar {
			req.AddCookie(c)
		}
		rr := httptest.NewRecorder()
		s.Handler().ServeHTTP(rr, req)
		for _, c := range rr.Result().Cookies() {
			if c.MaxAge < 0 {
				delete(jar, c.Name)
			} else {
				jar[c.Name] = c
			}
		}
		return rr
	}
	basicAuth := func(user, password string) string {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
	}
	basic := basicAuth("admin", "admin") // the login of newTestServer

	rr := do("GET", "/help?x=1", "")
	if rr.Header().Get("Location") != "/login?next=%2Fhelp%3Fx%3D1" {
		t.Fatalf("no login page: %d %v", rr.Code, rr.Header())
	}
	if rr := do("GET", "/help", "", "Authorization", basicAuth("admin", "wrong")); !strings.HasPrefix(rr.Header().Get("Location"), "/login") {
		t.Errorf("wrong password of a browser: %d", rr.Code)
	}
	if rr := do("POST", "/undo", "", "Referer", "http://example.com/open?html=1"); rr.Header().Get("Location") != "/login?next=%2Fopen%3Fhtml%3D1" {
		t.Errorf("form without login: %d %v", rr.Code, rr.Header())
	}
	if rr := do("POST", "/undo", "", "Referer", "https://evil.example/x"); rr.Header().Get("Location") != "/login?next=%2F" {
		t.Errorf("foreign referer: %v", rr.Header())
	}
	if rr := do("GET", "/music/active", "", "Accept", "*/*"); rr.Code != http.StatusUnauthorized || rr.Header().Get("WWW-Authenticate") != "" {
		t.Errorf("script of a page: %d %v", rr.Code, rr.Header())
	}

	// The browser may still know the password of Basic Auth
	if rr := do("GET", "/help", "", "Authorization", basic); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Log out (admin)") {
		t.Errorf("Basic Auth of a browser: %d", rr.Code)
	}
	if rr := do("GET", "/logout", "", "Authorization", basic); rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET logs out: %d", rr.Code)
	}
	for _, how := range []string{"Basic Auth", "session"} {
		if rr := do("POST", "/logout", "next=/", "Authorization", basic); rr.Header().Get("Location") != "/login?next=%2F&user=admin" {
			t.Errorf("%s: logout: %d %v", how, rr.Code, rr.Header())
		}
		if rr := do("GET", "/help", "", "Authorization", basic); !strings.HasPrefix(rr.Header().Get("Location"), "/login") {
			t.Errorf("%s: still logged in: %d", how, rr.Code)
		}
		if rr := do("GET", "/login?user=admin", "", "Authorization", basic); rr.Code != http.StatusOK {
			t.Errorf("%s: no login page: %d", how, rr.Code)
		}
		if rr := do("POST", "/login", "user=admin&password=admin&next=/help"); rr.Header().Get("Location") != "/help" || jar[loggedOutCookie] != nil {
			t.Errorf("%s: login: %d %v", how, rr.Code, rr.Header())
		}
		if rr := do("GET", "/help", ""); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Log out (admin)") {
			t.Errorf("%s: login has no effect: %d", how, rr.Code)
		}
	}
	if rr := do("POST", "/logout", "next=//evil.example"); rr.Header().Get("Location") != "/login?user=admin" {
		t.Errorf("foreign target: %v", rr.Header())
	}

	// Scripts keep using Basic Auth
	clear(jar)
	for _, agent := range []string{"curl/8.5.0", "", "Mozilla/5.0 (Windows NT; Windows NT 10.0; de-DE) WindowsPowerShell/5.1.26100"} {
		if rr := do("GET", "/help", "", "User-Agent", agent, "Accept", "*/*"); rr.Code != http.StatusUnauthorized || rr.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("%q is not asked for Basic Auth: %d", agent, rr.Code)
		}
		if rr := do("GET", "/help", "", "User-Agent", agent, "Accept", "*/*", "Authorization", basic); rr.Code != http.StatusOK {
			t.Errorf("%q: %d", agent, rr.Code)
		}
	}
}
