package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"

	"github.com/Life-USTC/CLI/internal/auth"
	"github.com/Life-USTC/CLI/internal/config"
	coreserver "github.com/Life-USTC/client-core/server"
	"github.com/Life-USTC/client-core/server/openapi"
)

var oauthScopeRouter = sync.OnceValue(func() routers.Router {
	data, _, err := openapi.Source()
	if err != nil {
		return nil
	}
	doc, err := openapi3.NewLoader().LoadFromData(data)
	if err != nil {
		return nil
	}
	// Paths in the contract are relative to the already verified origin.
	doc.Servers = nil
	router, _ := legacy.NewRouter(doc)
	return router
})

// scopeTransport sits below bearer renewal so it can distinguish a 401
// with a known missing scope before retrying the same grant.
type scopeTransport struct {
	base       http.RoundTripper
	origin     *url.URL
	credential atomic.Pointer[config.Credential]
}

func newScopeTransport(server string, base http.RoundTripper, cred *config.Credential) *scopeTransport {
	if base == nil {
		base = http.DefaultTransport
	}
	origin, _ := url.Parse(server) // NewBearerTransport validates the server.
	t := &scopeTransport{base: base, origin: origin}
	t.credential.Store(cred)
	return t
}

func (t *scopeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cred := t.credential.Load()
	resp, err := t.base.RoundTrip(req)
	if err != nil || resp == nil || resp.StatusCode != http.StatusUnauthorized || req.Context().Err() != nil ||
		cred == nil || cred.AccessToken == "" || strings.TrimSpace(cred.Scope) == "" ||
		req.Header.Get("Authorization") != coreserver.BearerAuthorization(cred.AccessToken) ||
		!t.sameOrigin(req.URL) {
		return resp, err
	}
	scope := ungrantedScope(req, strings.Fields(cred.Scope))
	if scope == "" {
		return resp, nil
	}
	if resp.Body != nil {
		_ = resp.Body.Close()
	}
	return nil, &ResponseStatusError{
		StatusCode: http.StatusUnauthorized,
		err:        auth.SessionError(fmt.Sprintf("your login does not grant %s. Run life-ustc account login to review permissions", scope)),
	}
}

func (t *scopeTransport) sameOrigin(target *url.URL) bool {
	port := func(u *url.URL) string {
		if explicit := u.Port(); explicit != "" {
			return explicit
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return t.origin != nil && target.User == nil && t.origin.Scheme == target.Scheme &&
		strings.EqualFold(t.origin.Hostname(), target.Hostname()) && port(t.origin) == port(target)
}

func ungrantedScope(req *http.Request, granted []string) string {
	router := oauthScopeRouter()
	if router == nil {
		return ""
	}
	route, params, err := router.FindRoute(req)
	if err != nil {
		return ""
	}
	scopes, ok := route.Operation.Extensions["x-oauth-scopes"].([]any)
	// A single feature scope is unambiguous. An operation with alternatives
	// needs its own contract semantics before it can be diagnosed here.
	if !ok || len(scopes) != 1 {
		return ""
	}
	scope, ok := scopes[0].(string)
	if !ok || scope == "" {
		return ""
	}
	if !auth.GrantsScope(granted, scope) {
		return scope
	}
	// Favorites also enforce the permission of a requested record type.
	// An unfiltered list may contain only types available under this grant.
	var kind string
	switch route.Path {
	case "/api/workspace/saved-items":
		kind = req.URL.Query().Get("type")
	case "/api/workspace/saved-items/{type}/{id}":
		kind = params["type"]
	default:
		return ""
	}
	_, action, _ := strings.Cut(scope, ":")
	var feature string
	switch kind {
	case "section":
		feature = "workspace.subscription"
	case "event", "organizer":
		feature = "workspace.young-subscription"
	default:
		return ""
	}
	required := feature + ":" + action
	if !auth.GrantsScope(granted, required) {
		return required
	}
	return ""
}
