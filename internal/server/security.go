package server

import (
	"mime"
	"net/http"
	"net/url"
	"strings"
)

// securityHeaders keeps browsers from guessing the type of a response, and
// other sites from showing the app in a frame.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		next.ServeHTTP(w, r)
	})
}

// isLocalURL reports whether a path leads to a page of this app. Browsers treat
// // and /\ as the start of another host, and ignore control characters.
func isLocalURL(path string) bool {
	if path == "" || path[0] != '/' || len(path) > 1 && (path[1] == '/' || path[1] == '\\') {
		return false
	}
	u, err := url.Parse(path) // refuses control characters
	return err == nil && u.Scheme == "" && u.Host == "" && !strings.Contains(path, `\`)
}

// localURL returns the page of this app that target names: a path, or a URL of
// the same host such as a referer. For everything else it returns fallback.
func localURL(r *http.Request, target, fallback string) string {
	target = strings.TrimSpace(target)
	if u, err := url.Parse(target); err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") && strings.EqualFold(u.Host, r.Host) {
		target = u.RequestURI()
	}
	if !isLocalURL(target) {
		return fallback
	}
	return target
}

// streamType returns the content type for a stream of another server that the
// music proxy passes on. The browser treats the answer as a part of this app:
// anything that it could show as a page must be refused.
func streamType(contentType, path string) (string, bool) {
	first, _, _ := strings.Cut(contentType, ",") // some servers send the type twice
	kind, params, err := mime.ParseMediaType(first)
	switch {
	case strings.TrimSpace(contentType) == "":
		path = strings.ToLower(path)
		switch {
		case strings.Contains(path, ".aac"):
			return "audio/aac", true
		case strings.Contains(path, ".m4a"), strings.Contains(path, ".mp4"):
			return "audio/mp4", true
		}
		return "audio/mpeg", true
	case err != nil:
		return "", false
	case strings.HasPrefix(kind, "audio/"), strings.HasPrefix(kind, "video/"), kind == "application/ogg",
		kind == "application/vnd.apple.mpegurl", kind == "application/x-mpegurl":
		return mime.FormatMediaType(kind, params), true
	case kind == "application/octet-stream", kind == "binary/octet-stream", kind == "application/aacp":
		return "application/octet-stream", true
	}
	return "", false
}
