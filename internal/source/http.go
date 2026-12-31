package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	requestTimeout = 30 * time.Second
	maxResponse    = 20 << 20
	maxPages       = 50
)

// apiClient sends JSON requests to a service.
type apiClient struct {
	client *http.Client
	base   string
	header map[string]string
}

var httpClient = &http.Client{
	Timeout: requestTimeout,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != "https" && !isLoopback(req.URL.Hostname()) {
			return errors.New("the server redirects to an unencrypted address")
		}
		return nil
	},
}

// statusError is an unsuccessful answer of a service.
type statusError struct {
	code    int
	message string
}

func (e *statusError) Error() string {
	text := ""
	switch e.code {
	case http.StatusUnauthorized:
		text = "the user name, token or password is not valid (anymore)"
	case http.StatusForbidden:
		text = "access denied, the token may lack a permission or the request limit is reached"
	case http.StatusNotFound:
		text = "not found, or the token does not allow access"
	case http.StatusTooManyRequests:
		text = "too many requests, please wait a while"
	default:
		text = "the server answered with an error"
	}
	text += fmt.Sprintf(" (%d", e.code)
	if e.message != "" {
		text += ": " + e.message
	}
	return text + ")"
}

func isStatus(err error, codes ...int) bool {
	var e *statusError
	if errors.As(err, &e) {
		for _, c := range codes {
			if e.code == c {
				return true
			}
		}
	}
	return false
}

// do sends a request and decodes the answer into out, if it is not nil.
func (c apiClient) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "dstask-web")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range c.header {
		req.Header.Set(k, v)
	}
	res, err := c.client.Do(req)
	if err != nil {
		return certError(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		// GitLab uses several fields, and message is not always a text
		var answer struct {
			Message     any    `json:"message"`
			Description string `json:"error_description"`
			Error       any    `json:"error"`
		}
		_ = json.Unmarshal(data, &answer)
		message, _ := answer.Message.(string)
		if message == "" {
			message = answer.Description
		}
		if message == "" {
			message, _ = answer.Error.(string)
		}
		if e, ok := answer.Error.(map[string]any); ok && message == "" { // Google
			message, _ = e["message"].(string)
		}
		return &statusError{res.StatusCode, shorten(strings.Join(strings.Fields(message), " "), 200)}
	}
	if len(data) > maxResponse {
		return errors.New("the answer of the server is too large")
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return errors.New("the server did not answer as expected, please check the address")
	}
	return nil
}
