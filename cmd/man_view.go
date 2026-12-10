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
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

type manualPage struct {
	name    string
	section string
}

// Commands precede section 7 topics, matching the default lookup order.
func availableManualPages(root *cobra.Command) ([]manualPage, error) {
	restore := includeFoundryManuals(root)
	defer restore()
	var pages []manualPage
	var walk func(*cobra.Command)
	walk = func(command *cobra.Command) {
		pages = append(pages, manualPage{strings.ReplaceAll(command.CommandPath(), " ", "-"), "1"})
		for _, child := range command.Commands() {
			if child.IsAvailableCommand() && !child.IsAdditionalHelpTopicCommand() {
				walk(child)
			}
		}
	}
	walk(root)
	entries, err := manualSources.ReadDir("manual/man7")
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			pages = append(pages, manualPage{strings.TrimSuffix(entry.Name(), ".md"), "7"})
		}
	}
	return pages, nil
}

func resolveManualPage(root *cobra.Command, args []string) (manualPage, error) {
	var section string
	if len(args) == 2 {
		section = args[0]
		if section != "1" && section != "7" {
			return manualPage{}, fmt.Errorf("unsupported manual section %q; available sections: 1, 7", section)
		}
	}
	name := args[len(args)-1]
	pages, err := availableManualPages(root)
	if err != nil {
		return manualPage{}, err
	}
	for _, page := range pages {
		if section != "" && section != page.section {
			continue
		}
		if name == page.name || name == strings.TrimPrefix(page.name, root.Name()+"-") {
			return page, nil
		}
	}
	if section != "" {
		return manualPage{}, fmt.Errorf("no manual page for %q in section %s", name, section)
	}
	return manualPage{}, fmt.Errorf("no manual page for %q", name)
}

func viewManPage(cmd *cobra.Command, args []string) error {
	page, err := resolveManualPage(cmd.Root(), args)
	if err != nil {
		return err
	}
	reader, err := exec.LookPath("man")
	if err != nil {
		return fmt.Errorf("view manuals: man is required; use --output DIRECTORY to export pages: %w", err)
	}
	directory, err := os.MkdirTemp("", "conductor-man-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(directory) }()
	if err := exportManPages(cmd.Root(), directory); err != nil {
		return fmt.Errorf("generate manual preview: %w", err)
	}
	// Delegate formatting and pager selection to man, preserving the terminal streams.
	// #nosec G204 -- Fixed reader, temporary directory, and validated embedded page name.
	viewer := exec.CommandContext(cmd.Context(), reader, "-M", directory, page.section, page.name)
	viewer.Stdin = cmd.InOrStdin()
	viewer.Stdout = cmd.OutOrStdout()
	viewer.Stderr = cmd.ErrOrStderr()
	if err := viewer.Run(); err != nil {
		return fmt.Errorf("view manual: %w", err)
	}
	return nil
}

func completeManView(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	view, _ := cmd.Flags().GetBool("view")
	if !view || cmd.Flags().Changed("output") || len(args) > 1 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var section string
	if len(args) == 1 {
		section = args[0]
		if section != "1" && section != "7" {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
	}
	pages, err := availableManualPages(cmd.Root())
	if err != nil {
		return nil, cobra.ShellCompDirectiveError
	}
	return manualPageCompletions(pages, cmd.Root().Name(), section, toComplete), cobra.ShellCompDirectiveNoFileComp
}

func manualPageCompletions(pages []manualPage, rootName, section, toComplete string) []string {
	names := make(map[string]bool)
	if section == "" {
		names["1"], names["7"] = true, true
	}
	prefix := rootName + "-"
	for _, page := range pages {
		if section == "" || section == page.section {
			name := page.name
			if !strings.HasPrefix(toComplete, prefix) {
				name = strings.TrimPrefix(name, prefix)
			}
			names[name] = true
		}
	}
	var completions []string
	for name := range names {
		if strings.HasPrefix(name, toComplete) {
			completions = append(completions, name)
		}
	}
	sort.Strings(completions)
	return completions
}
