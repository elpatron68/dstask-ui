package server

import (
	"net/url"
	"reflect"
	"testing"
)

func TestModifyArgs(t *testing.T) {
	task := map[string]any{
		"tags": []any{"work", "home"}, "project": "demo", "priority": "P2",
		"due": "2027-01-01T00:00:00+01:00",
	}
	// What the browser submits if nothing was changed
	unchanged := func() url.Values {
		return url.Values{"tagsExisting": {"work", "home"}, "tags": {""}, "projectSelect": {"demo"},
			"project": {""}, "priority": {"P2"}, "dueDate": {"2027-01-01"}, "due": {""}}
	}
	cases := []struct {
		name string
		form func(url.Values)
		want []string
	}{
		{"unchanged", func(f url.Values) {}, nil},
		{"remove tag", func(f url.Values) { f["tagsExisting"] = []string{"work"} }, []string{"-home"}},
		{"add tags", func(f url.Values) { f.Set("tags", "New Tag, +x, work") }, []string{"+new-tag", "+x"}},
		{"clear project", func(f url.Values) { f.Set("projectSelect", "") }, []string{"-project:demo"}},
		{"select project", func(f url.Values) { f.Set("projectSelect", "other") }, []string{"project:other"}},
		{"typed project wins", func(f url.Values) { f.Set("project", "my project") }, []string{"project:my project"}},
		{"priority", func(f url.Values) { f.Set("priority", "P0") }, []string{"P0"}},
		{"clear due", func(f url.Values) { f.Set("dueDate", "") }, []string{"due:none"}},
		{"change due date", func(f url.Values) { f.Set("dueDate", "2027-02-03") }, []string{"due:2027-02-03"}},
		{"typed due wins", func(f url.Values) { f.Set("due", "friday") }, []string{"due:friday"}},
		{"partial form removes nothing", func(f url.Values) {
			for k := range f {
				delete(f, k)
			}
			f.Set("priority", "P1")
		}, []string{"P1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			form := unchanged()
			tc.form(form)
			if got := modifyArgs(form, task); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestModifyArgs_SelectedProjectReplacesPrefilledText(t *testing.T) {
	// The current project is prefilled as text if it is not in the select list
	form := url.Values{"projectSelect": {"other"}, "project": {"demo"}}
	got := modifyArgs(form, map[string]any{"project": "demo"})
	if want := []string{"project:other"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestChangedFields(t *testing.T) {
	task := map[string]any{"summary": "Old", "notes": "a\nb"}
	cases := []struct {
		name string
		form url.Values
		want map[string]string
	}{
		{"unchanged with CRLF", url.Values{"summary": {"Old"}, "notes": {"a\r\nb"}}, map[string]string{}},
		{"summary", url.Values{"summary": {"New and/or old"}}, map[string]string{"summary": "New and/or old"}},
		{"clear notes", url.Values{"summary": {"Old"}, "notes": {""}}, map[string]string{"notes": ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := changedFields(tc.form, task); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
