package source

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// oauth describes the login page of a service. The user registers an own
// client there, because this program cannot keep a client secret.
type oauth struct {
	authURL, tokenURL, scope string
	params                   url.Values // for the login page
	// account returns the ID of the account that a token belongs to
	account func(ctx context.Context, accessToken string) (string, error)
}

type oauthTokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
}

func (c Config) oauth() (*oauth, error) {
	if t := TypeOf(c.Type); t != nil && t.login != nil {
		return t.login(), nil
	}
	return nil, errors.New("this source has no login page")
}

// HasLogin reports whether the user logs in on a page of the service instead
// of entering a token.
func (t Type) HasLogin() bool { return t.login != nil }

// ParseClient sets the client from the JSON file that Google offers for download.
func (c *Config) ParseClient(text string) error {
	type client struct {
		ID     string `json:"client_id"`
		Secret string `json:"client_secret"`
	}
	var file struct {
		Installed, Web *client
	}
	if err := json.Unmarshal([]byte(text), &file); err != nil {
		return errors.New("please select the JSON file of your client")
	}
	if file.Web != nil {
		return errors.New("this client is a web application, please create one of the type \"Desktop app\"")
	}
	if file.Installed == nil || file.Installed.ID == "" {
		return errors.New("the file does not contain a client of the type \"Desktop app\"")
	}
	c.ClientID, c.ClientSecret = file.Installed.ID, file.Installed.Secret
	return nil
}

// LoginURL returns the login page of the service. It leads back to redirect
// with the parameters state and code. The verifier is a secret for FinishLogin.
func (c Config) LoginURL(redirect, state, verifier string) (string, error) {
	o, err := c.oauth()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {c.ClientID}, "redirect_uri": {redirect}, "response_type": {"code"}, "scope": {o.scope},
		"state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
	for k, v := range o.params {
		q[k] = v
	}
	return o.authURL + "?" + q.Encode(), nil
}

// FinishLogin exchanges the code from the login page for a permanent token. If
// the source has been used before, it must be the same account.
func (c *Config) FinishLogin(ctx context.Context, redirect, code, verifier string) error {
	o, err := c.oauth()
	if err != nil {
		return err
	}
	t, err := o.token(ctx, *c, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {redirect}})
	if err != nil {
		return err
	}
	if t.Refresh == "" {
		return errors.New("the service did not allow permanent access")
	}
	account, err := o.account(ctx, t.Access)
	if err != nil {
		return err
	}
	if account == "" {
		return errors.New("the service did not name the account")
	}
	if c.User != "" && c.User != account {
		return errors.New("this is another account than before. To use it, remove the source and add it again")
	}
	c.User, c.Token = account, t.Refresh
	return nil
}

// accessToken returns a token for requests, which is valid for a short time.
func (o *oauth) accessToken(ctx context.Context, c Config) (string, error) {
	t, err := o.token(ctx, c, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.Token}})
	var e *oauthError
	if errors.As(err, &e) && e.code == "invalid_grant" {
		return "", errors.New("the login has expired or was revoked, please log in again under \"Sources\"")
	}
	return t.Access, err
}

type oauthError struct{ code, description string }

func (e *oauthError) Error() string {
	return shorten("the login failed: "+strings.TrimSpace(e.code+" "+e.description), 300)
}

func (o *oauth) token(ctx context.Context, c Config, form url.Values) (t oauthTokens, err error) {
	form.Set("client_id", c.ClientID)
	if c.ClientSecret != "" {
		form.Set("client_secret", c.ClientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return t, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := httpClient.Do(req)
	if err != nil {
		return t, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return t, err
	}
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		if json.Unmarshal(data, &e) != nil || e.Error == "" {
			return t, fmt.Errorf("the login failed: %w", &statusError{code: res.StatusCode})
		}
		return t, &oauthError{e.Error, e.Description}
	}
	if err := json.Unmarshal(data, &t); err != nil || t.Access == "" {
		return t, errors.New("the login failed: unexpected answer")
	}
	return t, nil
}
