package dstask

import "testing"

func TestCheckRemoteURL(t *testing.T) {
	for _, address := range []string{"https://example.com/a.git", "git@example.com:a/b.git", "ssh://git@[::1]/a", "/srv/a.git", `C:\repos\a`, "user@[fe80::1]:a"} {
		if err := checkRemoteURL(address); err != nil {
			t.Errorf("%s refused", address)
		}
	}
	for _, address := range []string{"", "--upload-pack=touch x", "-c", "ext::sh -c x", "a\nb"} {
		if err := checkRemoteURL(address); err == nil {
			t.Errorf("%q accepted", address)
		}
	}
}

func TestRedactURL(t *testing.T) {
	for address, want := range map[string]string{
		"https://me:secret@example.com/a": "https://me:xxxxx@example.com/a",
		"https://token@example.com/a":     "https://xxxxx@example.com/a",
		"https://example.com/a":           "https://example.com/a",
		"ssh://git@example.com/a":         "ssh://git@example.com/a",
		"git@example.com:a":               "git@example.com:a",
		"https://me:se cret@exa mple/%zz": "(invalid address)",
	} {
		if got := RedactURL(address); got != want {
			t.Errorf("%s: %s, want %s", address, got, want)
		}
	}
}
