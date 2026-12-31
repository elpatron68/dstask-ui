package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	sessionCookie   = "dstask_session"
	sessionLifetime = 30 * 24 * time.Hour
)

// Sessions keeps users logged in with a signed cookie, as alternative to Basic
// Auth. Nothing is stored on the server; changing the password of a user or the
// key ends the sessions.
type Sessions struct {
	Key   []byte
	Store UserStore
}

func (s *Sessions) sign(username, expires string) string {
	mac := hmac.New(sha256.New, s.Key)
	fmt.Fprintf(mac, "%q %s %q", username, expires, s.Store.Fingerprint(username))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Start logs the user in. The caller has checked the password.
func (s *Sessions) Start(w http.ResponseWriter, r *http.Request, username string) {
	expires := strconv.FormatInt(time.Now().Add(sessionLifetime).Unix(), 10)
	value := base64.RawURLEncoding.EncodeToString([]byte(username)) + "." + expires + "." + s.sign(username, expires)
	s.setCookie(w, r, value, int(sessionLifetime.Seconds()))
}

// End logs the user out on this device.
func (s *Sessions) End(w http.ResponseWriter, r *http.Request) { s.setCookie(w, r, "", -1) }

func (s *Sessions) setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true,
		// Lax: links from other apps, such as a QR code scanner, stay logged in
		SameSite: http.SameSiteLaxMode, Secure: IsHTTPS(r),
	})
}

// Username returns the user of a valid session, or "". found reports whether
// there is a session at all.
func (s *Sessions) Username(r *http.Request) (username string, found bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return "", false
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 3 {
		return "", true
	}
	name, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || !s.Store.HasUser(string(name)) {
		return "", true
	}
	expires, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() >= expires || !hmac.Equal([]byte(parts[2]), []byte(s.sign(string(name), parts[1]))) {
		return "", true
	}
	return string(name), true
}

// IsHTTPS reports whether the browser uses HTTPS, possibly to a proxy.
func IsHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// WithUsername attaches a logged in user to the request.
func WithUsername(r *http.Request, username string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), userKey, username))
}
