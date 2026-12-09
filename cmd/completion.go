/*
 * Copyright 2026 Conductor Authors.
 * <p>
 * Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with
 * the License. You may obtain a copy of the License at
 * <p>
 * http://www.apache.org/licenses/LICENSE-2.0
 * <p>
 * Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on
 * an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the
 * specific language governing permissions and limitations under the License.
 */

package cmd

import (
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Documentation and completion must never load credentials, prompt, or check updates.
func isDocumentationCommand(cmd *cobra.Command) bool {
	for cmd.Parent() != nil && cmd.Parent().Parent() != nil {
		cmd = cmd.Parent()
	}
	switch cmd.Name() {
	case "help", "man", "completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
		return cmd.Parent() != nil
	default:
		return false
	}
}

func completionCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "completion", Short: "Generate shell completion scripts", GroupID: "config",
		Long: `Generate shell completion scripts on stdout. See each shell's help for installation.
Repeat installation after upgrading the CLI.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		var noDescriptions bool
		child := &cobra.Command{
			Use: shell, Short: "Generate " + shell + " completion", Args: cobra.NoArgs,
			Long: completionHelp[shell],
			RunE: func(cmd *cobra.Command, _ []string) error {
				switch shell {
				case "bash":
					return cmd.Root().GenBashCompletionV2(cmd.OutOrStdout(), !noDescriptions)
				case "zsh":
					if noDescriptions {
						return cmd.Root().GenZshCompletionNoDesc(cmd.OutOrStdout())
					}
					return cmd.Root().GenZshCompletion(cmd.OutOrStdout())
				case "fish":
					return cmd.Root().GenFishCompletion(cmd.OutOrStdout(), !noDescriptions)
				default:
					if noDescriptions {
						return cmd.Root().GenPowerShellCompletion(cmd.OutOrStdout())
					}
					return cmd.Root().GenPowerShellCompletionWithDesc(cmd.OutOrStdout())
				}
			},
		}
		child.Flags().BoolVar(&noDescriptions, "no-descriptions", false, "Omit completion descriptions")
		cmd.AddCommand(child)
	}
	return cmd
}

var completionHelp = map[string]string{
	"bash": `Generate Bash completion. Install and load bash-completion first.

Current session:
  source <(conductor completion bash)

Future sessions:
  mkdir -p "$HOME/.local/share/bash-completion/completions"
  conductor completion bash > "$HOME/.local/share/bash-completion/completions/conductor"

If this directory is not loaded automatically, add the following after loading
bash-completion in ~/.bashrc (or ~/.bash_profile on macOS):
  source "$HOME/.local/share/bash-completion/completions/conductor"`,
	"zsh": `Generate Zsh completion.

Current session:
  autoload -Uz compinit
  compinit
  source <(conductor completion zsh)

Future sessions:
  mkdir -p "$HOME/.zsh/completions"
  conductor completion zsh > "$HOME/.zsh/completions/_conductor"

Add these lines to ${ZDOTDIR:-$HOME}/.zshrc, placing fpath before any existing
compinit call, then start a new shell:
  fpath=("$HOME/.zsh/completions" $fpath)
  autoload -Uz compinit
  compinit`,
	"fish": `Generate Fish completion.

Current session:
  conductor completion fish | source

Future sessions (run in Fish):
  mkdir -p "$__fish_config_dir/completions"
  conductor completion fish > "$__fish_config_dir/completions/conductor.fish"

Start a new shell to load the saved script.`,
	"powershell": `Generate PowerShell completion.

Current session:
  conductor completion powershell | Out-String | Invoke-Expression

For future sessions, add that line to your PowerShell profile ($PROFILE).`,
}

// Register only static values and shell path directives. Never query the API on Tab.
func configureCompletion(root *cobra.Command) {
	root.InitDefaultCompletionCmd()
	for _, cmd := range []*cobra.Command{createWorkflowMetadataCmd, updateWorkflowMetadataCmd, createTaskMetadataCmd, updateTaskMetadataCmd,
		createSchedulerCmd, updateSchedulerCmd, agentCompileCmd, workerJsCmd, serviceCreateCmd, authConfigCreateCmd} {
		cmd.ValidArgsFunction = completePathAt(0)
	}
	for _, cmd := range []*cobra.Command{serviceUpdateCmd, authConfigUpdateCmd, routeCreateCmd} {
		cmd.ValidArgsFunction = completePathAt(1)
	}
	routeUpdateCmd.ValidArgsFunction = completePathAt(2)
	workerStdioCmd.ValidArgsFunction = cobra.FixedCompletions(nil, cobra.ShellCompDirectiveDefault)
	_ = root.RegisterFlagCompletionFunc("server-type", cobra.FixedCompletions([]string{"OSS", "Enterprise"}, cobra.ShellCompDirectiveNoFileComp))
	_ = agentInitCmd.RegisterFlagCompletionFunc("format", cobra.FixedCompletions([]string{"yaml", "json"}, cobra.ShellCompDirectiveNoFileComp))
	for _, cmd := range []*cobra.Command{searchExecutionCmd, searchSchedulerCmd, agentExecutionCmd} {
		_ = cmd.RegisterFlagCompletionFunc("status", cobra.FixedCompletions([]string{"COMPLETED", "FAILED", "PAUSED", "RUNNING", "TERMINATED", "TIMED_OUT"}, cobra.ShellCompDirectiveNoFileComp))
	}
	for _, cmd := range []*cobra.Command{taskUpdateExecutionCmd, taskSignalCmd, taskSignalSyncCmd} {
		_ = cmd.RegisterFlagCompletionFunc("status", cobra.FixedCompletions([]string{"IN_PROGRESS", "COMPLETED", "FAILED", "FAILED_WITH_TERMINAL_ERROR"}, cobra.ShellCompDirectiveNoFileComp))
	}
	configureCommandCompletion(root)
}

func configureCommandCompletion(cmd *cobra.Command) {
	if cmd.ValidArgsFunction == nil && len(cmd.ValidArgs) == 0 {
		cmd.ValidArgsFunction = cobra.NoFileCompletions
	}
	register := func(flag *pflag.Flag) {
		if _, ok := cmd.GetFlagCompletionFunc(flag.Name); ok {
			return
		}
		directive := cobra.ShellCompDirectiveNoFileComp
		if flag.Name == "file" || flag.Name == "config" {
			directive = cobra.ShellCompDirectiveDefault
		}
		if cmd.Name() == "man" && flag.Name == "output" {
			directive = cobra.ShellCompDirectiveFilterDirs
		}
		_ = cmd.RegisterFlagCompletionFunc(flag.Name, cobra.FixedCompletions(nil, directive))
	}
	cmd.LocalNonPersistentFlags().VisitAll(register)
	cmd.PersistentFlags().VisitAll(register)
	for _, child := range cmd.Commands() {
		configureCommandCompletion(child)
	}
}

func completePathAt(position int) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
		if len(args) == position {
			return nil, cobra.ShellCompDirectiveDefault
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
}

func init() {
	rootCmd.AddCommand(completionCommand())
}
