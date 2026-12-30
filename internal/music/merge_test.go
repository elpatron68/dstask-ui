package music

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestMergeFiles(t *testing.T) {
	st := func(url string, volume float64) TaskMusic {
		return TaskMusic{Type: "radio", Name: url, URL: url, Volume: volume}
	}
	type tasks = map[string]TaskMusic
	for name, tc := range map[string]struct{ base, ours, theirs, want tasks }{
		"both added, no ancestor":      {nil, tasks{"a": st("a", 1)}, tasks{"b": st("b", 1)}, tasks{"a": st("a", 1), "b": st("b", 1)}},
		"volume on both sides":         {tasks{"a": st("a", 1)}, tasks{"a": st("a", .5)}, tasks{"a": st("a", .3)}, tasks{"a": st("a", .5)}},
		"volume here, station there":   {tasks{"a": st("a", 1)}, tasks{"a": st("a", .5)}, tasks{"a": st("x", 1)}, tasks{"a": st("x", .5)}},
		"only theirs changed":          {tasks{"a": st("a", 1)}, tasks{"a": st("a", 1)}, tasks{"a": st("a", .3)}, tasks{"a": st("a", .3)}},
		"removed here":                 {tasks{"a": st("a", 1)}, nil, tasks{"a": st("a", 1)}, tasks{}},
		"removed there":                {tasks{"a": st("a", 1)}, tasks{"a": st("a", 1)}, nil, tasks{}},
		"removed here, changed there":  {tasks{"a": st("a", 1)}, nil, tasks{"a": st("x", 1)}, tasks{"a": st("x", 1)}},
		"numbers converted only there": {tasks{"1": st("a", 1)}, tasks{"1": st("a", 1)}, tasks{"u": st("a", 1)}, tasks{"u": st("a", 1)}},
	} {
		dir := t.TempDir()
		var paths []string
		for i, m := range []tasks{tc.base, tc.ours, tc.theirs} {
			path := filepath.Join(dir, string(rune('0'+i)))
			var data []byte
			if m != nil || i > 0 { // Git passes an empty file if there is no ancestor
				data, _ = yaml.Marshal(Map{Version: i, Tasks: m})
			}
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			paths = append(paths, path)
		}
		if err := MergeFiles(paths[0], paths[1], paths[2]); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		data, _ := os.ReadFile(paths[1])
		var got Map
		if err := yaml.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if got.Version != 2 || !reflect.DeepEqual(got.Tasks, tc.want) {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
	}
	bad := filepath.Join(t.TempDir(), "bad")
	if err := os.WriteFile(bad, []byte("tasks: [oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := MergeFiles(bad, bad, bad); err == nil {
		t.Error("damaged file accepted")
	}
}
