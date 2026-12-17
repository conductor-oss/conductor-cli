package cli

import (
	"context"
	"errors"
	"slices"
	"strings"
	"syscall"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func (a *app) logsCommand() *cobra.Command {
	var selector core.Selector
	options := foundry.LogOptions{Tail: "all"}
	var timestamps bool
	cmd := &cobra.Command{
		Use: "logs (--name NAME | --identifier UUID)", Aliases: []string{"log"}, Short: "Stream sandbox application logs",
		Long: `Print the retained application logs of one sandbox and exit, or keep reading
new records with --follow. --tail and --follow work like tail(1).

Log records go to stdout; CLI warnings and errors go to stderr. --json emits
JSONL, one object per record. Delivery is best effort.

See conductor-deployments-logs(7) for history selection, output fields, and limits.`,
		Args: cobra.NoArgs,
	}
	f := cmd.Flags()
	f.StringVarP(&selector.Name, "name", "n", "", "Sandbox name")
	f.StringVar(&selector.ID, "identifier", "", "Sandbox UUID")
	f.BoolVarP(&options.Follow, "follow", "f", false, "Continue reading new logs")
	f.StringVar(&options.Tail, "tail", "all", "Historical records: all or a nonnegative integer")
	f.StringVar(&options.Since, "since", "", "History newer than a duration or RFC 3339 time")
	f.BoolVar(&timestamps, "timestamps", false, "Prefix each record with its event timestamp")
	f.StringVar(&a.output.Format, "format", "", "Go template evaluated per record using JSON field names")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		err := a.runLogs(cmd, selector, options, timestamps)
		if err != nil && !errors.Is(err, syscall.EPIPE) && errors.Is(cmd.Context().Err(), context.Canceled) {
			a.code = 130
			return nil
		}
		return err
	}
	cmd.MarkFlagsMutuallyExclusive("name", "identifier")
	cmd.MarkFlagsOneRequired("name", "identifier")
	_ = cmd.RegisterFlagCompletionFunc("tail", cobra.FixedCompletions([]string{"all", "0", "100"}, cobra.ShellCompDirectiveNoFileComp))
	return cmd
}

func (a *app) runLogs(cmd *cobra.Command, selector core.Selector, options foundry.LogOptions, timestamps bool) error {
	if err := validateLogSelection(cmd, selector, options); err != nil {
		return err
	}
	if _, err := render.NewLogWriter(a.streams.Out, a.streams.Err, render.Mode{Options: a.output}, timestamps); err != nil {
		return err
	}
	if err := a.prepare(cmd); err != nil {
		return err
	}
	defer a.service.API.CloseIdleConnections()
	writer, err := render.NewLogWriter(a.streams.Out, logWriter{a}, a.mode, timestamps)
	if err != nil {
		return err
	}
	a.progress.finish()
	err = a.service.Logs(cmd.Context(), selector, options, writer.Record, func(foundry.LogWarning) error { return nil })
	if err == nil {
		err = writer.Finish()
	}
	if err != nil && !isOperational(err) && !errors.Is(err, syscall.EPIPE) {
		return fault.From(err)
	}
	return err
}

func validateLogSelection(cmd *cobra.Command, selector core.Selector, options foundry.LogOptions) error {
	if selector.Name == "-" || selector.ID == "-" {
		return fault.New(2, "logs requires one sandbox; stdin selectors are not supported")
	}
	if err := selector.Validate(); err != nil {
		return err
	}
	if err := options.Validate(); err != nil {
		return err
	}
	if cmd.Flags().Changed("since") && options.Since == "" {
		return fault.New(2, "--since must not be empty")
	}
	return nil
}

// Cobra discovers commands using root shorthands first. Move an explicitly
// selected logs command ahead of its flags so -f is parsed as follow there.
func logsArguments(root *cobra.Command, args []string) []string {
	if len(args) > 1 && (args[0] == cobra.ShellCompRequestCmd || args[0] == cobra.ShellCompNoDescRequestCmd) {
		result := append([]string{args[0]}, logsArguments(root, args[1:len(args)-1])...)
		return append(result, args[len(args)-1])
	}
	selected, _, err := root.Find(args)
	if err == nil && selected != root && selected.Name() != "logs" {
		return args
	}
	for _, cmd := range root.Commands() {
		if cmd.Name() != "logs" {
			continue
		}
		cmd.InheritedFlags()
		index := logsCommandIndex(args, cmd.Flags())
		if index > 0 {
			result := []string{args[index]}
			result = append(result, args[:index]...)
			return append(result, args[index+1:]...)
		}
	}
	return args
}

func logsCommandIndex(args []string, flags *pflag.FlagSet) int {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return -1
		}
		if !strings.HasPrefix(arg, "-") {
			if slices.Contains([]string{"logs", "log"}, arg) {
				return i
			}
			return -1
		}
		if consumesFlagValue(arg, flags) {
			i++
		}
	}
	return -1
}

func consumesFlagValue(arg string, flags *pflag.FlagSet) bool {
	if name, _, assigned := strings.Cut(strings.TrimPrefix(arg, "--"), "="); strings.HasPrefix(arg, "--") {
		flag := flags.Lookup(name)
		return flag != nil && flag.NoOptDefVal == "" && !assigned
	}
	for i := 1; i < len(arg); i++ {
		flag := flags.ShorthandLookup(arg[i : i+1])
		if flag != nil && flag.NoOptDefVal == "" {
			return i == len(arg)-1
		}
	}
	return false
}
