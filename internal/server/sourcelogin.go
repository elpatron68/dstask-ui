package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/elpatron68/dstask-ui/internal/config"
	applog "github.com/elpatron68/dstask-ui/internal/log"
	"github.com/elpatron68/dstask-ui/internal/source"
)

// loginTimeout is the time that the user has for the login page of a service.
const loginTimeout = 10 * time.Minute

// startLogin sends the browser to the login page of a service. The service
// only leads back to this computer, so a port is opened there until the login
// is finished. The unguessable state proves that the answer belongs to the user.
func (s *Server) startLogin(w http.ResponseWriter, r *http.Request, username string, c source.Config) error {
	host := r.Host
	if _, _, err := net.SplitHostPort(host); err != nil {
		host += ":80"
	}
	if !config.IsLocalAddress(host) {
		return errors.New("please do this in a browser on the computer that runs the app, with the address http://localhost")
	}
	state, err := randomText()
	if err != nil {
		return err
	}
	verifier, err := randomText()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	redirect := "http://" + listener.Addr().String() + "/callback"
	page, err := c.LoginURL(redirect, state, verifier)
	if err != nil {
		listener.Close()
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), loginTimeout)
	s.sources.mu.Lock()
	if previous := s.sources.logins[username]; previous != nil {
		previous()
	}
	s.sources.logins[username] = cancel
	s.sources.mu.Unlock()

	app := "http://" + r.Host
	var once sync.Once
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/callback" || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			http.NotFound(w, r)
			return
		}
		used := true
		once.Do(func() {
			used = false
			next := s.finishLogin(ctx, username, c, redirect, q.Get("code"), q.Get("error"), verifier)
			w.Header().Set("Referrer-Policy", "no-referrer")
			http.Redirect(w, r, app+next, http.StatusSeeOther)
			cancel()
		})
		if used {
			http.Redirect(w, r, app+"/sources", http.StatusSeeOther)
		}
	})}
	go func() { _ = srv.Serve(listener) }()
	go func() {
		<-ctx.Done()
		cancel()
		// Lets the answer of the handler pass
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if srv.Shutdown(ctx) != nil {
			srv.Close()
		}
	}()
	http.Redirect(w, r, page, http.StatusSeeOther)
	return nil
}

// finishLogin saves the source and returns the page to show next.
func (s *Server) finishLogin(ctx context.Context, username string, c source.Config, redirect, code, refused, verifier string) string {
	known := c.Token != ""
	var err error
	if refused != "" {
		err = errors.New("the login was cancelled or refused: " + truncate(refused, 100))
	} else {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if err = c.FinishLogin(ctx, redirect, code, verifier); err == nil {
			err = checkSource(ctx, c)
		}
	}
	if err == nil && known {
		err = s.changeSource(username, c.ID, func(old *source.Config) bool { old.Token = c.Token; return true })
		if err == nil && c.Confirmed && !c.Paused {
			_, err = s.syncSource(username, c.ID)
			s.takeSourceFailure(username) // it is shown below
		}
	} else if err == nil {
		err = s.saveNewSource(username, c)
	}
	if err != nil {
		applog.Warnf("login to %s failed for %s: %v", c.Name(), username, err)
		// This address cannot set a cookie for the app, so the next page shows it
		s.sources.mu.Lock()
		s.sources.failures[username] = c.Name() + ": " + truncate(err.Error(), 500)
		s.sources.mu.Unlock()
		return "/sources"
	}
	if known {
		return "/sources"
	}
	return "/sources/" + c.ID + "/preview"
}

func randomText() (string, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b), err
}
