package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestDeviceVerificationLink(t *testing.T) {
	const plain = "https://example.test/verify"
	const full = plain + "?code=DEMO-CODE"
	for _, tc := range []struct{ ordinary, complete, want string }{
		{plain, full, full},
		{"", " " + full + " ", full},
		{" " + plain + " ", " \t", plain},
	} {
		res := &oauth2.DeviceAuthResponse{VerificationURI: tc.ordinary, VerificationURIComplete: tc.complete}
		if got := deviceVerificationLink(res); got != tc.want {
			t.Errorf("verification link = %q, want %q", got, tc.want)
		}
	}
}

func TestDevicePollErrorsOfferRecoveryWithoutProviderDetails(t *testing.T) {
	deadline := time.Now().Add(time.Minute)
	for _, tc := range []struct{ code, want string }{
		{"expired_token", "expired"},
		{"invalid_grant", "no longer valid"},
		{"access_denied", "denied"},
		{"provider-detail", "could not finish"},
	} {
		err := devicePollError(&oauth2.RetrieveError{
			ErrorCode: tc.code, ErrorDescription: "private-detail", Body: []byte("body-detail"),
		}, deadline)
		if !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "account login --device") ||
			strings.Contains(err.Error(), "detail") {
			t.Errorf("unexpected %s message %q", tc.code, err)
		}
	}
	if err := devicePollError(context.DeadlineExceeded, time.Now()); !strings.Contains(err.Error(), "expired") {
		t.Fatalf("code expiry = %v", err)
	}
	if err := devicePollError(context.DeadlineExceeded, deadline); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("network timeout before expiry = %v", err)
	}
}

func TestDeviceLoginStopsOnIncompleteOrDeniedGrants(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		field string
		value any
		want  string
	}{
		{"token_endpoint", " ", "token_endpoint"},
		{"client_id", " ", "client_id"},
		{"device_code", " ", "device_code"},
		{"user_code", " ", "user_code"},
		{"verification_uri", " ", "verification_uri"},
		{"expires_in", nil, "expires_in"},
		{"expires_in", -1, "expired"},
		{"request", nil, "server rejected"},
		{"denial", nil, "device sign-in was denied"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			var polls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				origin := "http://" + r.Host
				var body map[string]any
				switch r.URL.Path {
				case "/.well-known/oauth-authorization-server/api/auth":
					body = map[string]any{
						"issuer":                        origin + "/api/auth",
						"registration_endpoint":         origin + "/register",
						"device_authorization_endpoint": origin + "/device",
						"token_endpoint":                origin + "/token",
						"scopes_supported":              cliOAuthScopes,
					}
				case "/register":
					if tc.field == "token_endpoint" {
						t.Error("registered without a token endpoint")
					}
					body = map[string]any{"client_id": "test"}
				case "/device":
					if tc.field == "request" {
						w.WriteHeader(http.StatusBadRequest)
						_ = json.NewEncoder(w).Encode(map[string]string{
							"error": "invalid_request", "error_description": "private-detail",
						})
						return
					}
					if tc.field == "client_id" {
						t.Error("requested a code without a client ID")
					}
					body = map[string]any{
						"device_code": "local", "user_code": "DEMO-CODE",
						"verification_uri": origin + "/verify", "verification_uri_complete": "  ",
						"expires_in": 60, "interval": 1,
					}
				case "/token":
					polls.Add(1)
					if r.Header.Get("Authorization") != "" || r.FormValue("client_id") != "test" ||
						r.PostForm.Get("device_code") != "local" || r.PostForm.Has("client_secret") {
						t.Error("expected a public client device token form")
					}
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]string{
						"error": "access_denied", "error_description": "private-detail",
					})
					return
				default:
					t.Errorf("unexpected request to %s", r.URL.Path)
					http.Error(w, "unexpected", http.StatusBadRequest)
					return
				}
				if _, ok := body[tc.field]; ok {
					if tc.value == nil {
						delete(body, tc.field)
					} else {
						body[tc.field] = tc.value
					}
				}
				_ = json.NewEncoder(w).Encode(body)
			}))
			defer server.Close()
			credential, err := LoginDeviceCode(t.Context(), server.URL)
			if credential != nil || err == nil || !strings.Contains(err.Error(), tc.want) ||
				strings.Contains(err.Error(), "private-detail") {
				t.Fatalf("expected no credential and a %q error, got %v", tc.want, err)
			}
			if tc.field == "denial" {
				if polls.Load() != 1 || !strings.Contains(err.Error(), "account login --device") {
					t.Fatalf("expected one poll and retry guidance, got %d polls and %v", polls.Load(), err)
				}
			} else if polls.Load() != 0 {
				t.Fatal("polled with incomplete authorization instructions")
			}
		})
	}
}
