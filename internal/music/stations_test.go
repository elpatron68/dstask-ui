package music

import (
	"maps"
	"reflect"
	"testing"
)

func TestKnownStations(t *testing.T) {
	radio := func(name string) TaskMusic { return TaskMusic{Type: "radio", Name: name, URL: "https://" + name} }
	m := &Map{Tasks: map[string]TaskMusic{"1": radio("b"), "2": radio("b"), "3": radio("A"), "4": {Type: "folder", Path: "x"}}}
	expect := func(what string, names ...string) {
		t.Helper()
		var got []string
		for _, s := range m.Known() {
			got = append(got, s.Name)
		}
		if !reflect.DeepEqual(got, names) {
			t.Errorf("%s: %v, want %v", what, got, names)
		}
	}
	change := func(f func()) {
		before := maps.Clone(m.Tasks)
		f()
		m.Track(before)
	}
	expect("stations of tasks", "A", "b")
	change(func() { m.Tasks["3"] = radio("c"); delete(m.Tasks, "1") })
	expect("replaced station is remembered", "A", "b", "c")
	if !m.Hide("https://b") || m.Hide("https://b") || m.Hide("https://unknown") {
		t.Error("hide")
	}
	expect("hidden, although a task has it", "A", "c")
	change(func() { v := m.Tasks["2"]; v.Volume = .5; m.Tasks["2"] = v })
	change(func() { delete(m.Tasks, "2") })
	expect("still hidden", "A", "c")
	change(func() { m.Tasks["5"] = radio("b") })
	expect("used again", "A", "b", "c")
}

func TestMergeStationList(t *testing.T) {
	type list = map[string]Station
	a, hidden := Station{Name: "a"}, Station{Name: "a", Hidden: true}
	for name, tc := range map[string]struct{ base, ours, theirs, want list }{
		"both added":           {nil, list{"a": a}, list{"b": a}, list{"a": a, "b": a}},
		"hidden here":          {list{"a": a}, list{"a": hidden}, list{"a": a}, list{"a": hidden}},
		"hidden there":         {list{"a": a}, list{"a": a}, list{"a": hidden}, list{"a": hidden}},
		"dropped by old there": {list{"a": hidden}, list{"a": hidden}, nil, list{"a": hidden}},
		"dropped by old here":  {list{"a": hidden}, nil, list{"a": hidden}, list{"a": hidden}},
		"none":                 {nil, nil, nil, nil},
	} {
		if got := merge(Map{Stations: tc.base}, Map{Stations: tc.ours}, Map{Stations: tc.theirs}).Stations; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
