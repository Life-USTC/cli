package auth

import (
	"context"
	"time"

	"github.com/Life-USTC/CLI/internal/config"
)

const ErrSavedLoginChanged SessionError = "saved login changed while the command was running. Check life-ustc account session, then try again"

// RefreshSavedCredential reconciles this command's credential with the saved
// login before making an OAuth request. A new sign-in must not be used to retry
// a request started by the previous login. The client ID also distinguishes
// older saved sessions that predate the local session identifier.
func RefreshSavedCredential(ctx context.Context, server string, used *config.Credential, refresh func(context.Context, string, *config.Credential) (*config.Credential, error)) (*config.Credential, error) {
	if used == nil {
		return nil, ErrLoginRequired
	}
	release, err := config.LockCredentialRefresh(ctx, server)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrSaveLogin
	}
	defer release()

	current, err := config.LoadCredentials(server)
	if err != nil {
		return nil, ErrSaveLogin
	}
	if current == nil || current.ClientID != used.ClientID || current.SessionID != used.SessionID {
		return nil, ErrSavedLoginChanged
	}
	if *current != *used && !config.IsTokenExpired(current) {
		return current, ctx.Err()
	}
	if refresh == nil {
		refresh = RefreshToken
	}
	original := *current
	next, err := refresh(ctx, server, current)
	if err != nil {
		return nil, err
	}
	if next == nil {
		return nil, ErrRetryRefresh
	}
	next.SessionID = original.SessionID

	// A successful exchange may have rotated the refresh token. Finish saving
	// it even if this request was canceled just after the server replied.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	saved, err := config.ReplaceCredentials(saveCtx, server, original, next)
	if err != nil {
		return nil, ErrSaveLogin
	}
	if !saved {
		return nil, ErrSavedLoginChanged
	}
	return next, ctx.Err()
}
