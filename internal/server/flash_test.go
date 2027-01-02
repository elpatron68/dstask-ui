package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// flashRoundTrip sets a flash message and reads it back via the response cookie.
func flashRoundTrip(t *testing.T, typ, text string) (*flash, *http.Cookie) {
	t.Helper()
	s := newTestServer(t)
	rr := httptest.NewRecorder()
	s.setFlash(rr, typ, text)
	cookies := rr.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 cookie, got %d", len(cookies))
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookies[0])
	f := s.getFlash(req)
	if f == nil {
		t.Fatal("flash missing")
	}
	return f, cookies[0]
}

func TestFlashRoundTrip(t *testing.T) {
	cases := []struct{ name, typ, text string }{
		{"simple", "success", "Last action undone"},
		{"special characters", "error", "Zeile 1\nüber \"quoted\"; a,b 100% + \\ ok"},
		{"music token", "success", "__MUSIC_START__Radio|https://example.com/s?a=1&b=2|id=1|vol=0.50|muted=1\nTask action applied"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := flashRoundTrip(t, tc.typ, tc.text)
			if f.Type != tc.typ || f.Text != tc.text {
				t.Fatalf("got %q/%q, want %q/%q", f.Type, f.Text, tc.typ, tc.text)
			}
		})
	}
}

func TestFlashOffersNewTask(t *testing.T) {
	s := newTestServer(t)
	for value, offered := range map[string]bool{"success#12": true, "success": false, "success#12/remove": false, "success#": false} {
		rr := httptest.NewRecorder()
		s.setFlash(rr, value, "Task created: <b>x</b>")
		req := httptest.NewRequest(http.MethodGet, "/help", nil)
		req.SetBasicAuth("admin", "admin")
		req.AddCookie(rr.Result().Cookies()[0])
		page := httptest.NewRecorder()
		s.Handler().ServeHTTP(page, req)
		body := page.Body.String()
		if !strings.Contains(body, `<div class="flash success" role="status">Task created: &lt;b&gt;x`) {
			t.Errorf("%s: message missing", value)
		}
		if got := strings.Contains(body, `action="/tasks/12/start"`) && strings.Contains(body, `href="/tasks/12/edit"`); got != offered {
			t.Errorf("%s: offered %v, want %v", value, got, offered)
		}
		if strings.Contains(body, `class="offer"`) != offered {
			t.Errorf("%s: unexpected buttons", value)
		}
	}
}

func TestFlashDefaultsToInfo(t *testing.T) {
	if f, _ := flashRoundTrip(t, "", "hello"); f.Type != "info" || f.Text != "hello" {
		t.Fatalf("got %q/%q", f.Type, f.Text)
	}
}

func TestFlashLongMessageFitsCookie(t *testing.T) {
	f, c := flashRoundTrip(t, "error", strings.Repeat("ü ", 5000))
	if len(c.Value) > maxFlashCookieLen {
		t.Fatalf("cookie too long: %d", len(c.Value))
	}
	if f.Type != "error" || !strings.HasPrefix(f.Text, "ü ") || !strings.HasSuffix(f.Text, "...") {
		t.Fatalf("unexpected flash: %q/%q", f.Type, f.Text)
	}
}
