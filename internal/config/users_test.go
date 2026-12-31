package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddFirstUser(t *testing.T) {
	const hash = "$2a$10$abc"
	for name, content := range map[string]string{
		"created by the app": "listen: 127.0.0.1:1\nusers: []\nrepos: {}\nautoSync: false\n",
		"with comments":      "# my settings\nlisten: 127.0.0.1:1   # local\nusers:\n  # - username: \"x\"\nrepos:\n  anna: \"~/.dstask\"\nautoSync: false\n",
		"without users":      "# my settings\nlisten: 127.0.0.1:1\nautoSync: false\n",
	} {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := addFirstUser(path, "anna", hash); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		cfg, err := Load(path)
		if err != nil || len(cfg.Users) != 1 || cfg.Users[0] != (UserConfig{"anna", hash}) || cfg.Listen != "127.0.0.1:1" || cfg.AutoSync {
			t.Errorf("%s: %+v %v", name, cfg, err)
		}
		data, _ := os.ReadFile(path)
		if strings.Contains(content, "# my settings") && !strings.Contains(string(data), "# my settings") {
			t.Errorf("%s: comment lost: %s", name, data)
		}
		if err := addFirstUser(path, "eve", hash); err == nil {
			t.Errorf("%s: existing users were replaced", name)
		}
	}
	for _, content := range []string{"", "# only a comment\n"} {
		path := filepath.Join(t.TempDir(), "config.yaml")
		os.WriteFile(path, []byte(content), 0o644)
		if err := addFirstUser(path, "anna", hash); err != nil {
			t.Errorf("%q: %v", content, err)
		}
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(path, []byte("- a\n"), 0o644)
	if err := addFirstUser(path, "anna", hash); err == nil {
		t.Error("a list was accepted")
	}
	if data, _ := os.ReadFile(path); string(data) != "- a\n" {
		t.Error("the file was changed in spite of the error")
	}
}
