// Package cli adapts command flags and streams to reusable core operations.
package cli

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/conductor-oss/conductor-cli/internal/foundry/auth"
	"github.com/conductor-oss/conductor-cli/internal/foundry/buildinfo"
	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/logging"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"
)

type Streams struct {
	In                    io.Reader
	Out, Err              io.Writer
	InTTY, OutTTY, ErrTTY bool
	Width, ErrWidth       int
	ErrWidthNow           func() int
}

func StandardStreams() Streams {
	width, _, _ := term.GetSize(int(os.Stdout.Fd()))
	errWidthNow := func() int { current, _, _ := term.GetSize(int(os.Stderr.Fd())); return current }
	return Streams{In: os.Stdin, Out: os.Stdout, Err: os.Stderr, InTTY: term.IsTerminal(int(os.Stdin.Fd())), OutTTY: term.IsTerminal(int(os.Stdout.Fd())), ErrTTY: term.IsTerminal(int(os.Stderr.Fd())), Width: width, ErrWidth: errWidthNow(), ErrWidthNow: errWidthNow}
}
func Environment() map[string]string {
	env := map[string]string{}
	for _, entry := range os.Environ() {
		k, v, _ := strings.Cut(entry, "=")
		env[k] = v
	}
	return env
}

type app struct {
	dirs            config.Directories
	streams         Streams
	env             map[string]string
	output          render.Options
	foundryURL      string
	keyID           string
	target          string
	workspaceID     string
	timeouts        foundry.Timeouts
	openBrowser     func(context.Context, string) error
	retry           int
	pageSize        int
	directory       string
	yes, quiet      bool
	ascii           bool
	noProgress      bool
	progressSetting string
	verbose         bool
	logLevel        slog.Level
	displayResolved bool
	mode            render.Mode
	progress        *progress
	service         *core.Service
	code            int
}

func Run(ctx context.Context, args []string, streams Streams, env map[string]string) int {
	return run(ctx, args, streams, env, config.DefaultDirectories())
}

func run(ctx context.Context, args []string, streams Streams, env map[string]string, dirs config.Directories) int {
	a := &app{dirs: dirs, streams: streams, env: env, timeouts: foundry.DefaultTimeouts(), retry: foundry.DefaultRetry, logLevel: logging.LevelOff}
	root := a.command()
	root.SetArgs(logsArguments(root, args))
	root.SetIn(streams.In)
	root.SetOut(streams.Out)
	root.SetErr(streams.Err)
	executed, err := root.ExecuteContextC(ctx)
	if a.progress != nil {
		a.progress.finish()
	}
	if errors.Is(err, syscall.EPIPE) {
		return 0
	}
	if err != nil {
		if !isOperational(err) {
			usage := fault.New(2, err.Error())
			commandPath := "deployments"
			if executed != nil {
				commandPath = executed.CommandPath()
			}
			usage.Hint = "Run " + commandPath + " --help for usage."
			err = usage
		}
		if executed == nil {
			executed = root
		}
		a.resolveErrorDisplay(executed, args)
		_ = render.Error(streams.Err, err, a.mode)
		return fault.From(err).Exit
	}
	return a.code
}

func isOperational(err error) bool {
	var f *fault.Error
	return errors.As(err, &f) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
func (a *app) command() *cobra.Command {
	if a.timeouts == (foundry.Timeouts{}) {
		a.timeouts = foundry.DefaultTimeouts()
	}
	if a.retry == 0 {
		a.retry = foundry.DefaultRetry
	}
	root := &cobra.Command{Use: "deployments", Short: "Manage Foundry sandboxes and artifacts", Long: "Manage Foundry sandboxes and artifacts.\n\nGetting started: run conductor deployments login --help for endpoint and credential setup.\nUse conductor deployments identity show to inspect the selected identity, then conductor deployments list.\nInspect one sandbox with conductor deployments status --name NAME.\nFor artifact requirements, run conductor deployments create --help.", SilenceErrors: true, SilenceUsage: true}
	var version bool
	root.Flags().BoolVar(&version, "version", false, "Show version")
	root.CompletionOptions.DisableDefaultCmd = true
	root.RunE = func(cmd *cobra.Command, _ []string) error {
		if version {
			if err := a.resolveLocalDisplay(cmd); err != nil {
				return err
			}
			return render.Result(a.streams.Out, buildinfo.Current(), a.mode)
		}
		return fault.New(2, "a command is required; use --help")
	}
	// Like git -C, change directory so every relative path resolves as the OS would from there.
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if cmd.Name() == cobra.ShellCompRequestCmd || cmd.Name() == cobra.ShellCompNoDescRequestCmd {
			return nil
		}
		if foundryCommand(cmd).PersistentFlags().Changed("page-size") && (a.pageSize < 1 || a.pageSize > 100) {
			return fault.New(2, "--page-size must be between 1 and 100")
		}
		if a.directory == "" {
			return nil
		}
		if err := os.Chdir(a.directory); err != nil {
			return fault.New(2, "--directory: "+err.Error())
		}
		return nil
	}
	f := root.PersistentFlags()
	f.BoolVar(&a.output.JSON, "json", false, "Output JSON")
	f.BoolVar(&a.output.CSV, "csv", false, "Output CSV")
	f.StringVarP(&a.output.Format, "format", "f", "", "Go template using JSON field names; prefix with table for headers")
	f.BoolVar(&a.ascii, "ascii", false, "Force ASCII output; --ascii=false allows Unicode (or FOUNDRY_ASCII)")
	f.StringVar(&a.output.Color, "color", "auto", "Color: auto, always, or never")
	f.StringVar(&a.output.Timezone, "timezone", "local", "Time zone for default text output: local or utc")
	f.BoolVar(&a.output.NoHeaders, "no-headers", false, "Omit collection headers")
	f.StringVar(&a.foundryURL, "foundry-url", "", "Foundry endpoint (or FOUNDRY_URL)")
	f.StringVar(&a.keyID, "key-id", "", "Saved session selector (or FOUNDRY_KEY_ID)")
	f.StringVarP(&a.target, "target", "t", "", "Workspace name or ID (create requires this or --workspace-id; filters list and name lookup)")
	f.StringVar(&a.workspaceID, "workspace-id", "", "Workspace ID for creation and artifact uploads (must match --target when both are supplied)")
	f.DurationVar(&a.timeouts.Request, "request-timeout", a.timeouts.Request, "Maximum duration of one HTTP request")
	f.DurationVar(&a.timeouts.Connect, "connect-timeout", a.timeouts.Connect, "Maximum time to establish a connection")
	f.DurationVar(&a.timeouts.UploadIdle, "upload-idle-timeout", a.timeouts.UploadIdle, "Maximum inactivity during a signed upload")
	f.IntVar(&a.retry, "retry", a.retry, "Retries after a failed read or signed upload; 0 disables")
	f.StringVarP(&a.directory, "directory", "C", "", "Run as if started in this directory")
	f.BoolVarP(&a.yes, "yes", "y", false, "Confirm deletion")
	f.BoolVarP(&a.quiet, "quiet", "q", false, "Suppress progress")
	f.BoolVar(&a.noProgress, "no-progress", false, "Suppress progress without suppressing results or errors")
	f.StringVar(&a.progressSetting, "progress", "auto", "Progress on stderr: auto, plain, tty, or never (or FOUNDRY_PROGRESS)")
	_ = root.RegisterFlagCompletionFunc("progress", cobra.FixedCompletions([]string{"auto", "plain", "tty", "never"}, cobra.ShellCompDirectiveNoFileComp))
	f.BoolVarP(&a.verbose, "verbose", "v", false, "Print debug logs")
	f.IntVar(&a.pageSize, "page-size", 0, "Foundry page size (1-100; omitted uses the server default)")
	// TODO: Add a terminal interface when TUI support is implemented.
	root.MarkFlagsMutuallyExclusive("json", "csv", "format")
	artifact := &cobra.Command{Use: "artifact", Short: "Upload project archives", Args: cobra.NoArgs}
	root.AddCommand(artifact, a.loginCommand(), a.ssoCommand(), a.logoutCommand(), a.identityCommand(), a.runsCommand(), a.workspaceCommand(), a.runtimeCommand(), a.configCommand())
	// TODO: Implement signupCommand and register it under foundry.
	// root.AddCommand(a.signupCommand())
	a.addOperations(root, artifact)
	configureCompletion(root)
	return root
}

func (a *app) addOperations(root, artifact *cobra.Command) {
	logs := a.logsCommand()
	root.AddCommand(logs)
	logs.MarkFlagsMutuallyExclusive("json", "csv", "format")
	for _, spec := range commands {
		parent := root
		if spec.name == "upload" {
			parent = artifact
		}
		parent.AddCommand(a.operationCommand(spec))
	}
}

// prepare resolves settings and credentials, then builds the Foundry service.
// The first token is obtained here so that authentication fails before any work.
func (a *app) prepare(cmd *cobra.Command) error {
	if err := a.resolveSettings(cmd); err != nil {
		return err
	}
	a.progress = a.newProgress()
	a.progress.event(core.Event{Step: "Prepare", Message: "Checking access"})
	ctx := cmd.Context()
	p, err := config.ResolveConnection(a.connectionOverrides(foundryCommand(cmd).PersistentFlags()), a.env)
	if err != nil {
		return err
	}
	session, err := auth.NewResolver(a.dirs, a.timeouts).Resolve(p.Auth)
	if err != nil {
		return err
	}
	if _, err = session.Token(ctx); err != nil {
		return fault.From(err)
	}
	logConnection(ctx, p, session.Identity())
	api, err := foundry.NewWithTokenSource(p.FoundryURL, session, a.timeouts, a.retry)
	if err != nil {
		return err
	}
	api.PageSize = a.pageSize
	a.service = &core.Service{API: api, Connection: p, Events: a.progress.event}
	return nil
}

// resolveSettings applies config files and the environment beneath explicit
// flags for display, timeout, retry, and logging options, then fixes the
// render mode. The command's context carries the resulting logger.
func (a *app) resolveSettings(cmd *cobra.Command) error {
	display, paths, err := a.loadDisplay()
	if err != nil {
		return fault.From(err)
	}
	flags := foundryCommand(cmd).PersistentFlags()
	if err = a.resolveDisplay(cmd, display); err != nil {
		return err
	}
	if err = a.resolveProgress(flags.Changed("progress")); err != nil {
		return err
	}
	if err = a.resolveTimeouts(flags); err != nil {
		return err
	}
	if err = a.resolveRetry(flags.Changed("retry")); err != nil {
		return err
	}
	if err = a.resolveLogging(cmd); err != nil {
		return err
	}
	logging.FromContext(cmd.Context()).Debug("configuration", "files", paths)
	if cmd.Flags().Lookup("archive") != nil && !cmd.Flags().Changed("archive") {
		logging.FromContext(cmd.Context()).Debug("--archive omitted; using app.zip")
	}
	return nil
}

// resolveLogging follows Conductor's -v debug switch.
func (a *app) resolveLogging(cmd *cobra.Command) error {
	level := logging.LevelOff
	if a.verbose {
		level = slog.LevelDebug
	}
	a.logLevel = level
	logger := logging.New(logWriter{a}, logging.Options{Level: level, Terminal: a.streams.ErrTTY, Color: a.mode.Err.Color})
	cmd.SetContext(logging.NewContext(cmd.Context(), logger))
	logger.Debug("deployments", "version", buildinfo.Current().Version, "go", runtime.Version(), "os", runtime.GOOS, "arch", runtime.GOARCH, "command", cmd.CommandPath())
	return nil
}

// logWriter writes log lines to stderr above any progress line.
type logWriter struct{ a *app }

func (w logWriter) Write(b []byte) (int, error) {
	if w.a.progress != nil {
		return w.a.progress.write(b)
	}
	return w.a.streams.Err.Write(b)
}

func logConnection(ctx context.Context, p config.Connection, id auth.Identity) {
	scope := p.Target
	if scope == "" {
		scope = "all"
	}
	attrs := []any{"foundry_url", p.FoundryURL, "workspace_scope", scope, "auth", id.Source, "status", id.Status}
	for _, kv := range [][2]string{{"workspace_id", p.WorkspaceID}, {"issuer", id.Issuer}, {"key_id", id.KeyID}, {"subject", id.Subject}} {
		if kv[1] != "" {
			attrs = append(attrs, kv[0], kv[1])
		}
	}
	logging.FromContext(ctx).InfoContext(ctx, "connection", attrs...)
	if id.File != "" {
		logging.FromContext(ctx).DebugContext(ctx, "session state", "session_file", id.File)
	}
}

func (a *app) resolveRetry(flagChanged bool) error {
	if raw, ok := a.env["FOUNDRY_RETRY"]; ok && !flagChanged {
		value, err := strconv.Atoi(raw)
		if err != nil {
			return fault.New(2, "FOUNDRY_RETRY must be an integer")
		}
		a.retry = value
	}
	if a.retry < 0 {
		return fault.New(2, "--retry must not be negative")
	}
	return nil
}

func (a *app) connectionOverrides(flags *pflag.FlagSet) config.Overrides {
	var overrides config.Overrides
	if flags.Changed("key-id") {
		overrides.KeyID = &a.keyID
	}
	if flags.Changed("foundry-url") {
		overrides.FoundryURL = &a.foundryURL
	}
	if flags.Changed("target") {
		overrides.Target = &a.target
	}
	if flags.Changed("workspace-id") {
		overrides.WorkspaceID = &a.workspaceID
	}
	return overrides
}

func firstSetting(env map[string]string, name, configured, fallback string) string {
	if value, ok := env[name]; ok {
		return value
	}
	if configured != "" {
		return configured
	}
	return fallback
}

func (a *app) validateOutput(_ bool) error {
	if err := render.ValidateFormat(a.output.Format); err != nil {
		return err
	}
	if !slices.Contains([]string{"auto", "always", "never"}, a.output.Color) {
		return fault.New(2, "--color must be auto, always, or never")
	}
	if !slices.Contains([]string{"local", "utc"}, a.output.Timezone) {
		return fault.New(2, "--timezone must be local or utc")
	}
	return nil
}

func (a *app) resolveASCII(flagChanged bool, configured *bool) error {
	a.output.ASCII = configured
	if flagChanged {
		a.output.ASCII = &a.ascii
		return nil
	}
	if raw := a.env["FOUNDRY_ASCII"]; raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return fault.New(2, "FOUNDRY_ASCII must be a boolean")
		}
		a.output.ASCII = &value
	}
	return nil
}
