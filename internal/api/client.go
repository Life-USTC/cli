// Package api provides the HTTP client for the Life@USTC API.
package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Life-USTC/CLI/internal/auth"
	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/output"
	coreserver "github.com/Life-USTC/client-core/server"
)

// Client wraps net/http with automatic auth header injection and token refresh.
type Client struct {
	Server string

	HTTPClient *http.Client
}

type refreshTokenFunc func(context.Context, string, *config.Credential) (*config.Credential, error)

// net/http adds the request URL even when login failed before sending it.
func requestError(err error) error {
	if status, ok := errors.AsType[*ResponseStatusError](err); ok {
		return status
	}
	if session, ok := errors.AsType[auth.SessionError](err); ok {
		return session
	}
	return err
}

// WriteRejected identifies a definite response rejection. A timeout or server
// error can follow a committed write and requires checking the saved state.
func WriteRejected(err error) bool {
	status, ok := errors.AsType[*ResponseStatusError](err)
	return ok && status.StatusCode < http.StatusInternalServerError && status.StatusCode != http.StatusRequestTimeout
}

// SafeResponseError retains session and status guidance without echoing private
// links, pinned websites or arbitrary provider response bodies.
func SafeResponseError(err error) error {
	if session, ok := errors.AsType[auth.SessionError](err); ok {
		return session
	}
	if status, ok := errors.AsType[*ResponseStatusError](err); ok {
		return fmt.Errorf("HTTP %d %s", status.StatusCode, http.StatusText(status.StatusCode))
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return errors.New("missing or unreadable response")
}

// NewClient creates a client, optionally requiring auth.
func NewClient(server string, requireAuth bool) (*Client, error) {
	return NewClientWithRefresh(server, requireAuth, nil)
}

// NewClientWithRefresh creates a Client with a custom token refresh function.
// Pass nil for refresh to use the default auth.RefreshToken; this is intended
// for tests that want to inject a mock refresh without hitting the real server.
func NewClientWithRefresh(server string, requireAuth bool, refresh refreshTokenFunc) (*Client, error) {
	server = strings.TrimRight(server, "/")
	cred, err := config.LoadCredentials(server)
	if err != nil {
		return nil, err
	}
	if requireAuth && cred == nil {
		return nil, fmt.Errorf("not logged in. Run `life-ustc account login` first")
	}
	transport, err := newAuthTransport(server, cred, refresh, http.DefaultTransport)
	if err != nil {
		return nil, err
	}
	return &Client{Server: server, HTTPClient: newHTTPClient(transport)}, nil
}

func newHTTPClient(base http.RoundTripper) *http.Client {
	return &http.Client{Timeout: 30 * time.Second, Transport: loggingTransport{base: base}}
}

func newAuthTransport(server string, cred *config.Credential, refresh refreshTokenFunc, base http.RoundTripper) (http.RoundTripper, error) {
	token := func(cred *config.Credential) *coreserver.BearerToken {
		if cred == nil {
			return nil
		}
		return &coreserver.BearerToken{
			Value:     cred.AccessToken,
			ExpiresAt: time.Unix(int64(cred.ExpiresAt), 0),
		}
	}
	checked := newScopeTransport(server, base, cred)
	client, err := coreserver.NewBearerTransport(server, checked, token(cred), func(ctx context.Context) (*coreserver.BearerToken, error) {
		newCred, err := auth.RefreshSavedCredential(ctx, server, cred, refresh)
		if errors.Is(err, auth.ErrSaveLogin) || errors.Is(err, auth.ErrSavedLoginChanged) {
			// Do not fall back to a credential that could not be saved or
			// was removed or replaced by another command.
			return nil, errors.Join(coreserver.ErrRefreshFailed, err)
		}
		if err != nil {
			return nil, err
		}
		cred = newCred
		checked.credential.Store(newCred)
		return token(newCred), nil
	})
	if err != nil {
		return nil, err
	}
	return client, nil
}

type loggingTransport struct {
	base http.RoundTripper
}

func (t loggingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	output.VerboseF("→ %s %s", req.Method, redactedRequestURL(req.URL))
	start := time.Now()
	resp, err := t.base.RoundTrip(req)
	switch {
	case errors.Is(err, auth.ErrSaveLogin):
		err = auth.ErrSaveLogin
	case errors.Is(err, auth.ErrSavedLoginChanged):
		err = auth.ErrSavedLoginChanged
	case errors.Is(err, coreserver.ErrSessionExpired), errors.Is(err, auth.ErrLoginRequired):
		err = "your login is no longer valid. " + auth.ErrLoginRequired
	case errors.Is(err, coreserver.ErrRefreshFailed):
		err = "could not refresh your login. " + auth.ErrRetryRefresh
	case errors.Is(err, coreserver.ErrBodyNotReplayable):
		err = fmt.Errorf("session expired while sending a non-replayable request body; please retry")
	}
	if err != nil {
		output.VerboseF("← error: %s (%dms)", err, time.Since(start).Milliseconds())
		return nil, err
	}
	output.VerboseF("← %d %s (%dms)", resp.StatusCode, http.StatusText(resp.StatusCode), time.Since(start).Milliseconds())
	return resp, nil
}

func redactedRequestURL(requestURL *url.URL) string {
	if requestURL == nil {
		return ""
	}
	redacted := *requestURL
	const calendarFeedPrefix = "/api/calendar-feeds/"
	if strings.HasPrefix(redacted.Path, calendarFeedPrefix) {
		redacted.Path = calendarFeedPrefix + "[redacted].ics"
		redacted.RawPath = ""
		redacted.RawQuery = ""
		redacted.ForceQuery = false
	}
	return redacted.String()
}

// DoRaw performs an HTTP request and returns the raw response.
func (c *Client) DoRaw(ctx context.Context, method, path string, params url.Values, body io.Reader, contentType string, headers http.Header) (*http.Response, error) {
	u := c.Server + path
	if len(params) > 0 {
		target, err := url.Parse(u)
		if err != nil {
			return nil, err
		}
		// Keep caller-provided escaping, repeated keys and parameter order.
		if target.RawQuery != "" && !strings.HasSuffix(target.RawQuery, "&") {
			target.RawQuery += "&"
		}
		target.RawQuery += params.Encode()
		u = target.String()
	}

	requestHeaders := headers.Clone()
	if requestHeaders == nil {
		requestHeaders = make(http.Header)
	}
	if contentType != "" {
		requestHeaders.Set("Content-Type", contentType)
	}
	resp, err := coreserver.Do(ctx, c.HTTPClient, method, u, body, requestHeaders)
	return resp, requestError(err)
}
