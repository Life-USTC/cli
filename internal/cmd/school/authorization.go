package school

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/portal"
	"github.com/Life-USTC/CLI/internal/config"
	ustcschool "github.com/Life-USTC/CLI/internal/school"
)

const (
	authAuto     = "auto"
	authPassport = "passport"
	authPortal   = "portal"
)

type authFlags struct {
	method             string
	username           string
	password           string
	totp               string
	undergraduate      bool
	graduate           bool
	preferPassportFile bool
}

type schoolAuthorization struct {
	program     ustcschool.Program
	credentials ustcschool.Credentials
}

type portalGrantLoader func(context.Context, string) (ustcschool.Credentials, error)

func addAuthFlags(cmd *cobra.Command, auth *authFlags) {
	cmd.Flags().StringVar(&auth.method, "auth", authAuto, "School login source: auto, portal, or passport")
	_ = cmd.RegisterFlagCompletionFunc("auth", func(_ *cobra.Command, _ []string, prefix string) ([]string, cobra.ShellCompDirective) {
		var candidates []string
		for _, method := range []string{authAuto, authPortal, authPassport} {
			if strings.HasPrefix(method, prefix) {
				candidates = append(candidates, method)
			}
		}
		return candidates, cobra.ShellCompDirectiveNoFileComp
	})
	cmd.Flags().StringVar(&auth.username, "username", "", "USTC Passport username (env: PASSPORT_UNDERGRADUATE_USERNAME or PASSPORT_GRADUATE_USERNAME)")
	cmd.Flags().StringVar(&auth.password, "password", "", "USTC Passport password (env: PASSPORT_PASSWORD)")
	cmd.Flags().StringVar(&auth.totp, "totp", "", "Optional TOTP source for school challenges (env: PASSPORT_TOTP); Chrome or Chromium is used when required (optional executable: LIFE_USTC_CHROME)")
	cmd.Flags().BoolVar(&auth.undergraduate, "undergraduate", false, "Select the undergraduate program")
	cmd.Flags().BoolVar(&auth.graduate, "graduate", false, "Select the graduate program")
}

func resolveSchoolAuthorization(ctx context.Context, auth authFlags, allPrograms, singleProgram bool, loadPortal portalGrantLoader) ([]schoolAuthorization, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	method, err := schoolAuthMethod(auth)
	if err != nil {
		return nil, err
	}
	programs, err := selectSchoolPrograms(auth, allPrograms)
	if err != nil {
		return nil, err
	}
	if singleProgram && len(programs) > 1 {
		return nil, errSingleProgram
	}
	if method == authPassport {
		return resolvePassportAuthorization(auth, programs, singleProgram)
	}
	if len(programs) > 1 {
		if method == authAuto {
			return resolvePassportAuthorization(auth, programs, singleProgram)
		}
		return nil, errors.New("portal authorization selects one school program. Select --undergraduate or --graduate, or use --auth passport for multiple programs")
	}
	var identity string
	if len(programs) == 1 {
		identity = string(programs[0])
	}
	grant, err := loadPortal(ctx, identity)
	if method == authAuto && errors.Is(err, portal.ErrNoSchoolPortalGrant) {
		return resolvePassportAuthorization(auth, programs, singleProgram)
	}
	if err != nil {
		return nil, err
	}
	if method == authAuto && ustcschool.HasPassportFile() {
		return nil, errors.New("both a campus portal login and a Passport .env are configured. Choose --auth portal or --auth passport")
	}
	return []schoolAuthorization{{program: ustcschool.Program(grant.Identity), credentials: grant}}, nil
}

func schoolAuthMethod(auth authFlags) (string, error) {
	passportFlags := auth.username != "" || auth.password != "" || auth.totp != ""
	switch auth.method {
	case authPortal:
		if passportFlags {
			return "", errors.New("--auth portal cannot be combined with --username, --password or --totp")
		}
		return authPortal, nil
	case authPassport:
		return authPassport, nil
	case "", authAuto:
		if passportFlags {
			return authPassport, nil
		}
		passportEnv := ustcschool.HasPassportEnvironment()
		portalEnv := os.Getenv("USTC_PORTAL_TOKEN") != "" || os.Getenv("USTC_IDENTITY") != "" ||
			os.Getenv("USTC_PORTAL_SESSION_FILE") != ""
		legacyFile := auth.preferPassportFile && ustcschool.HasPassportFile()
		switch {
		case portalEnv && (passportEnv || legacyFile):
			return "", errors.New("portal and Passport settings are both present. Choose --auth portal or --auth passport")
		case portalEnv:
			return authPortal, nil
		case passportEnv || legacyFile:
			return authPassport, nil
		default:
			return authAuto, nil
		}
	default:
		return "", errors.New("--auth must be auto, portal or passport")
	}
}

var errSingleProgram = errors.New("this command reads one school program at a time. Use --undergraduate or --graduate")

func resolvePassportAuthorization(auth authFlags, programs []ustcschool.Program, singleProgram bool) ([]schoolAuthorization, error) {
	if len(programs) == 0 {
		programs = ustcschool.DetectCredentialPrograms()
		if len(programs) == 0 {
			programs = []ustcschool.Program{ustcschool.ProgramUndergraduate}
		}
	}
	if singleProgram && len(programs) != 1 {
		return nil, errSingleProgram
	}
	result := make([]schoolAuthorization, 0, len(programs))
	for _, program := range programs {
		creds, err := ustcschool.ResolveCredentialsForProgram(program, auth.username, auth.password, auth.totp)
		if err != nil {
			return nil, fmt.Errorf("%w. To use a campus portal login, run life-ustc portal auth login and use --auth portal", err)
		}
		result = append(result, schoolAuthorization{program: program, credentials: creds})
	}
	return result, nil
}

func selectSchoolPrograms(auth authFlags, allPrograms bool) ([]ustcschool.Program, error) {
	switch {
	case allPrograms || (auth.undergraduate && auth.graduate):
		return []ustcschool.Program{ustcschool.ProgramUndergraduate, ustcschool.ProgramGraduate}, nil
	case auth.undergraduate:
		return []ustcschool.Program{ustcschool.ProgramUndergraduate}, nil
	case auth.graduate:
		return []ustcschool.Program{ustcschool.ProgramGraduate}, nil
	default:
		return configuredSchoolPrograms()
	}
}

func configuredSchoolPrograms() ([]ustcschool.Program, error) {
	values := config.GetSchoolPrograms()
	programs := make([]ustcschool.Program, 0, len(values))
	seen := map[ustcschool.Program]bool{}
	for _, value := range values {
		var program ustcschool.Program
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "", "none":
			continue
		case "undergrad", "undergraduate":
			program = ustcschool.ProgramUndergraduate
		case "grad", "graduate":
			program = ustcschool.ProgramGraduate
		default:
			return nil, fmt.Errorf("invalid configured school program %q. Run life-ustc config set-school-programs undergraduate,graduate", value)
		}
		if !seen[program] {
			programs = append(programs, program)
			seen[program] = true
		}
	}
	return programs, nil
}
