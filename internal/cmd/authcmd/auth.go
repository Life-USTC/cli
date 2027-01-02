package authcmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/auth"
	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/output"
)

// SessionOutput describes the saved authorization for one server.
type SessionOutput struct {
	Server          string  `json:"server"`
	Authenticated   bool    `json:"authenticated"`
	Expired         *bool   `json:"expired,omitempty"`
	Scope           *string `json:"scope,omitempty"`
	HasRefreshToken *bool   `json:"hasRefreshToken,omitempty"`
}

// LogoutOutput reports whether the local authorization was removed.
type LogoutOutput struct {
	Server  string `json:"server"`
	Removed bool   `json:"removed"`
}

// TokenOutput carries the access token requested by account token.
type TokenOutput struct {
	AccessToken string `json:"accessToken"`
}

func withServer(action func(context.Context, string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) != 0 {
			return fmt.Errorf("%s takes no positional arguments. Select a server with --server <url>", cmd.CommandPath())
		}
		server, _ := cmd.Flags().GetString("server")
		if !cmd.Flags().Changed("server") {
			var err error
			server, err = config.ResolveDefaultServer()
			if err != nil {
				return fmt.Errorf("%w. Select a server with --server <url>", err)
			}
		}
		if err := config.ValidateServer(server); err != nil {
			return fmt.Errorf("invalid --server: %w", err)
		}
		return action(cmd.Context(), server)
	}
}

func runAuthStatus(_ context.Context, server string) error {
	cred, err := config.LoadCredentials(server)
	if err != nil {
		return err
	}
	if output.IsJSON() {
		data := SessionOutput{Server: server, Authenticated: cred != nil}
		if cred != nil {
			expired, hasRefreshToken := config.IsTokenExpired(cred), cred.RefreshToken != ""
			data.Expired, data.Scope, data.HasRefreshToken = &expired, &cred.Scope, &hasRefreshToken
		}
		return output.JSON(data)
	}
	if cred == nil {
		output.Warning(fmt.Sprintf("Not logged in to %s", server))
		return nil
	}
	status := "active"
	if config.IsTokenExpired(cred) {
		status = "expired"
	} else if config.TokenRefreshDue(cred) {
		status = "active (expires soon)"
	}
	output.KVWithTitle([]output.KVPair{
		{Key: "Server", Value: server},
		{Key: "Status", Value: status},
		{Key: "Scope", Value: cred.Scope},
		{Key: "Refresh token", Value: cred.RefreshToken != ""},
	}, "Auth status")
	return nil
}

func NewCmdLogin() *cobra.Command {
	var useDeviceCode bool

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Log in via browser (OAuth2 + PKCE) or device code flow",
		Long:  "Authorize this CLI to access Life@USTC in a browser. Use --device to sign in on another device. Campus portal queries use a separate grant managed by 'portal auth'.",
		RunE: withServer(func(ctx context.Context, server string) error {
			var cred *config.Credential
			var err error
			if useDeviceCode {
				cred, err = auth.LoginDeviceCode(ctx, server)
			} else {
				cred, err = auth.Login(ctx, server)
			}
			if err != nil {
				return err
			}
			if err := config.SaveSignIn(ctx, server, cred); err != nil {
				return err
			}
			output.Success(fmt.Sprintf("Logged in to %s", server))
			return nil
		}),
	}

	cmd.Flags().BoolVar(&useDeviceCode, "device", false, "Use device code flow (no browser redirect needed)")
	cmd.Flags().BoolVar(&useDeviceCode, "device-code", false, "Use device code flow (alias for --device)")

	return cmd
}

func NewCmdLogout() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Remove the saved login for the selected server",
		Example: `  # Inspect the current login, then remove it locally
  life-ustc account session
  life-ustc account logout

  # Remove only the login for a different server
  life-ustc account logout --server https://example.com --json`,
		RunE: withServer(func(ctx context.Context, server string) error {
			removed, err := config.RemoveCredentialsContext(ctx, server)
			if err != nil {
				return err
			}
			if output.IsJSON() {
				return output.JSON(LogoutOutput{Server: server, Removed: removed})
			}
			if removed {
				output.Success(fmt.Sprintf("Logged out from %s", server))
			} else {
				output.Warning("No credentials found for this server.")
			}
			return nil
		}),
	}
}

func NewCmdSession() *cobra.Command {
	return &cobra.Command{
		Use:   "session",
		Short: "Show authentication status",
		RunE:  withServer(runAuthStatus),
	}
}

func NewCmdToken() *cobra.Command {
	return &cobra.Command{
		Use:   "token",
		Short: "Print the current access token",
		Long:  "Print the current Life@USTC access token. Keep this output out of logs and support requests, including when using --json.",
		RunE: withServer(func(ctx context.Context, server string) error {
			cred, err := config.LoadCredentials(server)
			if err != nil {
				return err
			}
			if cred == nil {
				return fmt.Errorf("not logged in. Run `life-ustc account login` first")
			}
			if config.TokenRefreshDue(cred) {
				cred, err = auth.RefreshSavedCredential(ctx, server, cred, nil)
				if err != nil {
					return err
				}
			}
			if output.IsJSON() {
				return output.JSON(TokenOutput{AccessToken: cred.AccessToken})
			}
			_, err = fmt.Println(cred.AccessToken)
			return err
		}),
	}
}
