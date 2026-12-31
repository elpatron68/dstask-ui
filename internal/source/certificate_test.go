package source

import (
	"context"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/elpatron68/dstask-ui/internal/source/davtest"
)

func TestCertificate(t *testing.T) {
	requests := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte("[]"))
	})
	srv := httptest.NewTLSServer(handler)
	defer srv.Close()
	list := func(c Config) error {
		p, err := c.Open()
		if err != nil {
			return err
		}
		_, err = p.List(context.Background())
		return err
	}
	for _, typ := range []string{"gitea", "github", "caldav"} {
		requests = 0
		c := Config{Type: typ, Server: srv.URL, Token: "t", User: "u"}
		err := list(c)
		var untrusted *UntrustedError
		if !errors.As(err, &untrusted) || requests != 0 || !strings.Contains(err.Error(), "SHA-256 ") {
			t.Fatalf("%s: %v, %d requests", typ, err, requests)
		}
		c.Certificate = untrusted.PEM()
		if err := list(c); requests == 0 || errors.As(err, &untrusted) || typ != "caldav" && err != nil {
			t.Errorf("%s: accepted certificate refused: %v", typ, err)
		}
		if !strings.Contains(c.CertificateInfo(), "SHA-256 ") {
			t.Error(c.CertificateInfo())
		}

		// The certificate does not contain this name
		requests = 0
		c.Server = strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
		if err := list(c); err == nil || errors.As(err, &untrusted) || requests != 0 {
			t.Errorf("%s: wrong name accepted: %v", typ, err)
		}
	}
	if err := list(Config{Type: "gitea", Server: srv.URL, Token: "t", Certificate: "nonsense"}); err == nil {
		t.Error("unreadable certificate ignored")
	}
}

// Accepting a certificate must not make others of the same issuer valid.
func TestCertificateReplaced(t *testing.T) {
	first, second, expired := davtest.Certificates(t)
	requests := 0
	start := func(cert tls.Certificate) string {
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests++
			_, _ = w.Write([]byte("[]"))
		}))
		srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
		srv.StartTLS()
		t.Cleanup(srv.Close)
		return srv.URL
	}
	list := func(server, accepted string) error {
		p, err := Config{Type: "gitea", Server: server, Token: "t", Certificate: accepted}.Open()
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.List(context.Background())
		return err
	}
	var untrusted *UntrustedError
	a, b, old := start(first), start(second), start(expired)
	if err := list(a, ""); !errors.As(err, &untrusted) || !strings.Contains(err.Error(), "Test CA") {
		t.Fatal(err)
	}
	accepted := untrusted.PEM()
	if err := list(a, accepted); err != nil || requests != 1 {
		t.Fatalf("%v, %d requests", err, requests)
	}
	if err := list(b, accepted); !errors.As(err, &untrusted) || requests != 1 {
		t.Errorf("another certificate: %v, %d requests", err, requests)
	}
	if err := list(old, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: expired.Certificate[0]}))); err == nil || requests != 1 {
		t.Errorf("expired certificate: %v, %d requests", err, requests)
	}
}
