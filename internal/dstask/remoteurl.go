package dstask

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// transportRe matches addresses such as ext::command, for which Git starts a
// program that the address names.
var transportRe = regexp.MustCompile(`^[A-Za-z0-9+.-]+::`)

// checkRemoteURL refuses addresses that Git would not only read as an address.
func checkRemoteURL(address string) error {
	if address == "" || address[0] == '-' || transportRe.MatchString(address) || strings.ContainsFunc(address, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return errors.New("this is not a valid address of a Git repository")
	}
	return nil
}

// RedactURL hides the password or token in the address of a repository.
func RedactURL(address string) string {
	if !strings.Contains(address, "://") {
		return address // git@host:path or a directory
	}
	u, err := url.Parse(address)
	if err != nil {
		return "(invalid address)"
	}
	if _, hasPassword := u.User.Password(); u.User != nil && !hasPassword && u.Scheme != "ssh" {
		u.User = url.User("xxxxx") // a token may stand in place of the user name
	}
	return u.Redacted()
}
