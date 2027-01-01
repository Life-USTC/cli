package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/config"
)

func TestKnownMissingScopeDoesNotRefresh(t *testing.T) {
	const server = "https://example.test"
	for _, tc := range []struct {
		name, method, path, granted, missing string
	}{
		{"client activity", "GET", "/api/account/client-activity", "account.profile:read", "account.client-activity:read"},
		{"favorites", "GET", "/api/workspace/saved-items", "account.profile:read", "workspace.saved-item:read"},
		{"favorite type filter", "GET", "/api/workspace/saved-items?type=organizer", "workspace.saved-item:write", "workspace.young-subscription:read"},
		{"favorite record", "PUT", "/api/workspace/saved-items/event/synthetic-id", "workspace.saved-item:write", "workspace.young-subscription:write"},
		{"Young notifications", "GET", "/api/workspace/young-notifications", "account.profile:read", "workspace.young-notification:read"},
		{"Young events", "GET", "/api/workspace/young-event-subscriptions", "account.profile:read", "workspace.young-subscription:read"},
		{"Young organizers", "GET", "/api/workspace/young-organizer-subscriptions/synthetic-id", "account.profile:read", "workspace.young-subscription:read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			cred := scopeTestCredential(tc.granted)
			if err := config.SaveCredentials(server, cred); err != nil {
				t.Fatal(err)
			}
			transport, err := newAuthTransport(server, cred, func(context.Context, string, *config.Credential) (*config.Credential, error) {
				t.Error("refreshed a grant with an already known missing scope")
				return nil, errors.New("unexpected refresh")
			}, roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			client := Client{Server: server, HTTPClient: newHTTPClient(transport)}
			resp, err := client.DoRaw(t.Context(), tc.method, tc.path, nil, nil, "", nil)
			if resp != nil {
				_ = resp.Body.Close()
			}
			if resp != nil || !WriteRejected(err) {
				t.Fatalf("expected an HTTP rejection, got %v, %v", resp, err)
			}
			if got := SafeResponseError(err).Error(); !strings.Contains(got, "does not grant "+tc.missing) ||
				!strings.Contains(got, "life-ustc account login") || strings.Contains(got, "synthetic-id") {
				t.Fatalf("wrong safe recovery hint: %s", got)
			}
		})
	}
}

func TestScopeChecksPreserveOtherResponsesAndRefresh(t *testing.T) {
	const server = "https://example.test"
	const path = "/api/workspace/young-event-subscriptions"
	for _, tc := range []struct {
		name, target, scopes  string
		firstStatus, wantCode int
		wantRefresh           bool
	}{
		{"success despite old scopes", server + path, "account.profile:read", http.StatusOK, http.StatusOK, false},
		{"other origin", "https://another.example.test" + path, "account.profile:read", http.StatusUnauthorized, http.StatusUnauthorized, false},
		{"other port", "https://example.test:8443" + path, "account.profile:read", http.StatusUnauthorized, http.StatusUnauthorized, false},
		{"known write also grants read", server + path, "workspace.young-subscription:write", http.StatusUnauthorized, http.StatusOK, true},
		{"no recorded scopes", server + path, "", http.StatusUnauthorized, http.StatusOK, true},
		{"unknown route", server + "/api/other-feature", "account.profile:read", http.StatusUnauthorized, http.StatusOK, true},
		{"forbidden", server + path, "account.profile:read", http.StatusForbidden, http.StatusForbidden, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			cred := scopeTestCredential(tc.scopes)
			if err := config.SaveCredentials(server, cred); err != nil {
				t.Fatal(err)
			}
			refreshed := false
			transport, err := newAuthTransport(server, cred, func(context.Context, string, *config.Credential) (*config.Credential, error) {
				refreshed = true
				next := *cred
				next.AccessToken = "refreshed-fixture"
				return &next, nil
			}, roundTripFunc(func(req *http.Request) (*http.Response, error) {
				status := tc.firstStatus
				if req.Header.Get("Authorization") == "Bearer refreshed-fixture" {
					status = http.StatusOK
				}
				return &http.Response{StatusCode: status, Body: http.NoBody}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, tc.target, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer original-fixture")
			resp, err := transport.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != tc.wantCode || refreshed != tc.wantRefresh {
				t.Fatalf("got HTTP %d, refresh %t, want HTTP %d, refresh %t", resp.StatusCode, refreshed, tc.wantCode, tc.wantRefresh)
			}
		})
	}
}

func scopeTestCredential(scopes string) *config.Credential {
	return &config.Credential{
		ClientID:    "fixture-client",
		AccessToken: "original-fixture",
		ExpiresAt:   float64(time.Now().Add(time.Hour).Unix()),
		Scope:       scopes,
	}
}
