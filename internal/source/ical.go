package source

import (
	"errors"
	"net/url"
	"strings"
	"time"
	_ "time/tzdata" // Windows has no time zone database
)

// icalLine is a content line of an iCalendar file. raw is its original text
// with folding and line breaks, so that a file can be written back unchanged.
type icalLine struct {
	raw, name, value string
	params           map[string]string
}

func parseICal(data string) []icalLine {
	var lines []icalLine
	for _, raw := range strings.SplitAfter(data, "\n") {
		if n := len(lines); n > 0 && (strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t")) {
			lines[n-1].raw += raw
			lines[n-1].value += strings.TrimRight(raw[1:], "\r\n")
		} else if raw != "" {
			lines = append(lines, icalLine{raw: raw, value: strings.TrimRight(raw, "\r\n")})
		}
	}
	for i := range lines {
		lines[i].split()
	}
	return lines
}

// split separates name, parameters and value, which are all in value before.
func (l *icalLine) split() {
	var parts []string
	quoted, start := false, 0
	for i, c := range l.value {
		if c == '"' {
			quoted = !quoted
		}
		if quoted || c != ';' && c != ':' {
			continue
		}
		parts = append(parts, l.value[start:i])
		start = i + 1
		if c == ':' {
			break
		}
	}
	if len(parts) == 0 {
		return
	}
	l.name, l.value = strings.ToUpper(parts[0]), l.value[start:]
	l.params = map[string]string{}
	for _, p := range parts[1:] {
		name, value, _ := strings.Cut(p, "=")
		l.params[strings.ToUpper(name)] = strings.Trim(value, `"`)
	}
}

var icalText = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\N`, "\n", `\,`, ",", `\;`, ";")

// time returns a date or time. Dates and times without a zone are local.
func (l icalLine) time() time.Time {
	value, zone := strings.TrimSpace(l.value), time.Local
	if name := l.params["TZID"]; name != "" {
		// Some programs put a prefix before the name: /example.org/Europe/Berlin
		for name = strings.TrimPrefix(name, "/"); name != ""; {
			if z, err := time.LoadLocation(name); err == nil {
				zone = z
				break
			}
			_, name, _ = strings.Cut(name, "/")
		}
	}
	for _, layout := range []string{"20060102", "20060102T150405"} {
		if t, err := time.ParseInLocation(layout, value, zone); err == nil {
			return t
		}
	}
	t, _ := time.Parse("20060102T150405Z", value)
	return t
}

// todo is the VTODO of a calendar object. It contains the position of its
// lines, without those of nested components such as alarms.
type todo struct {
	lines []icalLine
	begin int
	props []int
}

// findTodo returns the task of a calendar object. Changed occurrences of a
// repeating task are further components with a RECURRENCE-ID.
func findTodo(lines []icalLine) (todo, bool) {
	var all []todo
	var open []string
	for i, l := range lines {
		switch name := strings.ToUpper(strings.TrimSpace(l.value)); {
		case l.name == "BEGIN":
			open = append(open, name)
			if len(open) == 2 && name == "VTODO" {
				all = append(all, todo{lines: lines, begin: i})
			}
		case l.name == "END":
			if len(open) == 0 || open[len(open)-1] != name {
				return todo{}, false
			}
			open = open[:len(open)-1]
		case len(open) == 2 && open[1] == "VTODO":
			all[len(all)-1].props = append(all[len(all)-1].props, i)
		}
	}
	if len(open) != 0 || len(all) == 0 {
		return todo{}, false
	}
	for _, t := range all {
		if !t.has("RECURRENCE-ID") {
			return t, true
		}
	}
	return all[0], true
}

func (t todo) get(name string) icalLine {
	for _, i := range t.props {
		if t.lines[i].name == name {
			return t.lines[i]
		}
	}
	return icalLine{}
}

func (t todo) has(name string) bool { return t.get(name).name != "" }

func (t todo) text(name string) string { return icalText.Replace(t.get(name).value) }

func (t todo) repeats() bool {
	return t.has("RRULE") || t.has("RDATE") || t.has("RECURRENCE-ID")
}

func (t todo) done() bool {
	switch strings.ToUpper(strings.TrimSpace(t.get("STATUS").value)) {
	case "":
		return t.has("COMPLETED")
	case "COMPLETED", "CANCELLED":
		return true
	}
	return false
}

func (t todo) item() Item {
	it := Item{ID: strings.TrimSpace(t.text("UID")), Title: t.text("SUMMARY"), Body: t.text("DESCRIPTION"),
		Created: t.get("CREATED").time(), Due: t.get("DUE").time(), Done: t.done(), ReadOnly: t.repeats(), Repeats: t.repeats()}
	if u, err := url.Parse(strings.TrimSpace(t.get("URL").value)); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
		it.URL = u.String()
	}
	return it
}

// setDone returns the calendar object with another state of its task. All other
// lines stay as they are, because they may mean something to other programs.
func (t todo) setDone(done bool, now time.Time) (string, error) {
	if t.repeats() {
		return "", errors.New("repeating tasks cannot be completed from here")
	}
	stamp := now.UTC().Format("20060102T150405Z")
	set := []string{"DTSTAMP:" + stamp, "LAST-MODIFIED:" + stamp}
	if done {
		set = append(set, "STATUS:COMPLETED", "COMPLETED:"+stamp, "PERCENT-COMPLETE:100")
	} else {
		set = append(set, "STATUS:NEEDS-ACTION")
	}
	replaced := map[int]bool{}
	for _, i := range t.props {
		switch t.lines[i].name {
		case "DTSTAMP", "LAST-MODIFIED", "STATUS", "COMPLETED", "PERCENT-COMPLETE":
			replaced[i] = true
		}
	}
	newline := "\n"
	if strings.HasSuffix(t.lines[t.begin].raw, "\r\n") {
		newline = "\r\n"
	}
	var b strings.Builder
	for i, l := range t.lines {
		if !replaced[i] {
			b.WriteString(l.raw)
		}
		if i == t.begin {
			b.WriteString(strings.Join(set, newline) + newline)
		}
	}
	return b.String(), nil
}
