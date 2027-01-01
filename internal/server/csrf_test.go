package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsAllowedOrigin(t *testing.T) {
	cases := []struct {
		name, method, site, origin string
		want                       bool
	}{
		{"same-origin", "POST", "same-origin", "http://example.com", true},
		{"user initiated", "POST", "none", "", true},
		{"same-origin behind proxy with other host", "POST", "same-origin", "https://tasks.example.org", true},
		{"cross-site", "POST", "cross-site", "https://evil.example", false},
		{"sibling subdomain", "POST", "same-site", "http://other.example.com", false},
		{"cross-site without origin", "POST", "cross-site", "", false},
		{"cross-site PUT", "PUT", "cross-site", "", false},
		{"cross-site DELETE", "DELETE", "cross-site", "", false},
		{"cross-site GET", "GET", "cross-site", "https://evil.example", true},
		{"no headers (curl)", "POST", "", "", true},
		{"origin matches host", "POST", "", "http://example.com", true},
		{"origin host is case-insensitive", "POST", "", "http://EXAMPLE.com", true},
		{"origin other host", "POST", "", "http://evil.example", false},
		{"origin other port", "POST", "", "http://example.com:8081", false},
		{"origin null", "POST", "", "null", false},
		{"origin invalid", "POST", "", "http://%zz", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "http://example.com/undo", nil)
			if tc.site != "" {
				req.Header.Set("Sec-Fetch-Site", tc.site)
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if got := isAllowedOrigin(req); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMutatingRoutesRejectCrossOrigin(t *testing.T) {
	h := newTestServer(t).Handler()
	routes := []struct{ method, path string }{
		{"POST", "/tasks"},
		{"POST", "/tasks/1/start"},
		{"POST", "/tasks/1/remove"},
		{"POST", "/tasks/1/edit"},
		{"POST", "/tasks/batch"},
		{"POST", "/tasks/submit"},
		{"POST", "/tasks/modify"},
		{"POST", "/templates"},
		{"POST", "/templates/1/edit"},
		{"POST", "/templates/1/delete"},
		{"POST", "/context"},
		{"POST", "/sync"},
		{"POST", "/sync/set-remote"},
		{"POST", "/sync/clone-remote"},
		{"POST", "/undo"},
		{"POST", "/now"},
		{"POST", "/time/11111111-1111-4111-8111-111111111111/1"},
		{"POST", "/sources"},
		{"POST", "/sources/1/confirm"},
		{"POST", "/sources/1/remove"},
		{"POST", "/sources/1/certificate"},
		{"POST", "/sources/1/login"},
		{"POST", "/sources/1/fields"},
		{"POST", "/login"},
		{"POST", "/logout"},
		{"PUT", "/music/map"},
		{"POST", "/music/stations/forget"},
		{"PUT", "/music/tasks/1"},
		{"DELETE", "/music/tasks/1"},
	}
	for _, rt := range routes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			req := httptest.NewRequest(rt.method, rt.path, nil)
			req.SetBasicAuth("admin", "admin")
			req.Header.Set("Origin", "https://evil.example")
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusForbidden {
				t.Fatalf("expected 403, got %d", rr.Code)
			}
		})
	}
}

func TestTaskActionsRequirePost(t *testing.T) {
	h := newTestServer(t).Handler()
	for _, action := range []string{"start", "stop", "done", "remove", "log"} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			req := httptest.NewRequest(method, "/tasks/1/"+action, nil)
			req.SetBasicAuth("admin", "admin")
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s %s: expected 405, got %d", method, action, rr.Code)
			}
		}
	}
}
