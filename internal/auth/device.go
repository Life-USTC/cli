package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Life-USTC/CLI/internal/config"
	coreserver "github.com/Life-USTC/client-core/server"
	"golang.org/x/oauth2"
)

// LoginDeviceCode runs the RFC 8628 Device Authorization Grant flow.
// It prints a user code for the user to enter in a browser, then polls
// the token endpoint until approved, denied, or expired.
func LoginDeviceCode(ctx context.Context, server string) (*config.Credential, error) {
	server = strings.TrimRight(server, "/")
	fmt.Printf("Logging in to %s via device code ...\n", server)

	meta, err := discoverOAuthMetadata(ctx, server)
	if err != nil {
		return nil, err
	}

	deviceEndpoint := stringFromMap(meta, "device_authorization_endpoint")
	tokenEndpoint := stringFromMap(meta, "token_endpoint")
	regEndpoint := stringFromMap(meta, "registration_endpoint")

	if deviceEndpoint == "" {
		return nil, fmt.Errorf("server does not support device authorization (no device_authorization_endpoint in metadata)")
	}
	if tokenEndpoint == "" {
		return nil, errors.New("server does not advertise a token_endpoint")
	}
	if regEndpoint == "" {
		return nil, fmt.Errorf("server does not advertise a registration_endpoint")
	}
	resource := coreserver.OAuthResourceFromMetadata(server, meta)
	scopes, err := oauthScopesFromMetadata(meta)
	if err != nil {
		return nil, err
	}
	scope := strings.Join(scopes, " ")

	// Register client
	clientInfo, err := registerPublicClient(
		ctx, regEndpoint, coreserver.OAuthNativeDeviceRegistration(cliOAuthClientName, scopes),
	)
	if err != nil {
		return nil, err
	}
	clientID := stringFromMap(clientInfo, "client_id")
	if clientID == "" {
		return nil, errors.New("client registration response missing client_id")
	}

	grant := coreserver.NewOAuthPublicGrant(&http.Client{Timeout: 15 * time.Second}, coreserver.OAuthPublicGrantConfig{
		DeviceAuthorizationEndpoint: deviceEndpoint,
		TokenEndpoint:               tokenEndpoint,
		ClientID:                    clientID,
		Scopes:                      scopes,
		Resource:                    resource,
	})
	res, err := grant.RequestDeviceCode(ctx)
	if err != nil {
		var rejected *oauth2.RetrieveError
		if errors.As(err, &rejected) {
			err = errors.New("the server rejected the device code request")
		}
		return nil, fmt.Errorf("%w\nTry life-ustc account login for browser sign-in", err)
	}

	link := deviceVerificationLink(res)
	fmt.Println()
	fmt.Println("To sign in, visit:")
	fmt.Printf("  %s\n", link)
	fmt.Println()
	fmt.Printf("And enter the code: %s\n\n", strings.TrimSpace(res.UserCode))
	_ = openBrowser(link)

	fmt.Println("Waiting for authorization...")

	tok, err := grant.PollDeviceToken(ctx, res)
	if err != nil {
		return nil, devicePollError(err, res.Expiry)
	}

	token := newOAuthToken(tok)
	return oauthTokenToCredential(clientID, resource, token, "", scope, time.Now())
}

func deviceVerificationLink(res *oauth2.DeviceAuthResponse) string {
	if link := strings.TrimSpace(res.VerificationURIComplete); link != "" {
		return link
	}
	return strings.TrimSpace(res.VerificationURI)
}

func devicePollError(err error, deadline time.Time) error {
	const retry = "Run life-ustc account login --device to try again"
	status, _ := coreserver.ClassifyOAuthDevicePollError(err)
	switch {
	case status == coreserver.OAuthDevicePollExpired ||
		(errors.Is(err, context.DeadlineExceeded) && !time.Now().Before(deadline)):
		return errors.New("the device code expired. " + retry)
	case status == coreserver.OAuthDevicePollDenied:
		return errors.New("device sign-in was denied. " + retry)
	case status == coreserver.OAuthDevicePollInvalid:
		return errors.New("the device code is no longer valid. " + retry)
	}
	var rejected *oauth2.RetrieveError
	if errors.As(err, &rejected) {
		return errors.New("the server could not finish device sign-in. " + retry)
	}
	return fmt.Errorf("device authorization failed: %w", err)
}
