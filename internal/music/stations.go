package music

import (
	"cmp"
	"slices"
	"strings"
)

// Station is an entry of the list of previous stations. An entry is never
// deleted but hidden: older versions of the app drop the whole list, and a merge
// could not tell this from a removal.
type Station struct {
	Name   string `yaml:"name,omitempty"`
	Hidden bool   `yaml:"hidden,omitempty"`
}

// KnownStation is a station that the user can select again.
type KnownStation struct{ Name, URL string }

func (t TaskMusic) isStation() bool { return t.Type == "radio" && t.URL != "" }

// Known returns the stations of all tasks and the remembered ones by name.
func (m *Map) Known() []KnownStation {
	names := map[string]string{}
	for url, s := range m.Stations {
		if !s.Hidden {
			names[url] = s.Name
		}
	}
	for _, t := range m.Tasks {
		// The smallest name wins, so that the order of the map does not matter
		if name, found := names[t.URL]; t.isStation() && !m.Stations[t.URL].Hidden &&
			(!found || name == "" || m.Stations[t.URL].Name == "" && t.Name != "" && t.Name < name) {
			names[t.URL] = t.Name
		}
	}
	var known []KnownStation
	for url, name := range names {
		known = append(known, KnownStation{Name: name, URL: url})
	}
	slices.SortFunc(known, func(a, b KnownStation) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.URL, b.URL))
	})
	return known
}

// Remember adds a station to the list, also if it was hidden.
func (m *Map) Remember(t TaskMusic) {
	if t.isStation() {
		m.set(t.URL, Station{Name: t.Name})
	}
}

// Hide removes a station from the list. Tasks keep it.
func (m *Map) Hide(url string) bool {
	for _, s := range m.Known() {
		if s.URL == url {
			m.set(url, Station{Name: s.Name, Hidden: true})
			return true
		}
	}
	return false
}

func (m *Map) set(url string, s Station) {
	if m.Stations == nil {
		m.Stations = map[string]Station{}
	}
	m.Stations[url] = s
}

// Track updates the list after the stations of tasks have changed: a station
// that a task loses is remembered, and a hidden one that a task gets returns.
func (m *Map) Track(before map[string]TaskMusic) {
	for id, t := range before {
		if _, listed := m.Stations[t.URL]; !listed && m.Tasks[id].URL != t.URL {
			m.Remember(t)
		}
	}
	for id, t := range m.Tasks {
		if m.Stations[t.URL].Hidden && before[id].URL != t.URL {
			m.Remember(t)
		}
	}
}
