package source

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// caldav connects to the task lists of a CalDAV server (RFC 4791), such as
// OpenTodo or Nextcloud Tasks. Item.Ref is the path of the calendar object.
type caldav struct {
	client         *http.Client
	server         *url.URL
	user, password string
	lists          []davList // found by List
}

type davList struct {
	path, name string
	readOnly   bool
}

func newCalDAV(c Config) (Provider, error) {
	if c.Server == "" {
		return nil, errors.New("the server address is missing")
	}
	u, err := url.Parse(c.Server)
	if err != nil {
		return nil, err
	}
	client, err := c.client(davClient)
	if err != nil {
		return nil, err
	}
	return &caldav{client: client, server: u, user: c.User, password: c.Token}, nil
}

const (
	davNS    = "DAV:"
	caldavNS = "urn:ietf:params:xml:ns:caldav"
)

type davAnswer struct {
	XMLName   xml.Name `xml:"DAV: multistatus"`
	Responses []struct {
		Href   string `xml:"DAV: href"`
		Status string `xml:"DAV: status"`
		Stats  []struct {
			Status string  `xml:"DAV: status"`
			Prop   davProp `xml:"DAV: prop"`
		} `xml:"DAV: propstat"`
	} `xml:"DAV: response"`
}

type davProp struct {
	Principal string `xml:"DAV: current-user-principal>href"`
	Homes     struct {
		List []string `xml:"DAV: href"`
	} `xml:"urn:ietf:params:xml:ns:caldav calendar-home-set"`
	Name string `xml:"DAV: displayname"`
	Type struct {
		Calendar *struct{} `xml:"urn:ietf:params:xml:ns:caldav calendar"`
	} `xml:"DAV: resourcetype"`
	Components *struct {
		List []struct {
			Name string `xml:"name,attr"`
		} `xml:"urn:ietf:params:xml:ns:caldav comp"`
	} `xml:"urn:ietf:params:xml:ns:caldav supported-calendar-component-set"`
	Privileges *struct {
		List []struct {
			Names []struct{ XMLName xml.Name } `xml:",any"`
		} `xml:"DAV: privilege"`
	} `xml:"DAV: current-user-privilege-set"`
	Data *string `xml:"urn:ietf:params:xml:ns:caldav calendar-data"`
}

func (p davProp) hasTasks() bool {
	if p.Type.Calendar == nil {
		return false
	}
	if p.Components == nil {
		return true // not restricted
	}
	for _, c := range p.Components.List {
		if strings.EqualFold(c.Name, "VTODO") {
			return true
		}
	}
	return false
}

func (p davProp) readOnly() bool {
	if p.Privileges == nil {
		return false // unknown
	}
	for _, privilege := range p.Privileges.List {
		for _, n := range privilege.Names {
			if n.XMLName.Space == davNS && (n.XMLName.Local == "write" || n.XMLName.Local == "write-content" || n.XMLName.Local == "all") {
				return false
			}
		}
	}
	return true
}

// davResource is a resource with the properties that the server returned.
type davResource struct {
	path string // escaped
	prop davProp
}

const (
	propPrincipal = `<d:propfind xmlns:d="DAV:"><d:prop><d:current-user-principal/></d:prop></d:propfind>`
	propHome      = `<d:propfind xmlns:d="DAV:" xmlns:c="` + caldavNS + `"><d:prop><c:calendar-home-set/></d:prop></d:propfind>`
	propLists     = `<d:propfind xmlns:d="DAV:" xmlns:c="` + caldavNS + `"><d:prop><d:resourcetype/><d:displayname/>` +
		`<d:current-user-privilege-set/><c:supported-calendar-component-set/></d:prop></d:propfind>`
	queryOpen = `<c:calendar-query xmlns:d="DAV:" xmlns:c="` + caldavNS + `"><d:prop><d:getetag/><c:calendar-data/></d:prop>` +
		`<c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VTODO"><c:prop-filter name="COMPLETED"><c:is-not-defined/></c:prop-filter>` +
		`</c:comp-filter></c:comp-filter></c:filter></c:calendar-query>`
)

// davClient does not follow redirects: Go would turn PROPFIND into GET.
var davClient = &http.Client{
	Timeout:       requestTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// do sends a request. path is escaped, and the returned one is where the
// request ended after redirects.
func (d *caldav) do(ctx context.Context, method, path, body string, header map[string]string) (data []byte, res *http.Response, final string, err error) {
	for redirects := 0; ; redirects++ {
		target, err := d.url(path)
		if err != nil {
			return nil, nil, "", err
		}
		req, err := http.NewRequestWithContext(ctx, method, target.String(), strings.NewReader(body))
		if err != nil {
			return nil, nil, "", err
		}
		req.SetBasicAuth(d.user, d.password)
		req.Header.Set("User-Agent", "dstask-web")
		for k, v := range header {
			req.Header.Set(k, v)
		}
		res, err := d.client.Do(req)
		if err != nil {
			return nil, nil, "", certError(err)
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
		res.Body.Close()
		if err != nil {
			return nil, nil, "", err
		}
		switch {
		case len(data) > maxResponse:
			return nil, nil, "", errors.New("the answer of the server is too large")
		case res.StatusCode >= 200 && res.StatusCode <= 299:
			return data, res, path, nil
		case res.StatusCode < 300 || res.StatusCode > 399 || method == http.MethodPut:
			return nil, nil, "", &statusError{code: res.StatusCode}
		case redirects >= 5:
			return nil, nil, "", errors.New("too many redirects")
		}
		if path, err = d.path(target, res.Header.Get("Location")); err != nil {
			return nil, nil, "", err
		}
	}
}

// url returns the address of an escaped path. It does not parse the path as a
// link, because "//example.org/" would lead to another host.
func (d *caldav) url(path string) (*url.URL, error) {
	plain, err := url.PathUnescape(path)
	if err != nil || !strings.HasPrefix(path, "/") {
		return nil, errors.New("invalid path on the server")
	}
	u := *d.server
	u.Path, u.RawPath = plain, path
	return &u, nil
}

// path returns the escaped path of a link. Servers behind a proxy often name a
// wrong scheme or port, so the ones entered by the user are kept. The password
// must not be sent to another host.
func (d *caldav) path(base *url.URL, link string) (string, error) {
	u, err := base.Parse(strings.TrimSpace(link))
	if err != nil || link == "" {
		return "", errors.New("the server returned an invalid address")
	}
	if !strings.EqualFold(u.Hostname(), d.server.Hostname()) {
		return "", fmt.Errorf("the server refers to %s, please enter its address instead", shorten(u.Host, 100))
	}
	if p := u.EscapedPath(); p != "" {
		return p, nil
	}
	return "/", nil
}

func (d *caldav) query(ctx context.Context, method, path, depth, body string) ([]davResource, error) {
	data, res, final, err := d.do(ctx, method, path, `<?xml version="1.0" encoding="utf-8"?>`+body,
		map[string]string{"Content-Type": "application/xml; charset=utf-8", "Depth": depth})
	if err != nil {
		return nil, err
	}
	var answer davAnswer
	if res.StatusCode != http.StatusMultiStatus || xml.Unmarshal(data, &answer) != nil {
		return nil, errors.New("the server did not answer as expected, please check the address")
	}
	base, err := d.url(final)
	if err != nil {
		return nil, err
	}
	var found []davResource
	for _, r := range answer.Responses {
		if r.Status != "" && !strings.Contains(r.Status, " 200") {
			if strings.Contains(r.Status, " 404") {
				continue // deleted meanwhile
			}
			return nil, fmt.Errorf("the server returned an incomplete list (%s)", shorten(r.Status, 100))
		}
		p, err := d.path(base, r.Href)
		if err != nil {
			return nil, err
		}
		for _, s := range r.Stats {
			if strings.Contains(s.Status, " 200") {
				found = append(found, davResource{p, s.Prop})
			}
		}
	}
	return found, nil
}

// principal finds the resource of the user, which leads to the task lists.
func (d *caldav) principal(ctx context.Context) (string, error) {
	var first error
	for _, path := range []string{d.server.EscapedPath() + "/", "/.well-known/caldav", d.server.EscapedPath() + "/remote.php/dav/"} {
		found, err := d.query(ctx, "PROPFIND", path, "0", propPrincipal)
		if err == nil {
			for _, r := range found {
				if r.prop.Principal != "" {
					return d.path(d.server, r.prop.Principal)
				}
			}
			err = errors.New("no CalDAV service found at this address")
		}
		var untrusted *UntrustedError
		if ctx.Err() != nil || errors.As(err, &untrusted) || isStatus(err, http.StatusUnauthorized, http.StatusTooManyRequests) {
			return "", err
		}
		if first == nil || isStatus(first, http.StatusNotFound, http.StatusMethodNotAllowed) {
			first = err
		}
	}
	if isStatus(first, http.StatusNotFound, http.StatusMethodNotAllowed) {
		first = errors.New("no CalDAV service found at this address, or it is switched off")
	}
	return "", first
}

func (d *caldav) findLists(ctx context.Context) ([]davList, error) {
	principal, err := d.principal(ctx)
	if err != nil {
		return nil, err
	}
	found, err := d.query(ctx, "PROPFIND", principal, "0", propHome)
	if err != nil {
		return nil, err
	}
	var lists []davList
	seen, homes := map[string]bool{}, 0
	for _, r := range found {
		for _, home := range r.prop.Homes.List {
			path, err := d.path(d.server, home)
			if err != nil {
				return nil, err
			}
			homes++
			resources, err := d.query(ctx, "PROPFIND", path, "1", propLists)
			if err != nil {
				return nil, err
			}
			for _, r := range resources {
				if r.prop.hasTasks() && !seen[r.path] {
					seen[r.path] = true
					lists = append(lists, davList{strings.TrimRight(r.path, "/") + "/", strings.TrimSpace(r.prop.Name), r.prop.readOnly()})
				}
			}
		}
	}
	if homes == 0 {
		return nil, errors.New("this account has no calendars or task lists")
	}
	return lists, nil
}

func (d *caldav) List(ctx context.Context) ([]Item, error) {
	lists, err := d.findLists(ctx)
	if err != nil {
		return nil, err
	}
	d.lists = lists
	var items []Item
	seen := map[string]bool{}
	for _, list := range lists {
		found, err := d.query(ctx, "REPORT", list.path, "1", queryOpen)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", list.name, err)
		}
		for _, r := range found {
			if r.prop.Data == nil {
				return nil, fmt.Errorf("%s: the server did not return the tasks", list.name)
			}
			// Without a task or its ID, there is nothing to import. Known tasks
			// that are missing here are looked up by Get.
			t, ok := findTodo(parseICal(*r.prop.Data))
			if !ok || t.done() {
				continue
			}
			if it := d.item(t, r.path); it.ID != "" && !seen[it.ID] {
				seen[it.ID] = true
				items = append(items, it)
			}
		}
	}
	return items, nil
}

func (d *caldav) item(t todo, path string) Item {
	it := t.item()
	it.Ref = path
	for _, l := range d.lists {
		if strings.HasPrefix(unescaped(path), unescaped(l.path)) {
			it.Project, it.List = l.name, l.name
			it.ReadOnly = it.ReadOnly || l.readOnly
		}
	}
	return it
}

// unescaped makes paths comparable: servers may write "@" as "%40" or not.
func unescaped(path string) string {
	if plain, err := url.PathUnescape(path); err == nil {
		return plain
	}
	return path
}

func (d *caldav) fetch(ctx context.Context, path string) (t todo, etag string, err error) {
	// A compressing proxy would make the ETag useless for If-Match
	data, res, _, err := d.do(ctx, http.MethodGet, path, "", map[string]string{"Accept": "text/calendar", "Accept-Encoding": "identity"})
	if err != nil {
		return todo{}, "", err
	}
	t, ok := findTodo(parseICal(string(data)))
	if !ok {
		return todo{}, "", errors.New("the server did not return a task")
	}
	return t, res.Header.Get("ETag"), nil
}

func (d *caldav) Get(ctx context.Context, items []Item) ([]Item, error) {
	var found, moved []Item
	for _, known := range items {
		t, _, err := d.fetch(ctx, known.Ref)
		if isStatus(err, http.StatusNotFound, http.StatusGone, http.StatusForbidden) {
			moved = append(moved, known)
			continue
		}
		if err != nil {
			return nil, err
		}
		if it := d.item(t, known.Ref); it.ID == known.ID {
			found = append(found, it)
		}
	}
	if len(moved) == 0 {
		return found, nil
	}
	again, err := d.getMoved(ctx, moved)
	return append(found, again...), err
}

// getMoved looks in all lists for tasks that are no longer at their place.
// They keep their file name when they are moved to another list.
func (d *caldav) getMoved(ctx context.Context, items []Item) ([]Item, error) {
	var found []Item
	missing := map[string]bool{}
	for _, it := range items {
		missing[it.ID] = true
	}
	for _, list := range d.lists {
		var hrefs strings.Builder
		for _, it := range items {
			if missing[it.ID] {
				hrefs.WriteString("<d:href>")
				_ = xml.EscapeText(&hrefs, []byte(list.path+it.Ref[strings.LastIndex(it.Ref, "/")+1:]))
				hrefs.WriteString("</d:href>")
			}
		}
		if hrefs.Len() == 0 {
			break
		}
		resources, err := d.query(ctx, "REPORT", list.path, "1", `<c:calendar-multiget xmlns:d="DAV:" xmlns:c="`+caldavNS+
			`"><d:prop><c:calendar-data/></d:prop>`+hrefs.String()+`</c:calendar-multiget>`)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", list.name, err)
		}
		for _, r := range resources {
			if r.prop.Data == nil {
				continue
			}
			if t, ok := findTodo(parseICal(*r.prop.Data)); ok {
				if it := d.item(t, r.path); missing[it.ID] {
					delete(missing, it.ID)
					found = append(found, it)
				}
			}
		}
	}
	return found, nil
}

func (d *caldav) SetDone(ctx context.Context, item Item, done bool) error {
	for try := 1; ; try++ {
		t, etag, err := d.fetch(ctx, item.Ref)
		if err != nil {
			return err
		}
		if t.item().ID != item.ID {
			return errors.New("the server returned another task")
		}
		if t.done() == done {
			return nil
		}
		if etag == "" {
			return errors.New("the server does not protect against conflicting changes, so the task was not changed")
		}
		data, err := t.setDone(done, time.Now())
		if err != nil {
			return err
		}
		_, _, _, err = d.do(ctx, http.MethodPut, item.Ref, data,
			map[string]string{"Content-Type": "text/calendar; charset=utf-8", "If-Match": etag})
		if try < 3 && isStatus(err, http.StatusPreconditionFailed) {
			continue // changed meanwhile, start with the new version
		}
		return err
	}
}
