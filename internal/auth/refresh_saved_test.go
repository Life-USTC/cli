package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/config"
)

func TestRefreshReplyCannotOverwriteAnotherLogin(t *testing.T) {
	const server = "https://example.test"
	const otherServer = "https://other.example.test"
	for _, race := range []string{"logout", "sign in again", "sign in elsewhere", "canceled caller"} {
		t.Run(race, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			used := &config.Credential{ClientID: "old", AccessToken: "old-access", RefreshToken: "old-refresh", ExpiresAt: 1}
			if err := config.SaveCredentials(server, used); err != nil {
				t.Fatal(err)
			}
			renewed := &config.Credential{ClientID: used.ClientID, AccessToken: "renewed", ExpiresAt: float64(time.Now().Add(time.Hour).Unix())}
			other := &config.Credential{ClientID: "another", AccessToken: "replaced", ExpiresAt: renewed.ExpiresAt}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			got, err := RefreshSavedCredential(ctx, server, used, func(context.Context, string, *config.Credential) (*config.Credential, error) {
				var err error
				switch race {
				case "logout":
					_, err = config.RemoveCredentials(server)
				case "sign in again":
					err = config.SaveCredentials(server, other)
				case "sign in elsewhere":
					err = config.SaveCredentials(otherServer, other)
				case "canceled caller":
					cancel()
				}
				if err != nil {
					t.Fatal(err)
				}
				return renewed, nil
			})
			saved, loadErr := config.LoadCredentials(server)
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			switch race {
			case "logout":
				if got != nil || !errors.Is(err, ErrSavedLoginChanged) || saved != nil {
					t.Fatalf("late refresh revived logged-out session, error = %v", err)
				}
			case "sign in again":
				if got != nil || !errors.Is(err, ErrSavedLoginChanged) || saved == nil || *saved != *other {
					t.Fatalf("late refresh took over a new login, error = %v", err)
				}
			case "sign in elsewhere":
				if err != nil || saved == nil || *saved != *renewed {
					t.Fatalf("refresh did not save the active login, error = %v", err)
				}
				savedOther, err := config.LoadCredentials(otherServer)
				if err != nil || savedOther == nil || *savedOther != *other {
					t.Fatalf("refresh overwrote a different server's login, error = %v", err)
				}
			case "canceled caller":
				if !errors.Is(err, context.Canceled) || saved == nil || *saved != *renewed {
					t.Fatalf("a completed rotation was discarded after cancellation, error = %v", err)
				}
			}
		})
	}
}

func TestWaitForCredentialRefreshRespectsContext(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const server = "https://example.test"
	release, err := config.LockCredentialRefresh(t.Context(), server)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	_, err = RefreshSavedCredential(ctx, server, &config.Credential{}, func(context.Context, string, *config.Credential) (*config.Credential, error) {
		t.Fatal("a canceled waiter contacted the provider")
		return nil, nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("lock waiter returned %v", err)
	}
}

func TestRefreshRetainsSessionIdentityUntilSignIn(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const server = "https://example.test"
	base := &config.Credential{ClientID: "reused-client", AccessToken: "old-access", ExpiresAt: 1}
	if err := config.SaveSignIn(t.Context(), server, base); err != nil {
		t.Fatal(err)
	}
	old, err := config.LoadCredentials(server)
	if err != nil || old == nil || old.SessionID == "" {
		t.Fatalf("missing local session identifier, error = %v", err)
	}
	next, err := RefreshSavedCredential(t.Context(), server, old, func(context.Context, string, *config.Credential) (*config.Credential, error) {
		return &config.Credential{
			ClientID: old.ClientID, AccessToken: "renewed", ExpiresAt: float64(time.Now().Add(time.Hour).Unix()),
		}, nil
	})
	if err != nil || next == nil || next.SessionID != old.SessionID {
		t.Fatalf("refresh changed the local session identifier, error = %v", err)
	}
	if err := config.SaveSignIn(t.Context(), server, next); err != nil {
		t.Fatal(err)
	}
	cred, err := RefreshSavedCredential(t.Context(), server, next, func(context.Context, string, *config.Credential) (*config.Credential, error) {
		t.Fatal("a command under the old login tried to renew a new login")
		return nil, nil
	})
	if cred != nil || !errors.Is(err, ErrSavedLoginChanged) {
		t.Fatalf("a command under the old login adopted a new session, error = %v", err)
	}
}
