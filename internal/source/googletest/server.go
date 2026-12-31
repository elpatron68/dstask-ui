// Package googletest simulates the login and the tasks of Google for tests.
package googletest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/elpatron68/dstask-ui/internal/source"
)

// Client is the JSON file of the client that the server knows.
const Client = `{"installed":{"client_id":"client","client_secret":"secret"}}`

// Server has the lists "home" (default) and "work".
type Server struct {
	*httptest.Server
	mu        sync.Mutex
	challenge string
	redirect  string
	Account   string                    // ID of the default list
	Revoked   bool                      // the login has expired
	Fail      string                    // answer with 403 to paths that contain it
	tasks     map[string]map[string]any // by "list/task"
	order     []string
}

// New starts a server and makes package source use it during the test.
func New(t *testing.T) *Server {
	s := &Server{Account: "home", tasks: map[string]map[string]any{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	restore := source.UseGoogleServer(s.URL)
	t.Cleanup(func() { restore(); s.Close() })
	return s
}

// Set adds or replaces a task. The path is "list/task".
func (s *Server) Set(path string, task map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, id, _ := strings.Cut(path, "/")
	task["id"] = id
	if task["status"] == nil {
		task["status"] = "needsAction"
	}
	if s.tasks[path] == nil {
		s.order = append(s.order, path)
	}
	s.tasks[path] = task
}

// Status returns the status of a task.
func (s *Server) Status(path string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprint(s.tasks[path]["status"])
}

// Login does what the login page does: it checks the address and returns where
// the browser is sent.
func (s *Server) Login(address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	q := u.Query()
	if u.Path != "/auth" || q.Get("client_id") != "client" || q.Get("code_challenge_method") != "S256" || q.Get("access_type") != "offline" ||
		!strings.HasSuffix(q.Get("scope"), "/auth/tasks") || !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") {
		return "", fmt.Errorf("unexpected login page %s", address)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.challenge, s.redirect = q.Get("code_challenge"), q.Get("redirect_uri")
	return s.redirect + "?" + url.Values{"state": {q.Get("state")}, "code": {"code"}}.Encode(), nil
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	answer := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	fail := func(code int, message string) {
		answer(code, map[string]any{"error": map[string]any{"code": code, "message": message}})
	}
	if r.URL.Path == "/token" {
		sum := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
		known := r.PostFormValue("client_id") == "client" && r.PostFormValue("client_secret") == "secret"
		switch {
		case known && r.PostFormValue("grant_type") == "authorization_code" && r.PostFormValue("code") == "code" &&
			r.PostFormValue("redirect_uri") == s.redirect && base64.RawURLEncoding.EncodeToString(sum[:]) == s.challenge:
			s.Revoked = false
			answer(200, map[string]any{"access_token": "access", "refresh_token": "refresh"})
		case known && r.PostFormValue("grant_type") == "refresh_token" && r.PostFormValue("refresh_token") == "refresh" && !s.Revoked:
			answer(200, map[string]any{"access_token": "access"})
		default:
			answer(400, map[string]any{"error": "invalid_grant", "error_description": "Bad Request"})
		}
		return
	}
	if r.Header.Get("Authorization") != "Bearer access" {
		fail(401, "no access")
		return
	}
	if s.Fail != "" && strings.Contains(r.URL.Path, s.Fail) {
		fail(403, "Rate Limit Exceeded")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/tasks/v1/")
	switch {
	case path == "users/@me/lists/@default":
		answer(200, map[string]any{"id": s.Account, "title": "Home"})
	case path == "users/@me/lists":
		if r.URL.Query().Get("pageToken") == "" {
			answer(200, map[string]any{"items": []any{map[string]any{"id": "home", "title": "My Home"}}, "nextPageToken": "2"})
		} else {
			answer(200, map[string]any{"items": []any{map[string]any{"id": "work", "title": "Work"}}})
		}
	case strings.HasPrefix(path, "lists/") && strings.HasSuffix(path, "/tasks"):
		// One task per page
		list, after := strings.TrimSuffix(strings.TrimPrefix(path, "lists/"), "tasks"), r.URL.Query().Get("pageToken")
		var found []map[string]any
		for _, p := range s.order {
			if after != "" {
				if p == after {
					after = ""
				}
				continue
			}
			if strings.HasPrefix(p, list) && s.tasks[p]["status"] != "completed" && s.tasks[p]["deleted"] == nil {
				if len(found) > 0 {
					answer(200, map[string]any{"items": found, "nextPageToken": list + fmt.Sprint(found[0]["id"])})
					return
				}
				found = append(found, s.tasks[p])
			}
		}
		answer(200, map[string]any{"items": found})
	default:
		task := s.tasks[strings.Replace(strings.TrimPrefix(path, "lists/"), "/tasks/", "/", 1)]
		if task == nil {
			fail(404, "Task not found.")
			return
		}
		if r.Method == http.MethodPatch {
			var change map[string]any
			_ = json.NewDecoder(r.Body).Decode(&change)
			for k, v := range change {
				task[k] = v
			}
		}
		answer(200, task)
	}
}
