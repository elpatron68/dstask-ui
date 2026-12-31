package source

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestMain also acts as a plugin: the argument after "plugin" selects what it does.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "plugin" {
		testPlugin(os.Args[2])
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func testPlugin(mode string) {
	var r pluginRequest
	if err := json.NewDecoder(os.Stdin).Decode(&r); err != nil || r.Protocol != 1 {
		fmt.Println(`{"error":"bad request"}`)
		return
	}
	if r.Operation == "describe" {
		switch mode {
		case "old":
			fmt.Println(`{"protocol":2,"name":"x"}`)
		case "badfield":
			fmt.Println(`{"protocol":1,"fields":[{"id":"A b"}]}`)
		case "secretkey":
			fmt.Println(`{"protocol":1,"fields":[{"id":"a","key":true,"secret":true,"required":true}]}`)
		default:
			fmt.Println(`{"protocol":1,"name":"Test ` + mode + `","help":"<b>help</b>","help_url":"javascript:x","fields":[{"id":"server","label":"Server","required":true,"key":true},{"id":"token","label":"Token","secret":true,"required":true},{"id":"note"}]}`)
		}
		return
	}
	if os.Getenv("DSTWEB_PASS") != "" {
		fmt.Println(`{"error":"the password of the app was passed on"}`)
		return
	}
	switch mode {
	case "nolist":
		fmt.Println(`{}`)
	case "text":
		fmt.Println(`hello`)
	case "crash":
		fmt.Fprintln(os.Stderr, "token is "+r.Fields["token"])
		os.Exit(3)
	case "error":
		fmt.Printf(`{"error":"wrong token %s"}`, r.Fields["token"])
	case "hang":
		time.Sleep(time.Minute)
	case "large":
		for i := 0; i < 25; i++ {
			fmt.Print(strings.Repeat(" ", 1<<20))
		}
	case "twice":
		fmt.Println(`{"items":[{"id":"1"},{"id":"1"}]}`)
	case "date":
		fmt.Println(`{"items":[{"id":"1","due":"tomorrow"}]}`)
	case "ok", "unsure":
		switch {
		case r.Operation == "set_done" && mode == "ok" && r.Item.Ref == "r/1":
			fmt.Printf(`{"done":%v}`, *r.Done)
		case r.Operation == "set_done":
			fmt.Println(`{}`)
		case r.Operation == "get":
			fmt.Println(`{"items":[{"id":"3","done":true},{"id":"not asked"}]}`)
		default:
			fmt.Printf(`{"items":[{"id":"1","ref":"r/1","title":%q,"url":"https://e.example","due":"2027-01-15","created":"2026-12-31T10:00:00Z","new property":1},{"id":"2","url":"javascript:x","repeats":true,"read_only":true},{"id":"3","done":true}]}`, r.Fields["server"])
		}
	}
}

func loadTestPlugins(t *testing.T, modes ...string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	commands := map[string][]string{}
	for _, mode := range modes {
		commands[mode] = []string{self, "plugin", mode}
	}
	LoadPlugins(t.TempDir(), commands)
	t.Cleanup(func() { LoadPlugins("", nil) })
}

func TestPlugin(t *testing.T) {
	t.Setenv("DSTWEB_PASS", "secret")
	modes := []string{"ok", "unsure", "nolist", "text", "crash", "error", "large", "twice", "date", "hang"}
	loadTestPlugins(t, append(modes, "old", "badfield", "secretkey", "Bad Name")...)
	if got := len(AllTypes()) - len(Types); got != len(modes) {
		t.Errorf("%d plugins loaded, want %d", got, len(modes))
	}
	typ := TypeOf("plugin:ok")
	if typ == nil || typ.Name != "Test ok" || typ.HelpURL != "" || typ.UsesToken() || typ.HasLogin() || typ.Fields[2].Label != "note" {
		t.Fatalf("type %+v", typ)
	}
	config := func(mode string) Config {
		t.Helper()
		c := Config{Type: "plugin:" + mode}
		if err := c.SetFields(func(id string) string { return map[string]string{"server": " s1 ", "token": "tok123"}[id] }); err != nil {
			t.Fatal(err)
		}
		return c
	}
	ctx := context.Background()
	c := config("ok")
	if !reflect.DeepEqual(c.Fields, map[string]string{"server": "s1", "token": "tok123"}) || c.Tag() != "ok" || c.Name() != "Test ok" {
		t.Errorf("config %+v", c)
	}
	p, err := c.Open()
	if err != nil {
		t.Fatal(err)
	}
	items, err := p.List(ctx)
	if err != nil || len(items) != 2 {
		t.Fatalf("list: %+v %v", items, err)
	}
	if i := items[0]; i.ID != "1" || i.Ref != "r/1" || i.Title != "s1" || i.URL == "" || i.Created.IsZero() || !i.Due.Equal(time.Date(2027, 1, 15, 0, 0, 0, 0, time.Local)) {
		t.Errorf("item %+v", i)
	}
	if i := items[1]; i.Ref != "2" || i.URL != "" || !i.Repeats || !i.ReadOnly {
		t.Errorf("item %+v", i)
	}
	if got, err := p.Get(ctx, []Item{{ID: "3"}, {ID: "4"}}); err != nil || len(got) != 1 || !got[0].Done {
		t.Errorf("get: %+v %v", got, err)
	}
	for _, done := range []bool{true, false} {
		if err := p.SetDone(ctx, items[0], done); err != nil {
			t.Error(err)
		}
	}
	unsure, _ := config("unsure").Open()
	if err := unsure.SetDone(ctx, items[0], true); err == nil {
		t.Error("missing confirmation accepted")
	}
	for mode, want := range map[string]string{"nolist": "list of items", "text": "JSON", "crash": "exit status 3", "error": "wrong token ***", "large": "too much output", "twice": "repeated ID", "date": "invalid date"} {
		p, _ := config(mode).Open()
		if items, err := p.List(ctx); err == nil || items != nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "tok123") {
			t.Errorf("%s: %v %v", mode, items, err)
		}
	}
	hang, _ := config("hang").Open()
	short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := hang.List(short); err == nil || !strings.Contains(err.Error(), "in time") || time.Since(start) > 10*time.Second {
		t.Errorf("hanging plugin: %v after %v", err, time.Since(start))
	}

	// Later changes: key fields stay, an empty secret keeps the previous one
	key := c.Key()
	if err := c.SetFields(func(id string) string { return map[string]string{"server": "s2", "note": "n"}[id] }); err != nil ||
		!reflect.DeepEqual(c.Fields, map[string]string{"server": "s1", "token": "tok123", "note": "n"}) || c.Key() != key {
		t.Errorf("changed: %+v %v", c, err)
	}
	missing := Config{Type: "plugin:ok"}
	if err := missing.SetFields(func(string) string { return "" }); err == nil {
		t.Error("missing field accepted")
	}
	LoadPlugins("", nil)
	if _, err := c.Open(); err == nil || !strings.Contains(err.Error(), `"ok" is not available`) || c.Key() != key {
		t.Errorf("removed plugin: %v", err)
	}
}

func TestPluginDirectory(t *testing.T) {
	dir := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	for name, mode := range map[string]os.FileMode{"dstask-web-source-a" + ext: 0o755, "other" + ext: 0o755, "dstask-web-source-b.bat": 0o644} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("not a program"), mode); err != nil {
			t.Fatal(err)
		}
	}
	LoadPlugins(dir, nil)
	if len(AllTypes()) != len(Types) {
		t.Error("a broken program became a plugin")
	}
	if runtime.GOOS == "windows" {
		return
	}
	script := "#!/bin/sh\necho '{\"protocol\":1,\"name\":\"Script\"}'\n"
	if err := os.WriteFile(filepath.Join(dir, "dstask-web-source-c"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	LoadPlugins(dir, nil)
	t.Cleanup(func() { LoadPlugins("", nil) })
	if typ := TypeOf("plugin:c"); typ == nil || typ.Name != "Script" {
		t.Errorf("plugin in the directory not found: %+v", typ)
	}
}
