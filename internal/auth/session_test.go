package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSessions(t *testing.T) {
	store := NewInMemoryUserStore()
	for _, name := range []string{"admin", "other"} {
		if err := store.AddUserPlain(name, "secret-"+name); err != nil {
			t.Fatal(err)
		}
	}
	s := &Sessions{Key: []byte("key"), Store: store}
	rr := httptest.NewRecorder()
	s.Start(rr, httptest.NewRequest(http.MethodPost, "/login", nil), "admin")
	cookie := rr.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.Secure || cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie flags: %+v", cookie)
	}
	user := func(s *Sessions, value string) string {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.AddCookie(&http.Cookie{Name: cookie.Name, Value: value})
		name, found := s.Username(r)
		if !found {
			t.Error("cookie not found")
		}
		return name
	}
	if got := user(s, cookie.Value); got != "admin" {
		t.Fatalf("valid session: %q", got)
	}
	p := strings.Split(cookie.Value, ".")
	for name, value := range map[string]string{
		"other user": "b3RoZXI." + p[1] + "." + p[2],
		"expired":    p[0] + ".1000." + s.sign("admin", "1000"),
		"prolonged":  p[0] + ".9999999999." + p[2],
		"unsigned":   p[0] + "." + p[1] + ".",
		"garbage":    "x",
	} {
		if got := user(s, value); got != "" {
			t.Errorf("%s accepted: %q", name, got)
		}
	}
	if user(&Sessions{Key: []byte("new"), Store: store}, cookie.Value) != "" {
		t.Error("session valid with another key")
	}
	// The same password after a restart is fine, another one is not
	restarted := NewInMemoryUserStore()
	_ = restarted.AddUserPlain("admin", "secret-admin")
	if user(&Sessions{Key: s.Key, Store: restarted}, cookie.Value) != "admin" {
		t.Error("session lost after restart")
	}
	_ = restarted.AddUserPlain("admin", "changed")
	if user(&Sessions{Key: s.Key, Store: restarted}, cookie.Value) != "" {
		t.Error("session valid after password change")
	}
}
