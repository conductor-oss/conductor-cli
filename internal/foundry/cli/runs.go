package cli

import (
	"context"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/ordering"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

type runRequest struct {
	id, resourceID, state string
	sortBy                string
	sort                  *ordering.Order
	monitor, wait         bool
	timeout               time.Duration
}

func (a *app) runsCommand() *cobra.Command {
	parent := &cobra.Command{Use: "runs", Short: "Inspect and manage Foundry Runs", Args: cobra.NoArgs}
	for _, name := range []string{"list", "get", "cancel"} {
		parent.AddCommand(a.runCommand(name))
	}
	return parent
}

func (a *app) runCommand(name string) *cobra.Command {
	r := runRequest{timeout: 10 * time.Minute}
	descriptions := map[string]string{"list": "List Foundry Runs", "get": "Show a Foundry Run and its stages", "cancel": "Request cancellation of a Foundry Run"}
	cmd := &cobra.Command{Use: name, Short: descriptions[name], Args: cobra.NoArgs}
	f := cmd.Flags()
	if name == "list" {
		addSortFlag(cmd, sortSample("runs"), &r.sortBy)
		f.StringVar(&r.resourceID, "resource-id", "", "Filter by deployment or artifact UUID")
		f.StringVar(&r.state, "state", "", "Filter by Run state")
		_ = cmd.RegisterFlagCompletionFunc("state", cobra.FixedCompletions([]string{"ACCEPTED", "RUNNING", "CANCELLING", "OUTCOME_UNKNOWN", "SUCCEEDED", "FAILED", "CANCELLED"}, cobra.ShellCompDirectiveNoFileComp))
	} else {
		f.StringVarP(&r.id, "run-id", "i", "", "Foundry Run UUID")
		_ = cmd.MarkFlagRequired("run-id")
		f.DurationVar(&r.timeout, "run-timeout", 10*time.Minute, "Maximum monitoring or cancellation wait")
	}
	if name == "get" {
		f.BoolVarP(&r.monitor, "monitor", "m", false, "Monitor until terminal completion; interrupting does not cancel the Run")
	}
	if name == "cancel" {
		f.BoolVar(&r.wait, "wait", false, "Wait for cancellation to complete")
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := r.validate(cmd, a.env); err != nil {
			return err
		}
		if err := a.validateOutput(true); err != nil {
			return err
		}
		order, err := resolveSort(cmd, sortSample("runs"), r.sortBy)
		if err != nil {
			return err
		}
		r.sort = order
		if err = a.prepare(cmd); err != nil {
			return err
		}
		defer a.service.API.CloseIdleConnections()
		value, err := a.executeRun(cmd.Context(), name, r)
		if err != nil {
			return err
		}
		if err = r.sort.Apply(value); err != nil {
			return err
		}
		a.progress.complete()
		return render.Result(a.streams.Out, value, a.mode)
	}
	return cmd
}

func (r *runRequest) validate(cmd *cobra.Command, env map[string]string) error {
	for _, id := range []string{r.id, r.resourceID} {
		if id != "" {
			if _, err := uuid.Parse(id); err != nil {
				return fault.New(2, "Run and resource IDs must be UUIDs")
			}
		}
	}
	if r.state != "" {
		switch r.state {
		case "ACCEPTED", "RUNNING", "CANCELLING", "OUTCOME_UNKNOWN", "SUCCEEDED", "FAILED", "CANCELLED":
		default:
			return fault.New(2, "invalid Run state")
		}
	}
	if cmd.Flags().Lookup("run-timeout") != nil {
		if err := resolveDuration(cmd.Flags().Changed("run-timeout"), env, "FOUNDRY_RUN_TIMEOUT", &r.timeout); err != nil {
			return err
		}
	}
	if r.timeout <= 0 {
		return fault.New(2, "run timeout must be greater than zero")
	}
	return nil
}

func (a *app) executeRun(ctx context.Context, name string, r runRequest) (any, error) {
	policy := core.WaitPolicy{Enabled: r.wait, Timeout: r.timeout}
	switch name {
	case "list":
		return a.service.Runs(ctx, r.resourceID, r.state)
	case "get":
		return a.service.Run(ctx, r.id, r.monitor, policy)
	default:
		return a.service.CancelRun(ctx, r.id, policy)
	}
}
