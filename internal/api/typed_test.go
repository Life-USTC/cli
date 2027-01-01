package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/auth"
	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/client-core/server/openapi"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestReadTypedDocumentRetainsOnlyValidatedJSON(t *testing.T) {
	const valid = `{"error":null,"maxPinnedLinks":8,"pinnedSlugs":["news"]}`
	for _, body := range []string{valid, `{"pinnedSlugs":[]}`, `{"error":null,"pinnedSlugs":1}`, `null`} {
		resp := &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}
		item, doc, err := ReadTypedDocument[openapi.WorkspaceLinkPinResponseSchema](resp, nil)
		if body == valid {
			if err != nil || item == nil || item.MaxPinnedLinks != 8 || string(doc) != body {
				t.Errorf("expected model and original document, got %v, %s, %v", item, doc, err)
			}
		} else if err == nil || item != nil || doc != nil {
			t.Errorf("invalid document must return only an error, got %v, %s, %v", item, doc, err)
		}
	}
}

func TestTypedPageRequiresWireListAndCounts(t *testing.T) {
	const complete = `{"data": [ ], "pagination":{"page":1,"pageSize":20,"total":0,"totalPages":1}}`
	const missingCount = `{"data":[],"pagination":{"page":1,"pageSize":20,"totalPages":1}}`
	for _, tc := range []struct {
		name string
		read func(*http.Response, error) (any, error)
	}{
		{"exams", ParseResponse[openapi.SubscribedExamsResponseSchema]},
		{"calendar", ParseResponse[openapi.PersonalCalendarPageSchema]},
		{"class homework", ParseResponse[openapi.HomeworksListResponseSchema]},
		{"subscribed homework", ParseResponse[openapi.SubscribedHomeworksResponseSchema]},
		{"comments", ParseResponse[openapi.CommentsListResponseSchema]},
		{"uploads", ParseResponse[openapi.UploadsListResponseSchema]},
		{"Young activities", ParseResponse[openapi.PaginatedYoungEventResponseSchema]},
		{"Young organizers", ParseResponse[openapi.PaginatedYoungOrganizerResponseSchema]},
		{"Young event subscriptions", ParseResponse[openapi.YoungEventSubscriptionListSchema]},
		{"Young organizer subscriptions", ParseResponse[openapi.YoungOrganizerSubscriptionListSchema]},
		{"Young notifications", ParseResponse[openapi.YoungNotificationListSchema]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, body := range []string{complete, missingCount} {
				resp := &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
				}
				data, err := tc.read(resp, nil)
				if body == complete && (err != nil || data == nil) {
					t.Errorf("valid empty page was lost: %v, %v", data, err)
				}
				if body == missingCount && (err == nil || data != nil) {
					t.Errorf("response without a total returned data: %v, %v", data, err)
				}
			}
		})
	}
}

func TestAuthTransportRetriesWithFreshBody(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())

	const server = "https://example.test"
	cred := &config.Credential{
		ClientID:     "client",
		AccessToken:  "old-token",
		RefreshToken: "refresh-token",
		ExpiresAt:    float64(time.Now().Add(time.Hour).Unix()),
	}
	if err := config.SaveCredentials(server, cred); err != nil {
		t.Fatal(err)
	}
	calls := 0
	transport, err := newAuthTransport(
		server,
		cred,
		func(_ context.Context, _ string, cred *config.Credential) (*config.Credential, error) {
			return &config.Credential{
				ClientID:     cred.ClientID,
				AccessToken:  "new-token",
				RefreshToken: cred.RefreshToken,
				ExpiresAt:    float64(time.Now().Add(time.Hour).Unix()),
			}, nil
		},
		roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			body, err := io.ReadAll(req.Body)
			if err != nil {
				t.Fatalf("read body on call %d: %v", calls, err)
			}
			_ = req.Body.Close()

			switch calls {
			case 1:
				if got := req.Header.Get("Authorization"); got != "Bearer old-token" {
					t.Fatalf("first Authorization = %q", got)
				}
				if string(body) != `{"title":"first"}` {
					t.Fatalf("first body = %q", body)
				}
				return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader("unauthorized"))}, nil
			case 2:
				if got := req.Header.Get("Authorization"); got != "Bearer new-token" {
					t.Fatalf("retry Authorization = %q", got)
				}
				if string(body) != `{"title":"first"}` {
					t.Fatalf("retry body = %q", body)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
			default:
				t.Fatalf("unexpected call %d", calls)
				return nil, nil
			}
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequest(http.MethodPost, "https://example.test/api/workspace/todos", strings.NewReader(`{"title":"first"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

func TestFailedLoginPersistenceStopsRequestAndReplay(t *testing.T) {
	const server = "https://example.test"
	for _, tc := range []struct {
		name      string
		remaining time.Duration
		wantCalls int
	}{
		{"early refresh", 30 * time.Second, 0},
		{"expired", -time.Minute, 0},
		{"401 refresh", time.Hour, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("LIFE_USTC_CONFIG_DIR", dir)
			calls, refreshes := 0, 0
			cred := &config.Credential{AccessToken: "old", ExpiresAt: float64(time.Now().Add(tc.remaining).Unix())}
			if err := config.SaveCredentials(server, cred); err != nil {
				t.Fatal(err)
			}
			transport, err := newAuthTransport(server, cred, func(context.Context, string, *config.Credential) (*config.Credential, error) {
				refreshes++
				// Simulate the credential store becoming unreadable just as the
				// provider returns the new tokens.
				file := filepath.Join(dir, "credentials.json")
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(file, 0o700); err != nil {
					t.Fatal(err)
				}
				return &config.Credential{AccessToken: "new", RefreshToken: "private-refresh", ExpiresAt: float64(time.Now().Add(time.Hour).Unix())}, nil
			}, roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				_ = req.Body.Close()
				return &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			client := Client{Server: server, HTTPClient: newHTTPClient(transport)}
			resp, err := client.DoRaw(t.Context(), http.MethodPost, "/api/workspace/todos", nil, strings.NewReader(`{"title":"fixture"}`), "application/json", nil)
			if resp != nil || !errors.Is(err, auth.ErrSaveLogin) || err.Error() != auth.ErrSaveLogin.Error() || calls != tc.wantCalls || refreshes != 1 {
				t.Fatalf("response=%v, error=%v, requests=%d, refreshes=%d", resp, err, calls, refreshes)
			}
		})
	}
}

func TestReadResponseFormatsJSONErrors(t *testing.T) {
	resp := &http.Response{
		StatusCode: http.StatusBadRequest,
		Header:     http.Header{"Content-Type": []string{"application/problem+json"}},
		Body:       io.NopCloser(strings.NewReader(`{"message":"bad input","ignored":true}`)),
		Request: &http.Request{
			Method: http.MethodPost,
			URL:    &url.URL{Path: "/api/workspace/todos"},
		},
	}

	_, _, err := ReadResponse(resp, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if got, want := err.Error(), "POST /api/workspace/todos → 400: bad input"; got != want {
		t.Fatalf("error = %q, want %q", got, want)
	}
}

func TestReadResponseFormatsEmptyErrors(t *testing.T) {
	resp := &http.Response{
		StatusCode: http.StatusNotFound,
		Body:       io.NopCloser(strings.NewReader("")),
		Request: &http.Request{
			Method: http.MethodGet,
			URL:    &url.URL{Path: "/api/missing"},
		},
	}

	_, _, err := ReadResponse(resp, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if got, want := err.Error(), "GET /api/missing → 404"; got != want {
		t.Fatalf("error = %q, want %q", got, want)
	}
}

func TestIsJSONContentType(t *testing.T) {
	for _, contentType := range []string{
		"application/json",
		"application/json; charset=utf-8",
		"application/problem+json",
		"APPLICATION/PROBLEM+JSON",
	} {
		if !IsJSONContentType(contentType) {
			t.Fatalf("%q should be JSON", contentType)
		}
	}
	for _, contentType := range []string{"text/json", "application/jsonp", ""} {
		if IsJSONContentType(contentType) {
			t.Fatalf("%q should not be JSON", contentType)
		}
	}
}

func TestDecodeResponseBody(t *testing.T) {
	got, err := DecodeResponseBody([]byte(`{"ok":true}`), "application/problem+json", false)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := got.(map[string]any)
	if !ok || m["ok"] != true {
		t.Fatalf("decoded = %#v, want JSON map", got)
	}

	got, err = DecodeResponseBody([]byte("plain"), "text/plain", false)
	if err != nil {
		t.Fatal(err)
	}
	if got != "plain" {
		t.Fatalf("decoded = %#v, want plain", got)
	}
}

func TestDecodeResponseBodyMalformedJSONFallback(t *testing.T) {
	if _, err := DecodeResponseBody([]byte("{bad"), "application/json", false); err == nil {
		t.Fatal("expected strict JSON decode error")
	}

	got, err := DecodeResponseBody([]byte("{bad"), "application/json", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "{bad" {
		t.Fatalf("decoded = %#v, want fallback text", got)
	}
}
