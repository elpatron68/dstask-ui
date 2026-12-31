package dstask

import (
	"fmt"
	"strings"
	"testing"
)

func TestParsePhases(t *testing.T) {
	const a, b = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	// Each change is "time +|- task", or "time undo n" for the n-th change
	for _, c := range []struct {
		name, changes, active, want string
	}{
		{"start and stop", "10 +a, 20 -a, 30 +a, 45 -a", "", "a10-20 a30-45"},
		{"still active", "10 +a, 20 -a, 30 +a", "a", "a10-20 a30-0"},
		{"two tasks", "10 +a, 15 +b, 20 -a, 25 -b", "", "a10-20 b15-25"},
		{"start undone", "10 +a, 12 undo 1", "", ""},
		{"stop undone", "10 +a, 20 -a, 25 undo 2", "a", "a10-0"},
		{"stop undone, later stopped", "10 +a, 20 -a, 25 undo 2, 40 -a", "", "a10-40"},
		{"undo undone", "10 +a, 20 -a, 25 undo 2, 26 undo 3", "", "a10-20"},
		{"commits of two computers in any order", "10 +a, 40 +b, 50 -b, 20 -a", "", "a10-20 b40-50"},
		{"started on two computers", "10 +a, 12 +a, 30 -a", "", "a10-30"},
		{"end lost in a merge", "10 +a, 20 -a, 30 +a", "", "a10-20"},
		{"same second", "10 +a, 10 -a", "", "a10-10"},
	} {
		var log strings.Builder
		names := strings.NewReplacer("a", a, "b", b)
		for i, change := range strings.Split(c.changes, ", ") {
			f := strings.Fields(change)
			body, files := "", ""
			if f[1] == "undo" {
				n := 0
				fmt.Sscan(f[2], &n)
				body = fmt.Sprintf("This reverts commit %040x.\n", n)
				files = "\n\nM\tactive/x.yml\n"
			} else {
				kind := map[byte]string{'+': "A", '-': "D"}[f[1][0]]
				files = "\n\n" + kind + "\tactive/" + names.Replace(f[1][1:]) + ".yml\n"
			}
			fmt.Fprintf(&log, "\x1e%040x\x1f%s\x1f%s\x1f%s", i+1, f[0], body, files)
		}
		active := ""
		if c.active != "" {
			active = "active/" + names.Replace(c.active) + ".yml\n"
		}
		var got []string
		for _, p := range parsePhases(log.String(), active) {
			end := int64(0)
			if !p.End.IsZero() {
				end = p.End.Unix()
			}
			got = append(got, fmt.Sprintf("%s%d-%d", map[string]string{a: "a", b: "b"}[p.UUID], p.Start.Unix(), end))
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s: %q, want %q", c.name, s, c.want)
		}
	}
	if got := parsePhases("", ""); len(got) != 0 {
		t.Errorf("empty history: %v", got)
	}
}
