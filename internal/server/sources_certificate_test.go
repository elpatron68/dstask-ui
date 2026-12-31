package server

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/elpatron68/dstask-ui/internal/source"
	"github.com/elpatron68/dstask-ui/internal/source/davtest"
)

func TestSourceCertificate(t *testing.T) {
	first, second, _ := davtest.Certificates(t)
	current, requests := &first, 0
	forge := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte("[]"))
	}))
	forge.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return &tls.Config{Certificates: []tls.Certificate{*current}}, nil
	}}
	forge.StartTLS()
	defer forge.Close()

	s := newTestServer(t)
	s.UseDataDir(t.TempDir())
	post := func(path string, form url.Values) string {
		r := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetBasicAuth("admin", "admin")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		flash, _ := url.QueryUnescape(w.Header().Get("Set-Cookie"))
		return flash
	}
	sources := func() []source.Config {
		configs, err := s.sources.store.Sources("admin")
		if err != nil {
			t.Fatal(err)
		}
		return configs
	}
	form := url.Values{"type": {"gitea"}, "server": {forge.URL}, "token": {"t"}}
	if flash := post("/sources", form); !strings.Contains(flash, "Accept a self-signed certificate") || len(sources()) != 0 || requests != 0 {
		t.Fatalf("not refused: %s, %d requests", flash, requests)
	}
	form.Set("accept", "1")
	if post("/sources", form); len(sources()) != 1 || sources()[0].Certificate == "" {
		t.Fatalf("not accepted: %+v", sources())
	}
	c := sources()[0]
	if body := getAsAdmin(s.Handler(), "/sources/"+c.ID+"/preview").Body.String(); !strings.Contains(body, "Compare it") || !strings.Contains(body, "SHA-256") {
		t.Error("fingerprint missing in the preview")
	}
	forge.CloseClientConnections()
	current, requests = &second, 0
	if err := checkSource(context.Background(), c); !isUntrusted(err) || requests != 0 {
		t.Errorf("new certificate: %v, %d requests", err, requests)
	}
	if flash := post("/sources/"+c.ID+"/certificate", nil); !strings.Contains(flash, "Accepted the certificate") || sources()[0].Certificate == c.Certificate {
		t.Errorf("new certificate not accepted: %s", flash)
	}
	if err := checkSource(context.Background(), sources()[0]); err != nil {
		t.Error(err)
	}
}
