// Package davtest simulates a CalDAV server for tests.
package davtest

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// User and Password are the credentials that the server accepts.
const User, Password = "me@example.com", "app-password-42"

// Server has the lists "Home" and "Shared" (read-only), and a calendar.
type Server struct {
	*httptest.Server
	mu      sync.Mutex
	objects map[string]string // by path
	version int
	// BeforePut is called before the next change by a client
	BeforePut func()
	// Truncate makes the server return incomplete lists of tasks
	Truncate bool
}

// Home and Shared are the paths of the lists.
const Home, Shared = "/dav/cal/me%40example.com/home/", "/dav/cal/me%40example.com/shared/"

// New starts a server.
func New(t *testing.T) *Server {
	s := &Server{objects: map[string]string{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// Todo returns a calendar object. props are further lines.
func Todo(uid, title string, props ...string) string {
	return strings.Join(append(append([]string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:test", "BEGIN:VTODO", "UID:" + uid, "SUMMARY:" + title}, props...),
		"END:VTODO", "END:VCALENDAR", ""), "\r\n")
}

// Set changes an object, or removes it if data is empty.
func (s *Server) Set(path, data string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version++
	if s.objects[path] = data; data == "" {
		delete(s.objects, path)
	}
}

// Object returns an object.
func (s *Server) Object(path string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.objects[path]
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if user, password, _ := r.BasicAuth(); user != User || password != Password {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	body, _ := io.ReadAll(r.Body)
	path := r.URL.EscapedPath()
	answer := func(responses ...string) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusMultiStatus)
		fmt.Fprintf(w, `<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">%s</D:multistatus>`, strings.Join(responses, ""))
	}
	resource := func(path, props string) string {
		return `<D:response><D:href>` + path + `</D:href><D:propstat><D:prop>` + props + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>` +
			`<D:propstat><D:prop><D:owner/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response>`
	}
	list := func(path, name, component, privilege string) string {
		return resource(path, `<D:displayname>`+name+`</D:displayname><D:resourcetype><D:collection/><C:calendar/></D:resourcetype>`+
			`<C:supported-calendar-component-set><C:comp name="`+component+`"/></C:supported-calendar-component-set>`+
			`<D:current-user-privilege-set><D:privilege><D:read/></D:privilege><D:privilege><D:`+privilege+`/></D:privilege></D:current-user-privilege-set>`)
	}
	switch {
	case path == "/.well-known/caldav":
		// like a server behind a proxy that does not know its own scheme
		w.Header().Set("Location", "https://"+strings.Split(r.Host, ":")[0]+"/dav/")
		w.WriteHeader(http.StatusMovedPermanently)
	case r.Method == "PROPFIND" && path == "/dav/":
		answer(resource("/dav/", `<D:current-user-principal><D:href>/dav/me/</D:href></D:current-user-principal>`))
	case r.Method == "PROPFIND" && path == "/dav/me/":
		answer(resource(path, `<C:calendar-home-set><D:href>/dav/cal/me@example.com/</D:href></C:calendar-home-set>`))
	case r.Method == "PROPFIND" && r.URL.Path == "/dav/cal/me@example.com/" && r.Header.Get("Depth") == "1":
		answer(resource(path, `<D:resourcetype><D:collection/></D:resourcetype>`), list(Home, "My Home", "VTODO", "write"),
			list("/dav/cal/me%40example.com/events/", "Events", "VEVENT", "write"), list(Shared, "Shared", "VTODO", "read-acl"))
	case r.Method == "REPORT" && (path == Home || path == Shared) && strings.Contains(string(body), "is-not-defined"):
		s.mu.Lock()
		defer s.mu.Unlock()
		var found []string
		for p, data := range s.objects {
			if strings.HasPrefix(p, path) && !strings.Contains(data, "\nCOMPLETED") {
				found = append(found, resource(strings.ReplaceAll(p, "%40", "@"), `<D:getetag>"x"</D:getetag><C:calendar-data>`+html.EscapeString(data)+`</C:calendar-data>`))
			}
		}
		if s.Truncate {
			found = append(found, `<D:response><D:href>`+path+`</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:response>`)
		}
		answer(found...)
	case r.Method == "REPORT" && (path == Home || path == Shared) && strings.Contains(string(body), "calendar-multiget"):
		s.mu.Lock()
		defer s.mu.Unlock()
		var found []string
		for _, part := range strings.Split(string(body), "<d:href>")[1:] {
			p, _, _ := strings.Cut(part, "<")
			if data := s.objects[strings.ReplaceAll(p, "@", "%40")]; data != "" {
				found = append(found, resource(p, `<C:calendar-data>`+html.EscapeString(data)+`</C:calendar-data>`))
			} else {
				found = append(found, `<D:response><D:href>`+p+`</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response>`)
			}
		}
		answer(found...)
	case r.Method == http.MethodGet || r.Method == http.MethodPut:
		if f := s.BeforePut; f != nil && r.Method == http.MethodPut {
			s.BeforePut = nil
			f()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		path = strings.ReplaceAll(path, "@", "%40")
		etag := fmt.Sprintf(`"%d"`, s.version)
		data, ok := s.objects[path]
		switch {
		case !ok:
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodGet:
			w.Header().Set("ETag", etag)
			_, _ = io.WriteString(w, data)
		case strings.HasPrefix(path, Shared):
			w.WriteHeader(http.StatusForbidden)
		case r.Header.Get("If-Match") != etag:
			w.WriteHeader(http.StatusPreconditionFailed)
		default:
			s.version++
			s.objects[path] = string(body)
			w.WriteHeader(http.StatusNoContent)
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}
