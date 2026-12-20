// Package auth implements OAuth2 Authorization Code + PKCE for CLI login.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/Life-USTC/CLI/internal/config"
	coreserver "github.com/Life-USTC/client-core/server"
	"golang.org/x/oauth2"
)

func b64url(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

func generatePKCE() (verifier, challenge string, err error) {
	verifier, err = coreserver.OAuthCodeVerifier()
	if err != nil {
		return "", "", fmt.Errorf("failed to read secure random bytes: %w", err)
	}
	return verifier, coreserver.OAuthCodeChallenge(verifier), nil
}

func randomState() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to read secure random bytes: %w", err)
	}
	return b64url(b), nil
}

func discoverOAuthMetadata(ctx context.Context, server string) (map[string]any, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	return coreserver.DiscoverOAuthMetadataWithFallback[map[string]any](ctx, client, server)
}

const cliOAuthClientName = "life-ustc-cli"

var cliOAuthScopes = []string{
	"email",
	"offline_access",
	"account.client-activity:read",
	"account.profile:read",
	"catalog.bus:read",
	"catalog.course:read",
	"catalog.link:read",
	"catalog.schedule:read",
	"catalog.section:read",
	"catalog.teacher:read",
	"community.comment:write",
	"community.description:write",
	"community.section-homework:write",
	"workspace.bus-preferences:write",
	"workspace.calendar:read",
	"workspace.calendar-feed:read",
	"workspace.exam:read",
	"workspace.homework:write",
	"workspace.link-pin:write",
	"workspace.overview:read",
	"workspace.schedule:read",
	"workspace.subscription:write",
	"workspace.todo:write",
	"workspace.upload:write",
	"workspace.young-notification:read",
	"workspace.young-notification:write",
	"workspace.young-subscription:read",
	"workspace.young-subscription:write",
}

func oauthScopesFromMetadata(meta map[string]any) ([]string, error) {
	// Older installations do not advertise favorites. Ask for the additional
	// scope only during a new login on a server that implements it.
	scopes := cliOAuthScopes
	if supported, ok := meta["scopes_supported"].([]any); ok {
		for _, scope := range supported {
			if scope == "workspace.saved-item:write" {
				scopes = append(scopes, "workspace.saved-item:write")
				break
			}
		}
	}
	return coreserver.OAuthScopesFromMetadata(meta, scopes)
}

func registerPublicClient(ctx context.Context, endpoint string, registration coreserver.OAuthClientRegistration) (map[string]any, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	return coreserver.RegisterOAuthClient[map[string]any](ctx, client, endpoint, registration)
}

// SessionError includes a recovery step for the user. Keep provider details out.
type SessionError string

func (e SessionError) Error() string { return string(e) }

const (
	ErrLoginRequired SessionError = "Run life-ustc account login to sign in again"
	ErrSaveLogin     SessionError = "could not save the refreshed login. Check access to the CLI config directory, then run life-ustc account login"
	ErrRetryRefresh  SessionError = "Please try again later"
)

func refreshTokenRequest(ctx context.Context, client *http.Client, endpoint, clientID, refreshToken, scope, resource string) (*oauth2.Token, error) {
	form := coreserver.OAuthRefreshForm(clientID, refreshToken, scope, []string{resource})
	token, err := coreserver.OAuthTokenRequest(ctx, client, endpoint, form, time.Now)
	err = coreserver.RedactOAuthRejection(err)
	rejected, ok := errors.AsType[*oauth2.RetrieveError](err)
	if !ok || rejected == nil || rejected.Response == nil {
		return token, err
	}
	if rejected.Response.StatusCode == http.StatusBadRequest || rejected.Response.StatusCode == http.StatusUnauthorized {
		switch rejected.ErrorCode {
		case "invalid_grant", "invalid_scope", "invalid_target", "invalid_client", "unauthorized_client":
			return nil, fmt.Errorf("%w\n%w", err, ErrLoginRequired)
		}
	}
	return nil, fmt.Errorf("%w\n%w", err, ErrRetryRefresh)
}

func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return fmt.Errorf("unsupported platform")
	}
	return cmd.Start()
}

func callbackRedirectURI(addr net.Addr) string {
	return fmt.Sprintf("http://%s/callback", addr.String())
}

// Login runs the full OAuth2 Authorization Code + PKCE flow.
// Returns a credential to store.
func Login(ctx context.Context, server string) (*config.Credential, error) {
	server = strings.TrimRight(server, "/")
	fmt.Printf("Logging in to %s ...\n", server)

	meta, err := discoverOAuthMetadata(ctx, server)
	if err != nil {
		return nil, err
	}

	authEndpoint := stringFromMap(meta, "authorization_endpoint")
	tokenEndpoint := stringFromMap(meta, "token_endpoint")
	regEndpoint := stringFromMap(meta, "registration_endpoint")
	if regEndpoint == "" {
		return nil, fmt.Errorf("server does not advertise a registration_endpoint")
	}
	resource := coreserver.OAuthResourceFromMetadata(server, meta)
	scopes, err := oauthScopesFromMetadata(meta)
	if err != nil {
		return nil, err
	}
	scope := strings.Join(scopes, " ")

	// Start local callback server
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer func() { _ = listener.Close() }()
	redirectURI := callbackRedirectURI(listener.Addr())

	// Register client
	clientInfo, err := registerPublicClient(
		ctx, regEndpoint, coreserver.OAuthNativeCodeRegistration(cliOAuthClientName, redirectURI, scopes),
	)
	if err != nil {
		return nil, err
	}
	clientID, _ := clientInfo["client_id"].(string)

	// PKCE
	verifier, challenge, err := generatePKCE()
	if err != nil {
		return nil, err
	}
	state, err := randomState()
	if err != nil {
		return nil, err
	}

	grant := coreserver.NewOAuthPublicGrant(&http.Client{Timeout: 15 * time.Second}, coreserver.OAuthPublicGrantConfig{
		AuthorizationEndpoint: authEndpoint,
		TokenEndpoint:         tokenEndpoint,
		ClientID:              clientID,
		RedirectURI:           redirectURI,
		Scopes:                scopes,
		Resource:              resource,
	})
	authURL := grant.AuthorizationURL(state, challenge)

	ch := make(chan callbackResult, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", oauthCallbackHandler(ch, redirectURI, state))
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(listener) }()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	// Open browser
	fmt.Println()
	if err := openBrowser(authURL); err != nil {
		fmt.Println("Could not open browser automatically.")
	}
	fmt.Println("If the browser didn't open, visit this URL:")
	fmt.Printf("  %s\n\n", authURL)
	fmt.Println("Waiting for authentication...")

	// Wait for callback (5 min timeout)
	var result callbackResult
	select {
	case result = <-ch:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(5 * time.Minute):
		return nil, fmt.Errorf("authentication timed out")
	}

	if result.err != nil {
		return nil, result.err
	}

	tok, err := grant.ExchangeCode(ctx, result.code, verifier)
	if err != nil {
		var rejected *oauth2.RetrieveError
		if errors.As(err, &rejected) {
			return nil, errors.New("the server rejected sign-in. Run life-ustc account login to try again")
		}
		return nil, fmt.Errorf("token exchange failed: %w", err)
	}

	token := newOAuthToken(tok)
	return oauthTokenToCredential(clientID, resource, token, "", scope, time.Now())
}

// RefreshToken attempts to refresh the access token.
func RefreshToken(ctx context.Context, server string, cred *config.Credential) (*config.Credential, error) {
	server = strings.TrimRight(server, "/")
	if strings.TrimSpace(cred.RefreshToken) == "" {
		return nil, fmt.Errorf("no refresh token. %w", ErrLoginRequired)
	}
	meta, err := discoverOAuthMetadata(ctx, server)
	if err != nil {
		return nil, err
	}
	tokenEndpoint := stringFromMap(meta, "token_endpoint")
	resource := strings.TrimSpace(cred.Resource)
	if resource == "" {
		resource = coreserver.OAuthResourceFromMetadata(server, meta)
	}

	client := &http.Client{Timeout: 15 * time.Second}
	tok, err := refreshTokenRequest(ctx, client, tokenEndpoint, cred.ClientID, cred.RefreshToken, cred.Scope, resource)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("refresh failed: %w", err)
	}

	token := newOAuthToken(tok)
	return oauthTokenToCredential(cred.ClientID, resource, token, cred.RefreshToken, cred.Scope, time.Now())
}
