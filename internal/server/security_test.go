package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestMusicProxyOnlyPassesStreams(t *testing.T) {
	contentType := ""
	stream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header()["Content-Type"] = []string{contentType}
		_, _ = w.Write([]byte("<script>alert(1)</script>"))
	}))
	defer stream.Close()
	h := newTestServer(t).Handler()
	get := func(site string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/music/proxy?url="+url.QueryEscape(stream.URL+"/x"), nil)
		req.SetBasicAuth("admin", "admin")
		req.Header.Set("Sec-Fetch-Site", site)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}
	for given, want := range map[string]string{
		"": "audio/mpeg", "audio/mpeg": "audio/mpeg", "Audio/AAC;charset=UTF-8": "audio/aac; charset=UTF-8", "audio/aacp, audio/aacp": "audio/aacp",
		"application/ogg": "application/ogg", "application/octet-stream": "application/octet-stream", "video/mp2t": "video/mp2t",
		"text/html": "", "TEXT/HTML; charset=utf-8": "", "application/xhtml+xml": "", "image/svg+xml": "", "text/xml": "", "application/pdf": "", "multipart/x-mixed-replace": "", "nonsense": "", "text/html, audio/mpeg": "",
	} {
		contentType = given
		rr := get("same-origin")
		if want == "" {
			if rr.Code != http.StatusBadGateway || strings.Contains(rr.Body.String(), "script") {
				t.Errorf("%q passed on: %d %s", given, rr.Code, rr.Body)
			}
			continue
		}
		if got := rr.Header().Get("Content-Type"); rr.Code != 200 || got != want || rr.Header().Get("X-Content-Type-Options") != "nosniff" || rr.Header().Get("Content-Security-Policy") != "sandbox" {
			t.Errorf("%q: %d %v, want %q", given, rr.Code, rr.Header(), want)
		}
	}
	contentType = "audio/mpeg"
	if rr := get("cross-site"); rr.Code != http.StatusForbidden {
		t.Errorf("used by another site: %d", rr.Code)
	}
}

func TestLocalURL(t *testing.T) {
	r := httptest.NewRequest("GET", "http://app.example:8080/x", nil)
	for target, want := range map[string]string{
		"/open?html=1&q=a": "/open?html=1&q=a", "http://app.example:8080/next?html=1": "/next?html=1", "https://APP.example:8080/": "/",
		"": "/fallback", "https://evil.example/": "/fallback", "//evil.example": "/fallback", `/\evil.example`: "/fallback", "/\t/evil.example": "/fallback",
		"javascript:alert(1)": "/fallback", "http://app.example:8080//evil.example": "/fallback", "http://app.example:8080@evil.example/": "/fallback", "open": "/fallback",
	} {
		if got := localURL(r, target, "/fallback"); got != want {
			t.Errorf("%q: %q, want %q", target, got, want)
		}
	}
}

func TestRedirectsStayInTheApp(t *testing.T) {
	h := newTestServer(t).Handler()
	for _, target := range []string{"https://evil.example/", "//evil.example/"} {
		req := httptest.NewRequest("GET", "/__cmdlog?show=1&return="+url.QueryEscape(target), nil)
		req.SetBasicAuth("admin", "admin")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if got := rr.Header().Get("Location"); got != "/" {
			t.Errorf("%s: redirect to %q (%d)", target, got, rr.Code)
		}
	}
}
