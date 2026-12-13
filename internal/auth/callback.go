package auth

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"

	coreserver "github.com/Life-USTC/client-core/server"
)

type callbackResult struct {
	code string
	err  error
}

func readCallback(r *http.Request, redirectURI, state string) (callbackResult, bool) {
	if "http://"+r.Host+r.URL.EscapedPath() != redirectURI {
		return callbackResult{}, false
	}
	code, err := coreserver.OAuthAuthorizationCode(redirectURI+"?"+r.URL.RawQuery, redirectURI, state)
	if err == nil && strings.TrimSpace(code) != "" {
		return callbackResult{code: code}, true
	}

	// Core only returns authorization codes. A matching provider refusal also
	// ends the wait, but its free-form error details stay out of the response.
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || query.Has("code") || len(query["error"]) != 1 || strings.TrimSpace(query.Get("error")) == "" ||
		len(query["state"]) != 1 || subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(state)) != 1 {
		return callbackResult{}, false
	}
	return callbackResult{err: errors.New("sign-in was not approved. Run life-ustc account login to try again")}, true
}

func oauthCallbackHandler(results chan<- callbackResult, redirectURI, state string) http.HandlerFunc {
	var delivered atomic.Bool
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "Use the sign-in link in your terminal.", http.StatusMethodNotAllowed)
			return
		}
		result, valid := readCallback(r, redirectURI, state)
		if !valid && !delivered.Load() {
			callbackPage(w, http.StatusBadRequest, "This link could not complete sign-in", "The CLI is still waiting. Open the latest sign-in link from your terminal.")
			return
		}
		// The first valid callback owns the result. After that, even a stale
		// tab should direct the user to the terminal instead of asking for a retry.
		if !delivered.CompareAndSwap(false, true) {
			callbackPage(w, http.StatusConflict, "Response already received", "Check the result in your terminal. You can close this tab.")
			return
		}
		select {
		case results <- result:
		default:
			callbackPage(w, http.StatusServiceUnavailable, "Sign-in interrupted", "Return to your terminal and start sign-in again.")
			return
		}
		if result.err != nil {
			callbackPage(w, http.StatusOK, "Sign-in was not approved", "You can close this tab. Return to your terminal to try again.")
			return
		}
		callbackPage(w, http.StatusOK, "Return to your terminal", "The CLI received your response. You can close this tab and check the sign-in result in your terminal.")
	}
}

func callbackPage(w http.ResponseWriter, status int, title, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="en"><head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>%[1]s · Life@USTC CLI</title>
<style>
:root { color-scheme: light dark; font: 100%%/1.55 system-ui, sans-serif; }
body { margin: 0; display: grid; min-height: 100svh; place-items: center; }
main { max-width: 29rem; padding: 2rem; }
strong { color: light-dark(#106c70, #6dd9d0); }
h1 { font-size: clamp(1.6rem, 4vw, 2rem); line-height: 1.2; margin: .5rem 0; text-wrap: balance; }
</style>
</head><body><main><strong>Life@USTC CLI</strong><h1>%[1]s</h1><p>%[2]s</p></main></body></html>`,
		html.EscapeString(title), html.EscapeString(message))
}
