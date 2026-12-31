package server

import (
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/elpatron68/dstask-ui/internal/auth"
	applog "github.com/elpatron68/dstask-ui/internal/log"
)

// themeCSS defines the colours of all pages, including the dark mode.
const themeCSS = `:root{color-scheme:light dark;--bg:#fff;--fg:#1f2328;--muted:#6a737d;--border:#d0d7de;--subtle:#f6f8fa;--stripe:#f9fbfd;--link:#0366d6;--accent:#0366d6;--green:#dcfce7;--greenfg:#166534;--greenline:#86efac;--red:#fee2e2;--redfg:#991b1b;--redline:#fca5a5;--yellow:#fef3c7;--yellowfg:#92400e;--yellowline:#fcd34d;--indigo:#e0e7ff;--indigofg:#3730a3;--grey:#e5e7eb;--greyfg:#374151;--orange:#ffedd5;--orangefg:#9a3412;--blue:#dbeafe;--bluefg:#1e3a8a;--shadow:rgba(140,149,159,0.2)}
@media (prefers-color-scheme:dark){:root{--bg:#0d1117;--fg:#e6edf3;--muted:#9198a1;--border:#3d444d;--subtle:#1c2128;--stripe:#13181f;--link:#58a6ff;--accent:#1f6feb;--green:#12351f;--greenfg:#7ee2a0;--greenline:#2a6b41;--red:#4a1618;--redfg:#ffb4b0;--redline:#8b3434;--yellow:#3d2e08;--yellowfg:#f5cf6b;--yellowline:#7a5c12;--indigo:#262a55;--indigofg:#bcc4ff;--grey:#30363d;--greyfg:#c9d1d9;--orange:#46260f;--orangefg:#ffbd8a;--blue:#152f55;--bluefg:#a5ccff;--shadow:rgba(0,0,0,0.5)}}
`

const touchCSS = `body{background:var(--bg);color:var(--fg);font-family:system-ui,-apple-system,Segoe UI,Roboto,Ubuntu,Helvetica,Arial,sans-serif;margin:0 auto;padding:16px;max-width:720px;font-size:18px}
button,input{font:inherit;padding:12px 16px;border-radius:8px;border:1px solid var(--border);background:var(--subtle);color:var(--fg);box-sizing:border-box}
button{cursor:pointer;min-height:48px}
button.main{background:var(--accent);border-color:var(--accent);color:#fff;font-weight:600}
a{color:var(--link)}
.flash{margin:0 0 12px;padding:8px 12px;border:1px solid var(--border);border-radius:8px;background:var(--subtle);white-space:pre-wrap}
.flash.success{background:var(--green);border-color:var(--greenline);color:var(--greenfg)}
.flash.error{background:var(--red);border-color:var(--redline);color:var(--redfg)}
.flash.warning{background:var(--yellow);border-color:var(--yellowline);color:var(--yellowfg)}
`

const touchHead = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>dstask</title><link rel="icon" href="/favicon.svg" type="image/svg+xml"><link rel="manifest" href="/manifest.webmanifest"><link rel="apple-touch-icon" href="/apple-touch-icon.png"><meta name="apple-mobile-web-app-title" content="dstask"><meta name="theme-color" content="#ffffff" media="(prefers-color-scheme: light)"><meta name="theme-color" content="#0d1117" media="(prefers-color-scheme: dark)"><style>` + themeCSS + touchCSS

var loginTemplate = template.Must(template.New("login").Parse(touchHead + `label{display:block;margin:12px 0}
input{display:block;width:100%;margin-top:4px}
</style></head><body>
<h1>dstask</h1>
{{with .Error}}<div class="flash error" role="alert">{{.}}</div>{{end}}
<form method="post" action="/login">
  <input type="hidden" name="next" value="{{.Next}}">
  <label>User name <input name="user" value="{{.User}}" autocomplete="username" autocapitalize="none" required{{if not .User}} autofocus{{end}}></label>
  <label>Password <input type="password" name="password" autocomplete="current-password" required{{if .User}} autofocus{{end}}></label>
  <button class="main">Log in</button>
</form>
</body></html>`))

// loggedOutCookie marks a browser whose user has logged out. Browsers cannot be
// told to forget the password of Basic Auth, so the app ignores it from then on.
const loggedOutCookie = "dstask_logged_out"

func setLoggedOut(w http.ResponseWriter, r *http.Request, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: loggedOutCookie, Value: "1", Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: auth.IsHTTPS(r)})
}

// handleLogin is the login page. It is reachable without authentication.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	user, next, message := r.FormValue("user"), r.FormValue("next"), ""
	if !isLocalURL(next) {
		next = "/now"
	}
	switch r.Method {
	case http.MethodGet:
		if current, _ := s.sessions.Username(r); current != "" && (user == "" || user == current) {
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
	case http.MethodPost:
		if s.userStore.CheckPassword(user, r.PostFormValue("password")) {
			applog.Infof("login of %q from %s", user, r.RemoteAddr)
			s.sessions.Start(w, r, user)
			setLoggedOut(w, r, -1)
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
		applog.Warnf("failed login of %q from %s", user, r.RemoteAddr)
		time.Sleep(s.loginDelay) // slows down guessing
		message = "Wrong user name or password."
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if message != "" {
		w.WriteHeader(http.StatusUnauthorized)
	}
	_ = loginTemplate.Execute(w, map[string]any{"User": user, "Next": next, "Error": message})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	username, _ := auth.UsernameFromRequest(r)
	target := url.Values{"user": {username}}
	if next := r.PostFormValue("next"); isLocalURL(next) {
		target.Set("next", next)
	}
	s.sessions.End(w, r)
	setLoggedOut(w, r, 365*24*60*60)
	w.Header().Set("Clear-Site-Data", `"cache"`) // the button "Back" must not show tasks
	http.Redirect(w, r, "/login?"+target.Encode(), http.StatusSeeOther)
}

// isBrowser reports whether a person uses the app, and not a script. PowerShell
// also calls itself Mozilla.
func isBrowser(r *http.Request) bool {
	agent := r.UserAgent()
	return strings.Contains(agent, "Mozilla/") && !strings.Contains(agent, "PowerShell")
}

// authenticate accepts a session or Basic Auth. Without either, browsers get
// the login page, and scripts are asked for Basic Auth.
func (s *Server) authenticate(next http.Handler) http.Handler {
	basic := auth.BasicAuthMiddleware(s.userStore, "dstask", next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, found := s.sessions.Username(r)
		if username != "" {
			next.ServeHTTP(w, auth.WithUsername(r, username))
			return
		}
		if _, err := r.Cookie(loggedOutCookie); err == nil {
			found = true
			r.Header.Del("Authorization")
		}
		browser := isBrowser(r)
		if name, password, ok := r.BasicAuth(); ok {
			if !browser {
				basic.ServeHTTP(w, r)
				return
			}
			// A browser with a wrong password gets the login page, too
			if s.userStore.HasUser(name) && s.userStore.CheckPassword(name, password) {
				next.ServeHTTP(w, auth.WithUsername(r, name))
				return
			}
		}
		page := browser && strings.Contains(r.Header.Get("Accept"), "text/html")
		switch {
		case r.Method == http.MethodGet && (page || found && !browser || r.URL.Path == "/now"):
			http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		case page:
			// The form cannot be sent again after the login
			http.Redirect(w, r, "/login?next="+url.QueryEscape(localURL(r, r.Referer(), "/")), http.StatusSeeOther)
		case browser:
			// A script of a page: with a challenge, the browser would ask for the password
			http.Error(w, "You are not logged in. Reload the page.", http.StatusUnauthorized)
		default:
			basic.ServeHTTP(w, r)
		}
	})
}
