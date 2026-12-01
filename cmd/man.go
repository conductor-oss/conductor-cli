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
	"bytes"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cpuguy83/go-md2man/v2/md2man"
	"github.com/spf13/cobra"
	"github.com/spf13/cobra/doc"
)

//go:embed manual/man1/*.md manual/man7/*.md
var manualSources embed.FS

var manualDate = time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC)

func manCommand() *cobra.Command {
	var output string
	var view bool
	cmd := &cobra.Command{
		Use: "man [section] [page]", Short: "Install or view man pages", GroupID: "config",
		Long: `Install manuals under $XDG_DATA_HOME/man, or ~/.local/share/man when unset.
Use --view [section] page to read without installing. Names may omit conductor-.
Section 1 is searched before section 7. Use --output to change the installation
directory. Repeat installation after upgrading.`,
		Example: `  conductor man
  conductor man --view workflow
  conductor man --view 7 server
  conductor man --output ./manuals`,
		Args: func(cmd *cobra.Command, args []string) error {
			if !view {
				return cobra.NoArgs(cmd, args)
			}
			if len(args) < 1 || len(args) > 2 {
				return errors.New("use --view [section] page")
			}
			return nil
		},
		ValidArgsFunction: completeManView,
		RunE: func(cmd *cobra.Command, args []string) error {
			if view {
				return viewManPage(cmd, args)
			}
			directory := output
			if !cmd.Flags().Changed("output") {
				var err error
				directory, err = defaultManDirectory()
				if err != nil {
					return err
				}
			} else if strings.TrimSpace(output) == "" {
				return errors.New("--output must not be empty")
			}
			if err := exportManPages(cmd.Root(), directory); err != nil {
				return fmt.Errorf("export man pages: %w", err)
			}
			if !cmd.Flags().Changed("output") {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "Installed man pages in %s\n", directory)
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&output, "output", "", "Override the user manual directory (contains man1 and man7)")
	cmd.Flags().BoolVar(&view, "view", false, "Read a manual with the system man reader without installing")
	cmd.MarkFlagsMutuallyExclusive("view", "output")
	return cmd
}

func defaultManDirectory() (string, error) {
	if dataHome := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dataHome) {
		return filepath.Join(dataHome, "man"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find user manual directory (use --output to choose one): %w", err)
	}
	return filepath.Join(home, ".local", "share", "man"), nil
}

func exportManPages(root *cobra.Command, directory string) error {
	restore := includeFoundryManuals(root)
	defer restore()
	for _, section := range []string{"man1", "man7"} {
		if err := os.MkdirAll(filepath.Join(directory, section), 0o755); err != nil { //nolint:gosec // Manual directories are public and searchable.
			return err
		}
	}
	if err := writeCommandManPages(root, filepath.Join(directory, "man1")); err != nil {
		return err
	}
	entries, err := manualSources.ReadDir("manual/man7")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		source, err := manualSources.ReadFile("manual/man7/" + entry.Name())
		if err != nil {
			return err
		}
		path := filepath.Join(directory, "man7", strings.TrimSuffix(entry.Name(), ".md")+".7")
		if err := writeManPage(path, md2man.Render(source)); err != nil {
			return err
		}
	}
	return nil
}

func writeCommandManPages(cmd *cobra.Command, directory string) error {
	cmd.DisableAutoGenTag = true
	for _, child := range cmd.Commands() {
		if !child.IsAvailableCommand() || child.IsAdditionalHelpTopicCommand() {
			continue
		}
		if err := writeCommandManPages(child, directory); err != nil {
			return err
		}
	}
	var page bytes.Buffer
	name := strings.ReplaceAll(cmd.CommandPath(), " ", "-")
	previousLong, previousUse := cmd.Long, cmd.Use
	defer func() { cmd.Long, cmd.Use = previousLong, previousUse }()
	// Only the root and its immediate children have handwritten descriptions.
	// Deeper commands use Cobra's Long/Short, examples, and flags directly.
	if cmd.Parent() == nil || cmd.Parent() == cmd.Root() {
		sourcePath := "manual/man1/" + name + ".md"
		source, err := manualSources.ReadFile(sourcePath)
		if err != nil {
			return fmt.Errorf("read command manual %s: %w", sourcePath, err)
		}
		if strings.TrimSpace(string(source)) == "" {
			return fmt.Errorf("command manual %s is empty", sourcePath)
		}
		cmd.Long = string(source)
	}
	// Cobra renders Use as Markdown; protect argument placeholders from HTML parsing.
	cmd.Use = strings.NewReplacer("<", `\<`, ">", `\>`).Replace(cmd.Use)
	header := &doc.GenManHeader{Section: "1", Date: &manualDate, Source: "Conductor CLI", Manual: "Conductor Manual"}
	if err := doc.GenMan(cmd, header, &page); err != nil {
		return err
	}
	return writeManPage(filepath.Join(directory, name+".1"), page.Bytes())
}

func writeManPage(path string, source []byte) error {
	// Use portable literal blocks for both groff and mandoc readers.
	lines := strings.Split(string(source), "\n")
	literal := false
	for i, line := range lines {
		switch {
		case line == ".EX":
			lines[i], literal = ".nf", true
		case line == ".EE":
			lines[i], literal = ".fi", false
		case strings.HasPrefix(line, ".TH "):
			lines[i] = strings.Replace(line, `"`+manualDate.Format("Jan 2006")+`"`, `"`+manualDate.Format(time.DateOnly)+`"`, 1)
		case !literal:
			lines[i] = strings.TrimLeft(line, "\t")
		}
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644) //nolint:gosec // Exported manuals contain public documentation.
}

func init() {
	rootCmd.AddCommand(manCommand())
}
