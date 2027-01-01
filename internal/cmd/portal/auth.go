package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Life-USTC/CLI/internal/output"
	login "github.com/Life-USTC/client-core/passport/portal"
	"github.com/spf13/cobra"
	"golang.org/x/net/publicsuffix"
)

type authSession struct {
	store     credentialStore
	transport http.RoundTripper
}

type credentialStore interface {
	Load(context.Context) ([]byte, error)
	Save(context.Context, []byte) error
	Delete(context.Context) error
}

// Keep the token and its selected identity in one replaceable record.
// Service sessions are created by the Go client on demand and never saved.
type portalGrant struct {
	Token    string `json:"token"`
	Identity string `json:"identity"`
}

type localStatus struct {
	Saved    bool   `json:"saved"`
	Identity string `json:"identity,omitempty"`
}

const maxGrant = 64 << 10

var (
	errGrant          = errors.New("expected an issued portal token and optional undergraduate or graduate identity")
	errIdentityChoice = errors.New("current academic identity could not be determined. Set USTC_IDENTITY or the JSON identity field to undergraduate or graduate")
	errIdentityToken  = errors.New("whoami needs a saved portal login or USTC_PORTAL_TOKEN")
	errStorage        = errors.New("could not access protected local portal credentials. " + storageHint)
	errCapacity       = errors.New("portal credentials exceed the system credential store's size limit")
	errSavedGrant     = errors.New("invalid local portal credentials. Run life-ustc portal auth login or life-ustc portal auth logout")
)

// Backend diagnostics may contain the secret, a username, or a local path.
func storageError(err error) error {
	for _, kind := range []error{context.Canceled, context.DeadlineExceeded, errCapacity} {
		if errors.Is(err, kind) {
			return kind
		}
	}
	return errStorage
}

func validGrantToken(token string) bool {
	return token != "" && len(token) <= 16384 && utf8.ValidString(token) &&
		strings.TrimSpace(token) == token && !strings.ContainsAny(token, "\x00\r\n")
}

func (g portalGrant) validInput() bool {
	_, err := login.Category(g.Identity)
	return (g.Identity == "" || err == nil) && validGrantToken(g.Token)
}

func decodeGrant(data []byte) (portalGrant, error) {
	var g portalGrant
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if len(data) > maxGrant || !utf8.Valid(data) || dec.Decode(&g) != nil || dec.Decode(new(any)) != io.EOF || !g.validInput() {
		return portalGrant{}, errGrant
	}
	return g, nil
}

func (s authSession) savedGrant(ctx context.Context) (portalGrant, error) {
	data, err := s.store.Load(ctx)
	if errors.Is(err, os.ErrNotExist) {
		return portalGrant{}, nil
	}
	if err != nil {
		return portalGrant{}, storageError(err)
	}
	g, err := decodeGrant(data)
	if err != nil || g.Identity == "" {
		return portalGrant{}, errSavedGrant
	}
	return g, nil
}

func readGrant(in io.Reader) (portalGrant, error) {
	if f, ok := in.(*os.File); ok {
		info, err := f.Stat()
		if err != nil {
			return portalGrant{}, errors.New("login --stdin requires a private pipe or a private file")
		}
		if info.Mode().IsRegular() && runtime.GOOS == "windows" {
			return portalGrant{}, errors.New("login --stdin cannot verify private file access on Windows. Use a private pipe or USTC_PORTAL_TOKEN")
		}
		if info.Mode()&os.ModeNamedPipe == 0 && (!info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0) {
			return portalGrant{}, errors.New("login --stdin requires a private pipe or a private file")
		}
	}
	data, err := io.ReadAll(io.LimitReader(in, maxGrant+1))
	if err != nil {
		return portalGrant{}, errGrant
	}
	return decodeGrant(data)
}

func (s authSession) whoami(ctx context.Context) (login.IdentityInfo, error) {
	token := os.Getenv("USTC_PORTAL_TOKEN")
	if token == "" {
		// Match query account selection when an explicit session is set.
		if os.Getenv("USTC_PORTAL_SESSION_FILE") != "" || os.Getenv("USTC_IDENTITY") != "" {
			return login.IdentityInfo{}, errIdentityToken
		}
		grant, err := s.savedGrant(ctx)
		if err != nil {
			return login.IdentityInfo{}, err
		}
		token = grant.Token
	}
	if token == "" {
		return login.IdentityInfo{}, errIdentityToken
	}
	if !validGrantToken(token) {
		return login.IdentityInfo{}, errGrant
	}
	return login.InspectIdentity(ctx, s.transport, token)
}

func newAuthCmd() *cobra.Command {
	return (authSession{store: systemStore{}}).newCommand()
}

func (s authSession) newCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth <command>",
		Short: "Manage the local campus portal login",
	}
	cmd.AddCommand(
		s.newLoginCmd(),
		&cobra.Command{
			Use:         "status",
			Short:       "Show the saved campus portal login",
			Annotations: authOutputFields("saved,identity"),
			Args:        cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				grant, err := s.savedGrant(cmd.Context())
				if err != nil {
					return err
				}
				return writeAuthStatus(cmd.OutOrStdout(), grant)
			},
		},
		&cobra.Command{
			Use:         "whoami",
			Short:       "Check the current and available academic identities",
			Annotations: authOutputFields("current,available"),
			Args:        cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				info, err := s.whoami(cmd.Context())
				if err != nil {
					return err
				}
				if output.IsJSON() {
					return output.JSONTo(cmd.OutOrStdout(), info)
				}
				current, available := info.Current, strings.Join(info.Available, ", ")
				if current == "" {
					current = "unknown"
				}
				if available == "" {
					available = "none"
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "Current academic identity: %s\nAvailable academic identities: %s\n", current, available)
				return err
			},
		},
		&cobra.Command{
			Use:         "logout",
			Short:       "Remove the saved campus portal login from this machine",
			Annotations: authOutputFields("saved,identity"),
			Args:        cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				if err := s.store.Delete(cmd.Context()); err != nil {
					return storageError(err)
				}
				return writeAuthStatus(cmd.OutOrStdout(), portalGrant{})
			},
		},
	)
	return cmd
}

func authOutputFields(fields string) map[string]string {
	return map[string]string{"json-fields-argument": "true", "jsonFields": fields}
}

func (s authSession) newLoginCmd() *cobra.Command {
	var fromStdin bool
	example := "  life-ustc portal auth login"
	if runtime.GOOS != "windows" {
		example += "\n  life-ustc portal auth login --stdin < private-grant.json"
	}
	cmd := &cobra.Command{
		Use:         "login",
		Short:       "Verify and save an issued campus portal token",
		Long:        "Save an issued token using USTC_PORTAL_TOKEN and optional USTC_IDENTITY, or pass JSON on a private pipe through --stdin. If identity is omitted, the current academic identity is used.",
		Example:     example,
		Annotations: authOutputFields("saved,identity"),
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			grant := portalGrant{Token: os.Getenv("USTC_PORTAL_TOKEN"), Identity: os.Getenv("USTC_IDENTITY")}
			if fromStdin {
				var err error
				grant, err = readGrant(cmd.InOrStdin())
				if err != nil {
					return err
				}
			}
			if err := s.saveVerified(cmd.Context(), &grant); err != nil {
				return err
			}
			return writeAuthStatus(cmd.OutOrStdout(), grant)
		},
	}
	cmd.Flags().BoolVar(&fromStdin, "stdin", false, "Read JSON with token and optional identity from a private pipe")
	return cmd
}

func writeAuthStatus(w io.Writer, grant portalGrant) error {
	if output.IsJSON() {
		return output.JSONTo(w, localStatus{Saved: grant.Token != "", Identity: grant.Identity})
	}
	if grant.Token == "" {
		_, err := fmt.Fprintln(w, "No campus portal login saved.")
		return err
	}
	_, err := fmt.Fprintf(w, "Saved campus portal login (%s).\n", grant.Identity)
	return err
}

func (s authSession) saveVerified(ctx context.Context, g *portalGrant) error {
	if !g.validInput() {
		return errGrant
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if g.Identity == "" {
		info, err := login.InspectIdentity(ctx, s.transport, g.Token)
		if err != nil {
			return err
		}
		if info.Current == "" {
			return errIdentityChoice
		}
		g.Identity = info.Current
	} else if err := s.verifyExplicitIdentity(ctx, *g); err != nil {
		return err
	}
	data, err := json.Marshal(g)
	if err != nil || len(data) > maxGrant {
		return errGrant
	}
	if err := s.store.Save(ctx, data); err != nil {
		return storageError(err)
	}
	return nil
}

func (s authSession) verifyExplicitIdentity(ctx context.Context, g portalGrant) error {
	// Authenticate in a fresh jar before replacing a previous grant. Nothing
	// from this verification session needs to survive the process.
	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return err
	}
	hc := &http.Client{Jar: jar, Transport: s.transport}
	return login.Authenticate(ctx, hc, g.Token, g.Identity)
}
