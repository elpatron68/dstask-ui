package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveHomeExpandsPaths(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	t.Setenv("DSTWEB_TEST_DIR", dir)
	paths := map[string]string{"~/.dstask": home, "~": home, "~/sub/.dstask": filepath.Join(home, "sub"), "$DSTWEB_TEST_DIR/.dstask": dir}
	if runtime.GOOS == "windows" {
		paths[`%DSTWEB_TEST_DIR%\.dstask`] = dir
		paths[`%USERPROFILE%`] = home
		paths[`~\.dstask`] = home
	}
	for path, want := range paths {
		got, ok := ResolveHomeForUsername(&Config{Repos: map[string]string{"u": path}}, "u")
		if !ok || got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
	if got := expandPercent(`%DSTWEB_TEST_DIR%/50%/%DSTWEB_NOT_SET%`); got != dir+`/50%/%DSTWEB_NOT_SET%` {
		t.Error(got)
	}
}
