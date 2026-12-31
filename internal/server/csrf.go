package server

import (
	"net/http"
	"net/url"
	"strings"

	applog "github.com/elpatron68/dstask-ui/internal/log"
)

// crossOriginProtection rejects state-changing requests that a browser sends on
// behalf of another site (CSRF). It follows the approach of
// http.CrossOriginProtection, and logs what it blocks.
//
// Requests with safe methods always pass, so GET handlers must not change state.
func crossOriginProtection(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedOrigin(r) {
			applog.Warnf("blocked cross-origin request: %s %s origin=%q host=%q sec-fetch-site=%q",
				r.Method, r.URL.Path, r.Header.Get("Origin"), r.Host, r.Header.Get("Sec-Fetch-Site"))
			http.Error(w, "cross-origin request blocked", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isAllowedOrigin(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	// Browsers send Sec-Fetch-Site only to HTTPS and localhost
	switch r.Header.Get("Sec-Fetch-Site") {
	case "":
	case "same-origin", "none":
		return true
	default:
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		// Not a browser request (e.g. curl): no ambient credentials to abuse
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host != "" && strings.EqualFold(u.Host, r.Host)
}
