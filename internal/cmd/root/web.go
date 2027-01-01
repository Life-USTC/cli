package root

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/config"
	"github.com/spf13/cobra"
)

type webPageFunc func(*url.URL, *cobra.Command, []string) error

func registerWeb(root *cobra.Command) {
	registerWebWithOpener(root, launchWebBrowser)
}

func registerWebWithOpener(root *cobra.Command, open func(context.Context, string) error) {
	// Match the server's page routes, including the dynamic workspace tabs and
	// the canonical URLs from its navigation helpers. Data-only commands have
	// no browser flag.
	pages := []struct {
		command string
		target  webPageFunc
	}{
		{"catalog bus", webBus},
		{"catalog bus timetable", webBus},
		{"catalog bus next", webBus},
		{"catalog bus campuses", webPage("/catalog/bus")},
		{"catalog course", webPage("/catalog/courses")},
		{"catalog course list", webPage("/catalog/courses")},
		{"catalog course get", webDetail("/catalog/courses/", "", true)},
		{"catalog section", webPage("/catalog/sections")},
		{"catalog section list", webPage("/catalog/sections")},
		{"catalog section get", webDetail("/catalog/sections/", "", true)},
		{"catalog section schedules", webDetail("/catalog/sections/", "/schedule", true)},
		{"catalog teacher", webPage("/catalog/teachers")},
		{"catalog teacher list", webPage("/catalog/teachers")},
		{"catalog teacher get", webDetail("/catalog/teachers/", "", true)},
		{"catalog link", webPage("/catalog/links")},
		{"catalog publication", webPage("/news")},
		{"catalog publication list", webPage("/news")},
		{"catalog publication get", webDetail("/news/", "", false)},
		{"catalog room map", webRoom},
		{"catalog weather", webPage("/catalog/weather")},
		{"catalog young-event", webPage("/catalog/young-events")},
		{"catalog young-event list", webPage("/catalog/young-events")},
		{"catalog young-event get", webDetail("/catalog/young-events/", "", false)},
		{"catalog young-organizer", webPage("/catalog/young-organizers")},
		{"catalog young-organizer list", webPage("/catalog/young-organizers")},
		{"catalog young-organizer get", webDetail("/catalog/young-organizers/", "", false)},
		{"workspace overview", webPage("/")},
		{"workspace calendar events", webPage("/workspace/calendar")},
		{"workspace schedule", webPage("/workspace/calendar")},
		{"workspace exam", webPage("/workspace/exams")},
		{"workspace todo", webPage("/workspace/todos")},
		{"workspace todo list", webPage("/workspace/todos")},
		{"workspace todo get", webTodo},
		{"workspace homework", webPage("/workspace/homeworks")},
		{"workspace homework list", webPage("/workspace/homeworks")},
		{"workspace saved-item list", webPage("/search?list=saved")},
		{"workspace subscription", webPage("/catalog/sections?list=saved")},
		{"workspace subscription list", webPage("/catalog/sections?list=saved")},
		{"workspace young-event-subscription list", webPage("/catalog/young-events?list=saved")},
		{"workspace young-organizer-subscription list", webPage("/catalog/young-organizers?list=saved")},
		{"workspace young-notification list", webPage("/workspace/notifications")},
		{"workspace bus-preferences get", webPage("/catalog/bus")},
		{"workspace link-pin list", webPage("/catalog/links?list=pinned")},
		{"workspace upload", webPage("/workspace/uploads")},
		{"workspace upload list", webPage("/workspace/uploads")},
		{"account profile", webPage("/account/settings/profile")},
		{"community user get", webDetail("/community/users/", "", false)},
		{"community comment get", webDetail("/community/comments/", "", false)},
		{"community comment replies", webDetail("/community/comments/", "", false)},
	}
	for _, page := range pages {
		cmd := findCommand(root, strings.Fields(page.command)...)
		if cmd != nil && cmd.RunE != nil {
			addWebFlag(cmd, page.target, open)
		}
	}
}

func addWebFlag(cmd *cobra.Command, page webPageFunc, open func(context.Context, string) error) {
	run := cmd.RunE
	var web bool
	cmd.Flags().BoolVar(&web, "web", false, "Open the corresponding page in a browser (some CLI filters do not apply)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if !web {
			return run(cmd, args)
		}
		if flag := webFlagConflict(cmd); flag != "" {
			return fmt.Errorf("--web cannot be used with --%s", flag)
		}
		target, err := webOrigin(cmd)
		if err != nil {
			return err
		}
		if err := page(target, cmd, args); err != nil {
			return err
		}
		return open(cmd.Context(), target.String())
	}
}

func webFlagConflict(cmd *cobra.Command) string {
	flags := cmd.Flags()
	for _, name := range []string{"fields", "jq", "template"} {
		if flags.Changed(name) {
			return name
		}
	}
	if f := flags.Lookup("json"); f != nil && f.Changed {
		on, err := strconv.ParseBool(f.Value.String())
		if err != nil || on {
			return "json"
		}
	}
	if format, _ := flags.GetString("format"); format == "json" {
		return "format=json"
	}
	for _, name := range []string{"interactive", "no-input"} {
		if on, _ := flags.GetBool(name); on {
			return name
		}
	}
	return ""
}

func webOrigin(cmd *cobra.Command) (*url.URL, error) {
	flags := cmd.Root().PersistentFlags()
	server, _ := flags.GetString("server")
	if !flags.Changed("server") {
		var err error
		server, err = config.ResolveDefaultServer()
		if err != nil {
			return nil, errors.New("could not read the configured server for --web")
		}
	}
	const invalidOrigin = "--web requires an HTTP or HTTPS server origin without a path, credentials, query, or fragment"
	if err := config.ValidateServer(server); err != nil {
		return nil, errors.New(invalidOrigin)
	}
	target, err := url.Parse(server)
	if err != nil || target.Opaque != "" || target.RawPath != "" ||
		(target.Path != "" && target.Path != "/") || strings.Contains(server, "#") {
		return nil, errors.New(invalidOrigin)
	}
	return &url.URL{Scheme: target.Scheme, Host: target.Host}, nil
}

func webPage(pathAndQuery string) webPageFunc {
	path, query, _ := strings.Cut(pathAndQuery, "?")
	return func(target *url.URL, _ *cobra.Command, _ []string) error {
		target.Path, target.RawQuery = path, query
		return nil
	}
}

func webDetail(prefix, suffix string, numeric bool) webPageFunc {
	return func(target *url.URL, _ *cobra.Command, args []string) error {
		if len(args) != 1 {
			return errors.New("--web requires one record identifier")
		}
		id, err := webRecordID(args[0])
		if err != nil {
			return err
		}
		if numeric {
			parsed, err := cmdutil.ParseCatalogID("record ID", id)
			if err != nil {
				return err
			}
			id = strconv.FormatInt(parsed, 10)
		}
		target.Path = prefix + id + suffix
		return nil
	}
}

func webRecordID(value string) (string, error) {
	id := strings.TrimSpace(value)
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\") ||
		strings.ContainsFunc(id, unicode.IsControl) || cmdutil.UTF16Length(id) > 200 {
		return "", errors.New("invalid record identifier for --web")
	}
	return id, nil
}

func webTodo(target *url.URL, _ *cobra.Command, args []string) error {
	if len(args) != 1 {
		return errors.New("--web requires one todo identifier")
	}
	id, err := webRecordID(args[0])
	if err != nil {
		return err
	}
	target.Path = "/workspace/todos"
	// The web app reads the selection from the fragment and keeps it out of
	// navigation requests. Preserve URLSearchParams-compatible encoding.
	target.RawFragment = url.Values{"todo": {id}}.Encode()
	target.Fragment, _ = url.PathUnescape(target.RawFragment)
	return nil
}

func webRoom(target *url.URL, _ *cobra.Command, args []string) error {
	if len(args) != 1 {
		return errors.New("--web requires one room code")
	}
	code, err := webRecordID(args[0])
	if err != nil {
		return err
	}
	target.Path = "/campus/map"
	target.RawQuery = url.Values{"room": {code}}.Encode()
	return nil
}

func webBus(target *url.URL, cmd *cobra.Command, _ []string) error {
	flags := cmd.Flags()
	query := url.Values{}
	for _, stop := range []string{"from", "to"} {
		if flags.Changed(stop) {
			id, err := flags.GetInt(stop)
			if err != nil || id <= 0 {
				return fmt.Errorf("--%s must be a positive campus ID", stop)
			}
			query.Set(stop, strconv.Itoa(id))
		}
	}
	if from := query.Get("from"); from != "" && from == query.Get("to") {
		return errors.New("--from and --to must be different campuses")
	}
	if flags.Changed("date") {
		date, _ := flags.GetString("date")
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			return errors.New("--date must use YYYY-MM-DD")
		}
		query.Set("date", date)
	}
	target.Path, target.RawQuery = "/catalog/bus", query.Encode()
	return nil
}

func launchWebBrowser(ctx context.Context, target string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.CommandContext(ctx, "open", target)
	case "linux", "freebsd", "openbsd", "netbsd", "dragonfly":
		command = exec.CommandContext(ctx, "xdg-open", target)
	case "windows":
		command = exec.CommandContext(ctx, "rundll32.exe", "url.dll,FileProtocolHandler", target)
	default:
		return errors.New("--web does not support this operating system")
	}
	if err := command.Start(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("could not start the browser launcher for --web")
	}
	wait := make(chan error, 1)
	go func() { wait <- command.Wait() }()
	// Some launchers stay attached to the browser. Check for an immediate
	// failure without keeping the CLI open for the browser's lifetime.
	timer := time.NewTimer(750 * time.Millisecond)
	defer timer.Stop()
	select {
	case err := <-wait:
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("browser launcher could not open the page")
		}
	case <-timer.C:
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}
