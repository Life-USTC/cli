package root

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/Life-USTC/CLI/internal/config"
)

var errSensitiveAliasArgument = errors.New("alias commands cannot store credentials, authentication URLs or HTTP headers")

func validateAliasArguments(args []string) error {
	for i, arg := range args {
		if strings.ContainsFunc(arg, unicode.IsControl) {
			return errors.New("alias arguments cannot contain control characters")
		}
		flag, value, assigned := strings.Cut(arg, "=")
		if strings.HasPrefix(flag, "--") && sensitiveAliasName(strings.TrimPrefix(flag, "--")) || strings.HasPrefix(arg, "-H") {
			return errSensitiveAliasArgument
		}
		if assigned && (sensitiveAliasName(flag) ||
			(strings.HasPrefix(flag, "-f") || strings.HasPrefix(flag, "-F")) && sensitiveAliasName(flag[2:])) {
			return errSensitiveAliasArgument
		}
		if flag == "--field" || flag == "--raw-field" || flag == "-f" || flag == "-F" {
			if !assigned && i+1 < len(args) {
				value = args[i+1]
			}
			if key, _, ok := strings.Cut(value, "="); ok && sensitiveAliasName(key) {
				return errSensitiveAliasArgument
			}
		}
		if flag == "--server" {
			if !assigned && i+1 < len(args) {
				value = args[i+1]
			}
			if err := config.ValidateServer(value); err != nil {
				return errSensitiveAliasArgument
			}
		}
		if hasSensitiveAliasURL(arg) || assigned && hasSensitiveAliasURL(value) {
			return errSensitiveAliasArgument
		}
	}
	return nil
}

var normalizeAliasKey = strings.NewReplacer("-", "", "_", "")

func sensitiveAliasName(name string) bool {
	switch normalizeAliasKey.Replace(strings.ToLower(name)) {
	case "username", "password", "passwd", "totp", "otp", "secret", "clientsecret", "credential", "credentials",
		"header", "authorization", "cookie", "token", "accesstoken", "refreshtoken", "portaltoken",
		"idtoken", "devicetoken", "devicesecret", "ticket", "apikey", "sessiontoken", "sessionid":
		return true
	default:
		return false
	}
}

func hasSensitiveAliasURL(arg string) bool {
	if !strings.ContainsAny(arg, "?#") && !strings.Contains(arg, "://") {
		return false
	}
	parsed, err := url.Parse(arg)
	if err != nil {
		return false
	}
	if parsed.User != nil {
		return true
	}
	fragment, _ := url.ParseQuery(parsed.Fragment)
	return hasSensitiveAliasURLKeys(parsed.Query()) || hasSensitiveAliasURLKeys(fragment)
}

func hasSensitiveAliasURLKeys(fields url.Values) bool {
	for name := range fields {
		if sensitiveAliasName(name) {
			return true
		}
		switch strings.ToLower(name) {
		case "code", "state", "device_code", "user_code":
			return true
		}
	}
	return false
}

// Resolve against the built-in command tree. No alias is ever a target root
// and shell syntax receives no special processing.
func aliasTarget(root *cobra.Command, args []string) (*cobra.Command, error) {
	if len(args) == 0 || findCommand(root, args[0]) == nil || args[0] == "alias" {
		return nil, errors.New("alias target must be a built-in Life@USTC command")
	}
	if err := validateAliasArguments(args); err != nil {
		return nil, err
	}
	target, _, err := root.Find(args)
	if err != nil || target == root {
		return nil, errors.New("alias target must be a built-in Life@USTC command")
	}
	for cmd := target; cmd != root; cmd = cmd.Parent() {
		if cmd.Hidden {
			return nil, errors.New("alias target must be a visible Life@USTC command")
		}
	}
	if err := validateAliasHeaders(target, args); err != nil {
		return nil, err
	}
	// A saved option without a value can consume the user's next flag.
	// In particular, a dangling --title would turn --help into a write.
	flags := aliasFlags(target)
	if err := flags.ParseAll(args, func(*pflag.Flag, string) error { return nil }); err != nil || flags.ArgsLenAtDash() >= 0 {
		return nil, errors.New("save complete options in an alias and omit the -- terminator")
	}
	return target, nil
}

// A short flag with an argument can be part of a bundle, as in -iH header.
// Reject such header flags without mirroring the target's flag declarations.
func validateAliasHeaders(target *cobra.Command, args []string) error {
	flags := target.Flags()
	header := flags.ShorthandLookup("H")
	if header == nil || header.Name != "header" {
		return nil
	}
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "--") {
			continue
		}
		for i := 1; i < len(arg); i++ {
			flag := flags.ShorthandLookup(arg[i : i+1])
			if flag == header {
				return errSensitiveAliasArgument
			}
			if flag == nil || flag.NoOptDefVal == "" || i+1 < len(arg) && arg[i+1] == '=' {
				break
			}
		}
	}
	return nil
}

// Keep flags that came before the command intact. A flag value can have the
// same spelling as a command name.
func firstCommandIndex(flags *pflag.FlagSet, args []string) int {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" || arg == "-" {
			return -1
		}
		if !strings.HasPrefix(arg, "-") {
			return i
		}
		if arg == "--help" || arg == "--version" || arg == "-h" || arg == "-v" {
			continue
		}
		if long, ok := strings.CutPrefix(arg, "--"); ok {
			name, _, assigned := strings.Cut(long, "=")
			flag := flags.Lookup(name)
			if flag == nil {
				if (name == "help" || name == "version") && assigned {
					continue
				}
				return -1
			}
			if !assigned && flag.NoOptDefVal == "" {
				i++
			}
			continue
		}
		for offset := 1; offset < len(arg); offset++ {
			short := arg[offset : offset+1]
			flag := flags.ShorthandLookup(short)
			if flag == nil && short != "h" && short != "v" {
				return -1
			}
			if flag != nil && flag.NoOptDefVal == "" {
				if offset+1 == len(arg) {
					i++
				}
				break
			}
			if offset+1 < len(arg) && arg[offset+1] == '=' {
				break
			}
		}
	}
	return -1
}

func aliasFlags(target *cobra.Command) *pflag.FlagSet {
	target.InitDefaultHelpFlag()
	target.InitDefaultVersionFlag()
	flags := pflag.NewFlagSet("alias", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.AddFlagSet(target.Flags())
	flags.AddFlagSet(target.InheritedFlags())
	return flags
}

// A flag given before the alias must never be overridden silently by a
// saved argument, especially for server selection and --help.
func conflictingAliasFlag(target *cobra.Command, prefix, saved []string) string {
	flags := aliasFlags(target)
	provided := make(map[string]bool)
	_ = flags.ParseAll(prefix, func(flag *pflag.Flag, _ string) error {
		provided[flag.Name] = true
		return nil
	})
	var conflict string
	_ = flags.ParseAll(saved, func(flag *pflag.Flag, _ string) error {
		if conflict == "" && provided[flag.Name] {
			conflict = flag.Name
		}
		return nil
	})
	return conflict
}

func expandAlias(root *cobra.Command, args []string) ([]string, error) {
	if len(args) == 0 {
		return args, nil
	}
	// Cobra passes the word being completed last. Leave a partial or exact
	// alias in that position for the root completer to suggest.
	start, end := 0, len(args)
	if args[0] == cobra.ShellCompRequestCmd || args[0] == cobra.ShellCompNoDescRequestCmd {
		start++
		end--
	}
	if start >= end {
		return args, nil
	}
	flags := root.PersistentFlags()
	index := firstCommandIndex(flags, args[start:end])
	if index < 0 {
		return args, nil
	}
	index += start
	help := args[index] == "help"
	if help {
		next := firstCommandIndex(flags, args[index+1:end])
		if next < 0 {
			return args, nil
		}
		index += next + 1
	}
	name := args[index]
	if !config.ValidAliasName(name) || findCommand(root, name) != nil {
		return args, nil
	}
	alias, err := config.LoadAlias(name)
	if err != nil {
		return nil, fmt.Errorf("read alias %s: %w", name, err)
	}
	if alias == nil {
		return args, nil
	}
	target, err := aliasTarget(root, alias)
	if err != nil {
		return nil, fmt.Errorf("invalid alias %s: %w", name, err)
	}
	if help {
		alias = strings.Fields(strings.TrimPrefix(target.CommandPath(), root.CommandPath()+" "))
	} else if index > start {
		// Appended arguments may select a child command with different
		// short flags. Resolve it before reading the saved settings.
		if invoked, _, err := root.Find(slices.Concat(alias, args[index+1:end])); err == nil {
			target = invoked
		}
		if conflict := conflictingAliasFlag(target, args[start:index], alias); conflict != "" {
			return nil, fmt.Errorf("alias %s already includes --%s. Put the option after the alias name to override it", name, conflict)
		}
	}
	return slices.Concat(args[:index], alias, args[index+1:]), nil
}
