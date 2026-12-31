package source

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// UntrustedError reports a certificate that this computer does not trust, such
// as a self-signed one. The request was not sent.
type UntrustedError struct{ cert *x509.Certificate }

func (e *UntrustedError) Error() string {
	return "this computer does not trust the certificate of the server (" + describe(e.cert) + ")"
}

// PEM returns the certificate for Config.Certificate.
func (e *UntrustedError) PEM() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: e.cert.Raw}))
}

func describe(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	issuer := cert.Issuer.CommonName
	if issuer == "" {
		issuer = strings.Join(cert.Issuer.Organization, ", ")
	}
	return fmt.Sprintf("issued by %q, valid until %s, SHA-256 %s", shorten(withoutControl(issuer), 100), cert.NotAfter.Format("2006-01-02"),
		strings.ReplaceAll(fmt.Sprintf("% X", sum[:]), " ", ":"))
}

// certError turns a failed check of a certificate into an UntrustedError. A
// wrong name or an expired certificate cannot be accepted.
func certError(err error) error {
	var failed *tls.CertificateVerificationError
	if !errors.As(err, &failed) || len(failed.UnverifiedCertificates) == 0 {
		return err
	}
	var name x509.HostnameError
	var invalid x509.CertificateInvalidError
	if errors.As(failed.Err, &name) || errors.As(failed.Err, &invalid) && invalid.Reason == x509.Expired {
		return err
	}
	return &UntrustedError{failed.UnverifiedCertificates[0]}
}

func (c Config) certificate() (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(c.Certificate))
	if block == nil {
		return nil, errors.New("the accepted certificate is not readable")
	}
	return x509.ParseCertificate(block.Bytes)
}

// CertificateInfo describes the accepted certificate, or returns "".
func (c Config) CertificateInfo() string {
	if c.Certificate == "" {
		return ""
	}
	cert, err := c.certificate()
	if err != nil {
		return err.Error()
	}
	return describe(cert)
}

// client returns a copy of base that also trusts the accepted certificate, but
// no others of its issuer. Name and validity are still checked.
func (c Config) client(base *http.Client) (*http.Client, error) {
	if c.Certificate == "" {
		return base, nil
	}
	cert, err := c.certificate()
	if err != nil {
		return nil, err
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		roots = x509.NewCertPool()
	}
	roots.AddCert(cert)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	client := *base
	client.Transport = transport
	return &client, nil
}
