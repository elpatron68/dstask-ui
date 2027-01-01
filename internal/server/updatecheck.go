package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	applog "github.com/elpatron68/dstask-ui/internal/log"
	"github.com/elpatron68/dstask-ui/internal/version"
)

const (
	releasesURL       = "https://github.com/elpatron68/dstask-ui/releases/"
	updateCheckPeriod = 24 * time.Hour
	updateCheckRetry  = time.Hour
)

// updateCheck asks GitHub for the version of the latest release. It only
// informs the user and never downloads or installs anything.
type updateCheck struct {
	url string // address of the releases, changed by tests

	mu      sync.Mutex
	latest  string // without "v"; empty until a check has worked
	checked time.Time
	failed  bool // the last attempt
}

var releaseVersionRe = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)

// newerVersion reports whether a is a newer version than b.
func newerVersion(a, b string) bool {
	x, y := releaseVersionRe.FindStringSubmatch(a), releaseVersionRe.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i < len(x); i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

// fetch returns the version of the latest release. GitHub redirects the address
// "latest" to the page of that release, so there is no answer to parse and the
// limits of its API do not apply. The request contains no data of the user.
func (u *updateCheck) fetch(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u.url+"latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "dstask-web")
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	res.Body.Close()
	latest, ok := strings.CutPrefix(res.Header.Get("Location"), u.url+"tag/v")
	if !ok || !releaseVersionRe.MatchString(latest) {
		return "", fmt.Errorf("unexpected answer: %s", res.Status)
	}
	return latest, nil
}

func (u *updateCheck) run(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	latest, err := u.fetch(ctx)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.failed = err != nil
	if err != nil {
		return err
	}
	if latest != u.latest && newerVersion(latest, version.Version) {
		applog.Infof("dstask-web %s is available: %stag/v%s", latest, u.url, latest)
	}
	u.latest, u.checked = latest, time.Now()
	return nil
}

// RunUpdateCheck looks for a new release now and once a day, unless the user
// has switched it off. It only returns when ctx is done.
func (s *Server) RunUpdateCheck(ctx context.Context) {
	if !s.cfg.UpdateCheck {
		return
	}
	for {
		wait := updateCheckPeriod
		if err := s.updates.run(ctx); errors.Is(ctx.Err(), context.Canceled) {
			return
		} else if err != nil {
			applog.Debugf("update check failed: %v", err) // offline is nothing unusual
			wait = updateCheckRetry
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// releaseFile returns the name of the program in the releases, or "" if there
// is none for the system. See the build in ci.yml.
func releaseFile(goos, goarch string) string {
	if goos == "linux" && goarch == "arm" {
		return "dstask-web-linux-armv6"
	}
	if goarch != "amd64" && goarch != "arm64" {
		return ""
	}
	switch goos {
	case "windows":
		return "dstask-web-windows-" + goarch + ".exe"
	case "linux", "darwin":
		return "dstask-web-" + goos + "-" + goarch
	}
	return ""
}

// updateInfo is what the pages show about the version of the app.
type updateInfo struct {
	Current, Latest, URL string
	Newer, Off, Failed   bool
	Installed            bool
	OS, File, Download   string // program of the new version for this computer
	Checked              time.Time
}

func (s *Server) updateInfo() updateInfo {
	u := &s.updates
	u.mu.Lock()
	defer u.mu.Unlock()
	info := updateInfo{Current: version.Version, Latest: u.latest, Off: !s.cfg.UpdateCheck, Failed: u.failed, Checked: u.checked}
	if info.Newer = newerVersion(u.latest, version.Version); info.Newer {
		info.URL = u.url + "tag/v" + u.latest
		info.Installed, info.OS = s.Installed, runtime.GOOS
		if info.File = releaseFile(runtime.GOOS, runtime.GOARCH); info.File != "" {
			info.Download = u.url + "download/v" + u.latest + "/" + info.File
		}
	}
	return info
}

const updateNotice = `{{with updateInfo}}{{if .Newer}}<div style="margin:8px 0;background:var(--yellow);border:1px solid var(--yellowline);padding:8px;"><strong>dstask-web {{.Latest}} is available.</strong> You use {{.Current}}. <a href="{{.URL}}" target="_blank" rel="noopener noreferrer">Release notes{{if not .File}} and download{{end}}</a>
{{- if .File}}<details style="margin-top:6px;"><summary>How to update</summary><ol>
  <li>On the computer that runs dstask-web, download <a href="{{.Download}}">{{.File}}</a>.</li>
  <li>{{if .Installed}}Run{{else}}End dstask-web, and start the new program as usual. Or let it install itself, so that it also starts whenever you log in:{{end}}
  {{- if eq .OS "windows"}}{{if .Installed}} in PowerShell:{{end}}<pre>&amp; "$HOME\Downloads\{{.File}}" service install</pre>
  {{- else}}{{if .Installed}} in a terminal:{{end}}<pre>chmod +x ~/Downloads/{{.File}}
~/Downloads/{{.File}} service install</pre>{{end}}
  If your browser saved the file elsewhere or under another name, such as "… (1)", change the command accordingly.</li>
  <li>{{if .Installed}}The command replaces the old version and starts the new one. {{end}}Reload this page. Your settings and tasks stay.</li>
</ol></details>{{end}}</div>{{end}}{{end}}`

const versionPage = `<h2>Version</h2>
{{template "updateNotice" .}}
{{with updateInfo}}<p>dstask-web {{.Current}}</p>
<p>{{if .Off}}The update check is switched off (<code>updateCheck</code> in <code>config.yaml</code>).
{{- else if .Failed}}The last update check failed. The app tries again within an hour.
{{- else if .Checked.IsZero}}The app has not looked for updates yet.
{{- else if not .Newer}}This is the latest version.{{end}}
{{- if not .Checked.IsZero}} Last checked: {{.Checked.Format "2006-01-02 15:04"}}.{{end}}</p>{{end}}
<h3>dstask</h3>
<pre style="white-space:pre-wrap;">{{.Out}}</pre>`
