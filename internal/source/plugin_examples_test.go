package source

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// loadPython loads a script as plugin "test".
func loadPython(t *testing.T, script string) *Type {
	t.Helper()
	for _, name := range []string{"python3", "python"} {
		// On Windows, python3 may be a link to the store
		if exec.Command(name, "-c", "import sys; sys.exit(sys.version_info < (3, 6))").Run() != nil {
			continue
		}
		path, err := filepath.Abs(script)
		if err != nil {
			t.Fatal(err)
		}
		LoadPlugins(t.TempDir(), map[string][]string{"test": {name, path}})
		t.Cleanup(func() { LoadPlugins("", nil) })
		typ := TypeOf("plugin:test")
		if typ == nil {
			t.Fatalf("%s is not a plugin", script)
		}
		return typ
	}
	t.Skip("Python 3 is not installed")
	return nil
}

// The first plugin in the documentation has to work as it is.
func TestPluginInDocumentation(t *testing.T) {
	doc, err := os.ReadFile("../../docs/plugins.md")
	if err != nil {
		t.Fatal(err)
	}
	_, code, _ := strings.Cut(strings.ReplaceAll(string(doc), "\r\n", "\n"), "```python\n")
	code, _, _ = strings.Cut(code, "```")
	path := filepath.Join(t.TempDir(), "hello.py")
	if err := os.WriteFile(path, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	typ := loadPython(t, path)
	p, err := Config{Type: typ.ID}.Open()
	if err != nil {
		t.Fatal(err)
	}
	if items, err := p.List(context.Background()); err != nil || len(items) != 1 || typ.Name != "Hello" || !items[0].ReadOnly {
		t.Errorf("%+v %+v %v", typ, items, err)
	}
}

func TestPluginWebServiceTemplate(t *testing.T) {
	loadPython(t, "../../examples/plugins/webservice.py")
	done, fail := map[string]bool{"1": false, "2": false, "3/ü": false, "4": true}, ""
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("a redirect was followed, token %q", r.Header.Get("Authorization"))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		task := func(id string) map[string]any {
			return map[string]any{"id": id, "title": "Task ü " + id, "text": nil, "due": "2027-01-15", "done": done[id]}
		}
		id, single := strings.CutPrefix(r.URL.Path, "/api/tasks/")
		_, exists := done[id]
		var answer any
		switch {
		case r.Header.Get("Authorization") != "Bearer tok123":
			w.WriteHeader(401)
			return
		case fail == "redirect":
			http.Redirect(w, r, other.URL, http.StatusFound)
			return
		case fail != "" && (single || r.URL.Query().Get("page") == fail):
			w.WriteHeader(500)
			return
		case single && !exists:
			w.WriteHeader(404)
			return
		case single:
			if r.Method == http.MethodPatch {
				var change struct{ Done bool }
				if err := json.NewDecoder(r.Body).Decode(&change); err != nil {
					t.Error(err)
				}
				done[id] = change.Done
			}
			answer = task(id)
		default: // task 2 is on both pages
			answer = map[string][]any{"1": {task("1"), task("2")}, "2": {task("2"), task("3/ü")}, "3": {}}[r.URL.Query().Get("page")]
		}
		_ = json.NewEncoder(w).Encode(answer)
	}))
	defer srv.Close()

	open := func(server, token string) Provider {
		t.Helper()
		c := Config{Type: "plugin:test"}
		if err := c.SetFields(func(id string) string { return map[string]string{"server": server, "token": token}[id] }); err != nil {
			t.Fatal(err)
		}
		p, err := c.Open()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	ctx := context.Background()
	p := open(srv.URL+"/", "tok123")
	items, err := p.List(ctx)
	if err != nil || len(items) != 3 || items[2].ID != "3/ü" || items[2].Title != "Task ü 3/ü" || items[0].Due.IsZero() {
		t.Fatalf("list: %+v %v", items, err)
	}
	if got, err := p.Get(ctx, []Item{{ID: "4"}, {ID: "gone"}}); err != nil || len(got) != 1 || !got[0].Done {
		t.Errorf("get: %+v %v", got, err)
	}
	for _, want := range []bool{true, true, false} {
		if err := p.SetDone(ctx, items[2], want); err != nil || done["3/ü"] != want {
			t.Errorf("set done %v: %v", want, err)
		}
	}
	if _, err := open(srv.URL, "wrong").List(ctx); err == nil || !strings.Contains(err.Error(), "rejects the token") {
		t.Errorf("wrong token: %v", err)
	}
	if _, err := open("http://tasks.example.com", "tok123").List(ctx); err == nil || !strings.Contains(err.Error(), "https://") {
		t.Errorf("unencrypted: %v", err)
	}
	for _, fail = range []string{"2", "redirect"} {
		if items, err := p.List(ctx); err == nil {
			t.Errorf("%s: incomplete list %v", fail, fmt.Sprint(items))
		}
		if _, err := p.Get(ctx, items[:1]); err == nil {
			t.Errorf("%s: failure ignored", fail)
		}
	}
}
