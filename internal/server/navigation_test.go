package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The player must stay outside #page, which is replaced while music plays.
func TestLayoutKeepsPlayerOutsidePage(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/tasks/new", nil)
	req.SetBasicAuth("admin", "admin")
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	body := rr.Body.String()

	last := -1
	for _, part := range []string{`<div id="music-player"`, `function dstaskFlash()`, `<div id="page">`, `<nav>`, `<script>dstaskFlash();</script>`} {
		i := strings.Index(body, part)
		if i <= last {
			t.Fatalf("%s missing or in the wrong place (%d after %d)", part, i, last)
		}
		last = i
	}
}
