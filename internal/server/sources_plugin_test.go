package server

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/elpatron68/dstask-ui/internal/source"
)

// Uses the example plugin, so that it keeps working as documented.
func TestDstask_SourcesPlugin(t *testing.T) {
	python := ""
	for _, name := range []string{"python3", "python"} {
		// On Windows, python3 may be a link to the store
		if exec.Command(name, "-c", "import sys; sys.exit(sys.version_info < (3, 6))").Run() == nil {
			python = name
			break
		}
	}
	if python == "" {
		t.Skip("Python 3 is not installed")
	}
	script, err := filepath.Abs("../../examples/plugins/todotxt.py")
	if err != nil {
		t.Fatal(err)
	}
	source.LoadPlugins(t.TempDir(), map[string][]string{"todotxt": {python, script}})
	t.Cleanup(func() { source.LoadPlugins("", nil) })
	file := filepath.Join(t.TempDir(), "todo ü.txt")
	const text = "(A) 2026-12-30 Käse +Haus due:2027-01-15 @shop\r\nx 2026-12-31 2026-12-01 Old\r\nTwo\r\n\r\nLast"
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	s, post, run := newDstaskTestServer(t, t.TempDir())
	s.UseDataDir(t.TempDir())
	setReportDelay(s, 0)

	page := getAsAdmin(s.Handler(), "/sources").Body.String()
	for _, want := range []string{`<option value="plugin:todotxt">todo.txt</option>`, `name="field-plugin:todotxt-file"`, "This is a plugin"} {
		if !strings.Contains(page, want) {
			t.Errorf("%q missing on the page", want)
		}
	}
	post("/sources", url.Values{"type": {"plugin:todotxt"}, "field-plugin:todotxt-file": {file}, "close": {"1"}, "token": {"ignored"}})
	configs, _ := s.sources.store.Sources("admin")
	if len(configs) != 1 || configs[0].Token != "" || configs[0].Fields["file"] != file {
		t.Fatalf("source: %+v", configs)
	}
	id := configs[0].ID
	if body := getAsAdmin(s.Handler(), "/sources/"+id+"/preview").Body.String(); !strings.Contains(body, "3 tasks will be added") || !strings.Contains(body, "Last (todo ü.txt)") {
		t.Error("wrong preview")
	}
	post("/sources/"+id+"/confirm", nil)
	content := func() string {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return regexp.MustCompile(`x \d{4}-\d\d-\d\d \d{4}-\d\d-\d\d K`).ReplaceAllString(string(data), "x TODAY 2026-12-30 K")
	}
	act := func(command, action string) {
		t.Helper()
		tasks, _ := decodeTasksJSONFlexible(run(command, "--"))
		for _, task := range tasks {
			if strings.HasPrefix(str(task["summary"]), "Käse") {
				if str(task["project"]) != "haus" || !strings.HasPrefix(str(task["due"]), "2027-01-1") || !strings.Contains(run(command, "+todotxt"), "Käse") {
					t.Errorf("task %v", task)
				}
				post("/tasks/"+str(firstOf(task, "id", "ID"))+"/"+action, nil)
				post("/sources/"+id+"/sync", nil)
				return
			}
		}
		t.Fatalf("task missing in %s", command)
	}
	act("show-open", "done")
	if got, want := content(), strings.Replace(text, "(A) 2026-12-30 Käse +Haus due:2027-01-15 @shop", "x TODAY 2026-12-30 Käse +Haus due:2027-01-15 @shop pri:A", 1); got != want {
		t.Errorf("completed:\n%q\nwant\n%q", got, want)
	}
	// Reopened in the file
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	post("/sources/"+id+"/sync", nil)
	if !strings.Contains(run("show-open", "--"), "Käse") {
		t.Error("not reopened")
	}
	post("/sources/"+id+"/fields", url.Values{"field-plugin:todotxt-file": {"/other"}})
	if configs, _ := s.sources.store.Sources("admin"); configs[0].Fields["file"] != file {
		t.Error("the key field was changed")
	}
	source.LoadPlugins("", nil)
	if body := getAsAdmin(s.Handler(), "/sources").Body.String(); !strings.Contains(body, "/sources/"+id+"/remove") {
		t.Error("a source without its plugin cannot be removed")
	}
}
