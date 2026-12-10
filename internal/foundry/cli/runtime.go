package cli

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/spf13/cobra"
)

type runtimeRequest struct {
	request
	file, argsJSON      string
	environment         []string
	clearEnv, clearArgs bool
}

func (a *app) runtimeCommand() *cobra.Command {
	parent := &cobra.Command{Use: "runtime", Short: "Manage sandbox runtime arguments and environment", Args: cobra.NoArgs}
	r := runtimeRequest{request: request{timeout: 10 * time.Minute}}
	cmd := &cobra.Command{Use: "apply", Short: "Replace runtime overrides", Args: cobra.NoArgs,
		Long: `Replace sandbox arguments or environment overrides. Each supplied field replaces
its entire collection; omitted fields stay unchanged. Empty collections restore
image defaults. Returns after acceptance; --wait waits for rollout. Values remain
in Run history, so use non-secret configuration.

See conductor-deployments-runtime(7) for input formats, managed variables, and failure behavior.`,
		Example: "  conductor deployments runtime apply --name orders --file runtime.json\n  conductor deployments runtime apply --name orders --env LOG_LEVEL=debug --env QUEUE=orders\n  conductor deployments runtime apply --name orders --args-json '[\"--queue\",\"orders\"]'\n  conductor deployments runtime apply --name orders --clear-env"}
	f := cmd.Flags()
	f.StringVarP(&r.name, "name", "n", "", "Sandbox name")
	f.StringVarP(&r.identifier, "identifier", "i", "", "Sandbox UUID")
	cmd.MarkFlagsOneRequired("name", "identifier")
	cmd.MarkFlagsMutuallyExclusive("name", "identifier")
	addFlag(cmd, &r.request, "wait")
	f.StringVar(&r.file, "file", "", "JSON runtime overrides file; - reads stdin")
	_ = cmd.RegisterFlagCompletionFunc("file", completePath(cobra.ShellCompDirectiveDefault))
	f.StringArrayVar(&r.environment, "env", nil, "Replace the complete environment override map with KEY=VALUE pairs (repeatable)")
	f.StringVar(&r.argsJSON, "args-json", "", "Replace process arguments with a JSON array of strings")
	f.BoolVar(&r.clearEnv, "clear-env", false, "Clear all customer environment overrides")
	f.BoolVar(&r.clearArgs, "clear-args", false, "Clear customer argument overrides")
	for _, flag := range []string{"env", "args-json", "clear-env", "clear-args"} {
		cmd.MarkFlagsMutuallyExclusive("file", flag)
	}
	cmd.MarkFlagsMutuallyExclusive("env", "clear-env")
	cmd.MarkFlagsMutuallyExclusive("args-json", "clear-args")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error { return a.applyRuntime(cmd, r) }
	parent.AddCommand(cmd)
	return parent
}

func (a *app) applyRuntime(cmd *cobra.Command, r runtimeRequest) error {
	if r.name == "-" || r.identifier == "-" {
		return fault.New(2, "runtime apply requires one sandbox; stdin is available through --file -")
	}
	if err := r.selector().Validate(); err != nil {
		return err
	}
	if err := resolveDuration(cmd.Flags().Changed("run-timeout"), a.env, "FOUNDRY_RUN_TIMEOUT", &r.timeout); err != nil {
		return err
	}
	change, err := a.runtimeChange(cmd, r)
	if err != nil {
		return err
	}
	if err = core.ValidateRuntimeConfiguration(change); err != nil {
		return err
	}
	if err = a.prepare(cmd); err != nil {
		return err
	}
	defer a.service.API.CloseIdleConnections()
	result, err := a.service.ConfigureRuntime(cmd.Context(), r.selector(), change, r.policy())
	if err != nil {
		return err
	}
	a.progress.complete()
	return render.Result(a.streams.Out, core.RuntimeApplied{Accepted: result}, a.mode)
}

func (a *app) runtimeChange(cmd *cobra.Command, r runtimeRequest) (foundry.RuntimeConfigurationChange, error) {
	if cmd.Flags().Changed("file") {
		return a.readRuntimeFile(cmd, r.file)
	}
	var change foundry.RuntimeConfigurationChange
	if cmd.Flags().Changed("args-json") {
		args, err := runtimeArgs([]byte(r.argsJSON))
		if err != nil {
			return change, err
		}
		change.Args = &args
	}
	if r.clearArgs {
		args := []string{}
		change.Args = &args
	}
	if r.clearEnv {
		env := map[string]string{}
		change.Env = &env
	}
	if cmd.Flags().Changed("env") {
		env := map[string]string{}
		for _, entry := range r.environment {
			key, value, ok := strings.Cut(entry, "=")
			if !ok {
				return change, fault.New(2, "--env requires KEY=VALUE")
			}
			if _, exists := env[key]; exists {
				return change, fault.New(2, "--env contains a duplicate variable name")
			}
			env[key] = value
		}
		change.Env = &env
	}
	return change, nil
}

func (a *app) readRuntimeFile(cmd *cobra.Command, path string) (foundry.RuntimeConfigurationChange, error) {
	var change foundry.RuntimeConfigurationChange
	reader := a.streams.In
	if path != "-" {
		f, err := os.Open(path) //nolint:gosec // The user explicitly selects the runtime input file.
		if err != nil {
			return change, fault.New(2, "cannot read runtime file: "+err.Error())
		}
		defer func() { _ = f.Close() }()
		reader = f
	}
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(cancelReader{cmd.Context(), reader}, limit+1))
	if err != nil {
		return change, err
	}
	if len(data) > limit {
		return change, fault.New(2, "runtime JSON file exceeds 1 MiB")
	}
	var fields map[string]json.RawMessage
	if !utf8.Valid(data) || json.Unmarshal(data, &fields) != nil || len(fields) == 0 {
		return change, fault.New(2, "runtime file must be a JSON object containing args or env")
	}
	for key, value := range fields {
		switch key {
		case "args":
			args, parseErr := runtimeArgs(value)
			if parseErr != nil {
				return change, parseErr
			}
			change.Args = &args
		case "env":
			env, parseErr := runtimeEnv(value)
			if parseErr != nil {
				return change, parseErr
			}
			change.Env = &env
		default:
			return change, fault.New(2, "runtime file accepts only args and env fields")
		}
	}
	return change, nil
}

func runtimeArgs(data []byte) ([]string, error) {
	var values []*string
	if !utf8.Valid(data) || json.Unmarshal(data, &values) != nil || values == nil {
		return nil, fault.New(2, "args must be a JSON array of strings; use [] to clear")
	}
	result := make([]string, len(values))
	for i, value := range values {
		if value == nil {
			return nil, fault.New(2, "args cannot contain null")
		}
		result[i] = *value
	}
	return result, nil
}

func runtimeEnv(data []byte) (map[string]string, error) {
	var values map[string]*string
	if json.Unmarshal(data, &values) != nil || values == nil {
		return nil, fault.New(2, "env must be a JSON object of strings; use {} to clear")
	}
	result := make(map[string]string, len(values))
	for key, value := range values {
		if value == nil {
			return nil, fault.New(2, "env cannot contain null")
		}
		result[key] = *value
	}
	return result, nil
}
