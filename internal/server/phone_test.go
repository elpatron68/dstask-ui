package server

import (
	"strings"
	"testing"
)

// On phones, the filters are folded, but not if they limit the list.
func TestDstask_PhoneFilters(t *testing.T) {
	h, _, run := newDstaskServer(t)
	run("add", "TaskA", "+red")
	for query, open := range map[string]bool{"": false, "&q=task": false, "&tag=red": true, "&priority=P2": true, "&dueFilterType=none": true} {
		body := getAsAdmin(h, "/open?html=1"+query).Body.String()
		if got := strings.Contains(body, `id="filterForm" class="open"`); got != open {
			t.Errorf("%q: filters open %v, want %v", query, got, open)
		}
		if got := strings.Contains(body, `class="phone" aria-expanded="true"`); got != open {
			t.Errorf("%q: button expanded %v, want %v", query, got, open)
		}
	}
}
