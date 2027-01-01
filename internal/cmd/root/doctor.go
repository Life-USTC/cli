package root

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/auth"
	"github.com/Life-USTC/CLI/internal/cmd/portal"
	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/client-core/server/openapi"
	"github.com/spf13/cobra"
)

const statusFields = "platform,portal"

type platformStatus struct {
	Server             string     `json:"server,omitempty"`
	State              string     `json:"state"`
	Saved              bool       `json:"saved"`
	HasRefreshToken    bool       `json:"hasRefreshToken"`
	ExpiresAt          *time.Time `json:"expiresAt,omitempty"`
	MissingScopes      []string   `json:"missingScopes"`
	FavoritesScope     bool       `json:"favoritesScope"`
	FavoritesSupported *bool      `json:"favoritesSupported,omitempty"`
	Check              string     `json:"check"`
	Hint               string     `json:"hint,omitempty"`
}

type authorizationStatus struct {
	Platform platformStatus     `json:"platform"`
	Portal   portal.Diagnostics `json:"portal"`
}

type doctorStatus struct {
	Installation installationStatus `json:"installation"`
	Completion   []completionStatus `json:"completion"`
	authorizationStatus
}

func newCmdAuth() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth <command>",
		Short: "Check Life@USTC and campus portal authorization",
		Long:  "Use account login for Life@USTC and portal auth login for the campus portal.",
		Args:  cobra.NoArgs,
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
	cmd.AddCommand(newCmdAuthStatus())
	return cmd
}

func newCmdAuthStatus() *cobra.Command {
	var check bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the local platform and campus portal sessions",
		Long:  "Check stored authorization without going online. Use --check to verify the platform and selected campus identity against the services.",
		Example: `  life-ustc auth status
  life-ustc auth status --check --json`,
		Annotations: map[string]string{"jsonFields": statusFields},
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			state := collectAuthorization(cmd, check)
			if err := cmd.Context().Err(); err != nil {
				return err
			}
			if output.IsJSON() {
				return output.JSONTo(cmd.OutOrStdout(), state)
			}
			var report strings.Builder
			reportAuthorization(&report, state)
			_, err := io.WriteString(cmd.OutOrStdout(), report.String())
			return err
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Verify sessions online. The platform check may renew the saved login")
	return cmd
}

func newCmdDoctor() *cobra.Command {
	var check bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose installation, completion, and login problems",
		Long:  "Inspect the running executable, PATH, completion files and local sessions. Use --check to include network checks.",
		Example: `  life-ustc doctor
  life-ustc doctor --json
  life-ustc doctor --check --jq '.platform.check'`,
		Annotations: map[string]string{"jsonFields": "installation,completion," + statusFields},
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, _ := os.Executable()
			info, _ := debug.ReadBuildInfo()
			state := doctorStatus{
				Installation:        describeInstallation(path, filepath.SplitList(os.Getenv("PATH")), info, cmd.Root().Version),
				Completion:          describeCompletions(),
				authorizationStatus: collectAuthorization(cmd, check),
			}
			if err := cmd.Context().Err(); err != nil {
				return err
			}
			if output.IsJSON() {
				return output.JSONTo(cmd.OutOrStdout(), state)
			}
			var report strings.Builder
			reportInstallation(&report, state.Installation, state.Completion)
			reportAuthorization(&report, state.authorizationStatus)
			_, err := io.WriteString(cmd.OutOrStdout(), report.String())
			return err
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Verify sessions online. The platform check may renew the saved login")
	return cmd
}

func collectAuthorization(cmd *cobra.Command, check bool) authorizationStatus {
	ctx := cmd.Context()
	var out authorizationStatus
	if !check {
		out.Platform = diagnosePlatform(ctx, cmd, false)
		out.Portal = portal.Diagnose(ctx, false)
		return out
	}
	var checks sync.WaitGroup
	checks.Go(func() { out.Platform = diagnosePlatform(ctx, cmd, true) })
	checks.Go(func() { out.Portal = portal.Diagnose(ctx, true) })
	checks.Wait()
	return out
}

func diagnosePlatform(ctx context.Context, cmd *cobra.Command, check bool) platformStatus {
	status := platformStatus{Check: "not_checked", MissingScopes: []string{}}
	if check {
		status.Check = "skipped"
	}
	flag := cmd.Root().PersistentFlags()
	server, _ := flag.GetString("server")
	if !flag.Changed("server") {
		var err error
		server, err = config.ResolveDefaultServer()
		if err != nil {
			status.State, status.Hint = "unavailable", "Check the CLI server configuration"
			return status
		}
	}
	if err := config.ValidateServer(server); err != nil {
		status.State, status.Hint = "invalid", "Select a valid Life@USTC server with --server"
		return status
	}
	u, _ := url.Parse(server)
	status.Server = (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
	cred, err := config.LoadCredentials(server)
	switch {
	case err != nil:
		status.State, status.Hint = "unavailable", "Check the CLI credential store"
		return status
	case cred == nil || cred.AccessToken == "":
		status.State, status.Hint = "signed_out", "Run life-ustc account login"
		return status
	}
	updatePlatformStatus(&status, cred, false)
	if !check {
		return status
	}

	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client, err := api.NewTypedClient(server, true)
	if err == nil {
		var profile *openapi.MeResponseSchema
		profile, err = api.ReadTypedResponse[openapi.MeResponseSchema](client.AccountProfileGet(probeCtx))
		if err == nil && profile.Id == "" {
			err = errUnexpectedProfile
		}
	}
	status.Check, status.Hint = classifyPlatformCheck(err)
	// A profile check may have renewed the login. Report the current snapshot.
	if current, err := config.LoadCredentials(server); err == nil && current != nil {
		cred = current
	}
	requireFavorites := false
	if status.Check == "available" {
		metadataCtx, done := context.WithTimeout(ctx, 4*time.Second)
		defer done()
		if supported, known := auth.FavoritesSupported(metadataCtx, server); known {
			requireFavorites = supported
			status.FavoritesSupported = &supported
		}
	}
	updatePlatformStatus(&status, cred, requireFavorites)
	if status.Check == "available" && len(status.MissingScopes) != 0 {
		status.Hint = "Run life-ustc account login to review and grant the missing permissions"
	}
	return status
}

func updatePlatformStatus(status *platformStatus, cred *config.Credential, requireFavorites bool) {
	status.Saved = true
	status.HasRefreshToken = cred.RefreshToken != ""
	status.FavoritesScope = auth.HasFavoritesScope(cred.Scope)
	status.MissingScopes = auth.MissingScopes(cred.Scope, requireFavorites)
	status.State = "active"
	if config.IsTokenExpired(cred) {
		status.State = "expired"
	} else if config.TokenRefreshDue(cred) {
		status.State = "expires_soon"
	}
	status.ExpiresAt = nil
	if cred.ExpiresAt > 0 {
		deadline := time.Unix(int64(cred.ExpiresAt), 0).UTC()
		if deadline.Year() >= 1 && deadline.Year() <= 9999 {
			status.ExpiresAt = &deadline
		}
	}
}

var errUnexpectedProfile = errors.New("unexpected account profile")

func classifyPlatformCheck(err error) (state, hint string) {
	switch {
	case err == nil:
		return "available", ""
	case errors.Is(err, context.Canceled):
		return "canceled", ""
	case errors.Is(err, context.DeadlineExceeded):
		return "timed_out", "Retry the platform check later"
	case errors.Is(err, auth.ErrSaveLogin):
		return "storage_unavailable", string(auth.ErrSaveLogin)
	case errors.Is(err, auth.ErrLoginRequired), errors.Is(err, "your login is no longer valid. "+auth.ErrLoginRequired):
		return "session_rejected", string(auth.ErrLoginRequired)
	case errors.Is(err, errUnexpectedProfile):
		return "unexpected_response", "Check that --server points to a Life@USTC server"
	}
	if status, ok := errors.AsType[*api.ResponseStatusError](err); ok {
		switch status.StatusCode {
		case http.StatusForbidden:
			return "permission_denied", "Review the account.profile:read permission"
		case http.StatusUnauthorized:
			if reason, ok := errors.AsType[auth.SessionError](status); ok {
				return "permission_denied", reason.Error()
			}
			return "session_rejected", string(auth.ErrLoginRequired)
		case http.StatusTooManyRequests:
			return "rate_limited", "Retry the platform check later"
		}
	}
	return "unavailable", "Retry the platform check later"
}

func reportAuthorization(w *strings.Builder, s authorizationStatus) {
	fmt.Fprintln(w, "Life@USTC platform")
	if s.Platform.Server != "" {
		fmt.Fprintf(w, "  Server: %s\n", s.Platform.Server)
	}
	fmt.Fprintf(w, "  Session: %s\n", statusLabel(s.Platform.State))
	if s.Platform.ExpiresAt != nil {
		fmt.Fprintf(w, "  Expires at: %s\n", s.Platform.ExpiresAt.Format(time.RFC3339))
	}
	if s.Platform.Saved {
		fmt.Fprintf(w, "  Refresh credential saved: %t\n", s.Platform.HasRefreshToken)
	}
	if s.Platform.Check != "not_checked" {
		fmt.Fprintf(w, "  Online check: %s\n", statusLabel(s.Platform.Check))
	}
	if len(s.Platform.MissingScopes) != 0 {
		fmt.Fprintf(w, "  Missing permissions: %s\n", strings.Join(s.Platform.MissingScopes, ", "))
	}
	reportHint(w, s.Platform.Hint)
	fmt.Fprintf(w, "\nUSTC campus portal\n  Session: %s\n", statusLabel(s.Portal.State))
	if s.Portal.Source != "" {
		fmt.Fprintf(w, "  Source: %s\n", statusLabel(s.Portal.Source))
	}
	if s.Portal.Identity != "" {
		fmt.Fprintf(w, "  Identity: %s\n", s.Portal.Identity)
	}
	if s.Portal.Check != "not_checked" {
		fmt.Fprintf(w, "  Online check: %s\n", statusLabel(s.Portal.Check))
	}
	reportHint(w, s.Portal.Hint)
	for _, service := range s.Portal.Services {
		fmt.Fprintf(w, "  %s: %s\n", statusLabel(service.Name), statusLabel(service.State))
		if service.Hint != "" {
			fmt.Fprintf(w, "    %s\n", service.Hint)
		}
	}
}

func statusLabel(code string) string { return strings.ReplaceAll(code, "_", " ") }

func reportHint(w *strings.Builder, hint string) {
	if hint != "" {
		fmt.Fprintf(w, "  %s\n", hint)
	}
}

func reportInstallation(w *strings.Builder, s installationStatus, completions []completionStatus) {
	fmt.Fprintf(w, "Installation\n  Executable: %q\n  CLI version: %s\n", s.Executable, s.Build.Version)
	if s.ResolvedExecutable != "" && s.ResolvedExecutable != s.Executable {
		fmt.Fprintf(w, "  Resolved executable: %q\n", s.ResolvedExecutable)
	}
	if s.Build.ClientCoreVersion != "" {
		fmt.Fprintf(w, "  Client Core version: %s\n", s.Build.ClientCoreVersion)
	}
	if s.PATHExecutable == "" {
		fmt.Fprintln(w, "  No life-ustc found in PATH.")
	}
	if s.PathConflict {
		checkPath := "type -a life-ustc"
		if runtime.GOOS == "windows" {
			checkPath = "Get-Command life-ustc -All"
		}
		fmt.Fprintf(w, "  PATH contains multiple installations or selects a different executable. Review the paths below and run %s in your shell.\n", checkPath)
	}
	for _, entry := range s.Copies {
		fmt.Fprintf(w, "  PATH: %q", entry.Path)
		if entry.Build != nil && entry.Build.Version != "" {
			fmt.Fprintf(w, " (%s)", entry.Build.Version)
		}
		fmt.Fprintln(w)
		for _, path := range entry.Alternatives {
			fmt.Fprintf(w, "    Same file: %q\n", path)
		}
	}
	fmt.Fprintln(w, "\nShell completion files")
	for _, entry := range completions {
		fmt.Fprintf(w, "  %s: %s", entry.Shell, statusLabel(entry.State))
		if entry.Script != "" {
			fmt.Fprintf(w, " %q", entry.Script)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w)
}
