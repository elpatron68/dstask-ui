package server

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/elpatron68/dstask-ui/internal/version"
)

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.10.0", "0.9.2", true}, {"1.0.0", "0.99.99", true}, {"0.9.3", "0.9.2", true},
		{"0.9.2", "0.10.0", false}, {"0.9.2", "0.9.2", false}, {"", "0.9.2", false}, {"0.9", "0.8.0", false}, {"2.0.0-rc1", "1.0.0", false},
	} {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newerVersion(%q, %q) = %v", c.a, c.b, got)
		}
	}
	if !releaseVersionRe.MatchString(version.Version) {
		t.Errorf("invalid version %q", version.Version)
	}
}

func TestUpdateCheck(t *testing.T) {
	tag, status := "", http.StatusFound
	var github *httptest.Server
	github = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases/latest" || r.URL.RawQuery != "" || r.UserAgent() != "dstask-web" || r.Header.Get("Cookie")+r.Referer() != "" {
			t.Errorf("unexpected request: %s %v", r.URL, r.Header)
		}
		target := tag
		if !strings.HasPrefix(tag, "http") {
			target = github.URL + "/releases/tag/" + tag
		}
		w.Header().Set("Location", target)
		w.WriteHeader(status)
	}))
	defer github.Close()
	tmp := t.TempDir()
	s := newTestServerWithStub(t, createDstaskStub(t, tmp), tmp)
	s.updates.url = github.URL + "/releases/"
	page := func(path string) string { return getAsAdmin(s.Handler(), path).Body.String() }
	check := func(newTag string) error { tag = newTag; return s.updates.run(context.Background()) }

	if body := page("/version"); !strings.Contains(body, "has not looked for updates yet") || !strings.Contains(body, "dstask-web "+version.Version) {
		t.Error(body)
	}
	if err := check("v" + version.Version); err != nil || !strings.Contains(page("/version"), "This is the latest version") || strings.Contains(page("/"), "is available") {
		t.Errorf("same version: %v", err)
	}
	if err := check("v99.1.0"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/version"} {
		if body := page(path); !strings.Contains(body, "dstask-web 99.1.0 is available") || !strings.Contains(body, `href="`+github.URL+`/releases/tag/v99.1.0"`) {
			t.Errorf("%s does not show the update", path)
		}
	}
	file := releaseFile(runtime.GOOS, runtime.GOARCH)
	for _, installed := range []bool{false, true} {
		s.Installed = installed
		body := html.UnescapeString(page("/"))
		if !strings.Contains(body, `href="`+github.URL+`/releases/download/v99.1.0/`+file+`"`) || !strings.Contains(body, file) || !strings.Contains(body, "service install</pre>") {
			t.Errorf("installed %v: instructions missing", installed)
		}
		if strings.Contains(body, "End dstask-web, and start the new program") == installed {
			t.Errorf("installed %v: wrong instructions", installed)
		}
	}
	if !strings.Contains(page("/help"), "Version (update)") {
		t.Error("the menu does not show the update")
	}
	// Foreign answers are refused, and a known update stays visible
	for _, bad := range []string{"https://evil.example/releases/tag/v100.0.0", "v100.0.0/../x", `v1.0.0"onclick=`, "latest"} {
		if err := check(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if body := page("/version"); !strings.Contains(body, "99.1.0 is available") || !strings.Contains(body, "check failed") || strings.Contains(body, "evil") {
		t.Error(body)
	}

	// Switched off: no request at all
	s.cfg.UpdateCheck = false
	github.Close()
	done := make(chan struct{})
	go func() { s.RunUpdateCheck(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the check runs although it is switched off")
	}
	if !strings.Contains(page("/version"), "switched off") {
		t.Error("the page does not tell that the check is switched off")
	}
}

func TestRunUpdateCheck_Stops(t *testing.T) {
	requests := make(chan bool, 10)
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests <- true }))
	defer github.Close()
	s := newTestServer(t)
	s.updates.url = github.URL + "/"
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.RunUpdateCheck(ctx); close(done) }()
	<-requests
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the check does not stop")
	}
	if len(requests) != 0 {
		t.Error("more than one request")
	}
}

func TestReleaseFile(t *testing.T) {
	for _, c := range [][3]string{
		{"windows", "arm64", "dstask-web-windows-arm64.exe"}, {"linux", "amd64", "dstask-web-linux-amd64"}, {"darwin", "arm64", "dstask-web-darwin-arm64"},
		{"linux", "arm64", "dstask-web-linux-arm64"}, {"linux", "arm", "dstask-web-linux-armv6"}, {"linux", "386", ""}, {"freebsd", "amd64", ""},
	} {
		if got := releaseFile(c[0], c[1]); got != c[2] {
			t.Errorf("%s/%s: %q", c[0], c[1], got)
		}
	}
}
