package cli

import (
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/ordering"
	"github.com/spf13/cobra"
)

func sortSample(command string) any {
	switch command {
	case "list":
		return core.Sandbox{}
	case "list-versions":
		return core.Version{}
	case "list-snapshots":
		return core.Snapshot{}
	default:
		return foundry.Run{}
	}
}

func addSortFlag(cmd *cobra.Command, sample any, value *string) {
	cmd.Flags().StringVar(value, "sort-by", "", "Sort by comma-separated fields; prefix with - for descending (camelCase or snake_case; default: "+defaultSort(sample)+")")
	fields := ordering.Fields(sample)
	_ = cmd.RegisterFlagCompletionFunc("sort-by", func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		prefix := ""
		if i := strings.LastIndexByte(toComplete, ','); i >= 0 {
			prefix, toComplete = toComplete[:i+1], toComplete[i+1:]
		}
		direction := ""
		if strings.HasPrefix(toComplete, "-") {
			direction = "-"
		}
		var candidates []string
		for _, field := range fields {
			candidates = append(candidates, prefix+direction+field)
			if alias := ordering.SnakeCase(field); alias != field {
				candidates = append(candidates, prefix+direction+alias)
			}
		}
		return candidates, cobra.ShellCompDirectiveNoFileComp
	})
}

func resolveSort(cmd *cobra.Command, sample any, value string) (*ordering.Order, error) {
	if cmd.Flags().Lookup("sort-by") == nil {
		return nil, nil
	}
	if !cmd.Flags().Changed("sort-by") {
		value = defaultSort(sample)
	}
	return ordering.Parse(sample, value)
}

func defaultSort(sample any) string {
	switch sample.(type) {
	case core.Sandbox:
		return "identifier"
	case foundry.Run:
		return foundry.DefaultRunSort
	case foundry.Workspace:
		return "name,id"
	case core.Version:
		return "-version"
	case core.Snapshot:
		return "-createdAt,name"
	default:
		return ""
	}
}
