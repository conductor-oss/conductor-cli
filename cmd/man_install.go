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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

type manInstallation struct {
	directory  string
	npmPackage string
}

func defaultManInstallation() (manInstallation, error) {
	required := errors.New("specify --output DIRECTORY to install manual pages")
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return manInstallation{}, required
	}
	executable, err := os.Executable()
	if err != nil {
		return manInstallation{}, required
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return manInstallation{}, required
	}
	launcher, err := exec.LookPath("conductor")
	if err != nil {
		return manInstallation{}, required
	}
	launcher, err = filepath.Abs(launcher)
	if err != nil {
		return manInstallation{}, required
	}
	installation, ok := manInstallationFor(executable, launcher)
	if !ok {
		return manInstallation{}, required
	}
	return installation, nil
}

// Keep the PATH entry's location when resolving a symlinked installation.
// npm's launcher is JavaScript; its native binary is inside the package's bin/.
func manInstallationFor(executable, launcher string) (manInstallation, bool) {
	bin := filepath.Dir(launcher)
	if filepath.Base(bin) != "bin" && filepath.Base(bin) != "sbin" {
		return manInstallation{}, false
	}
	installation := manInstallation{directory: filepath.Join(filepath.Dir(bin), "share", "man")}
	if bin == "/bin" || bin == "/sbin" {
		installation.directory = "/usr/share/man"
	}
	if sameManFile(executable, launcher) {
		return installation, true
	}
	packageDir := filepath.Dir(filepath.Dir(executable))
	if !sameManFile(executable, filepath.Join(packageDir, "bin", "conductor")) ||
		!sameManFile(launcher, filepath.Join(packageDir, "cli.js")) {
		return manInstallation{}, false
	}
	// #nosec G304 -- Read metadata next to the verified running binary and npm launcher.
	data, err := os.ReadFile(filepath.Join(packageDir, "package.json"))
	if err != nil {
		return manInstallation{}, false
	}
	var metadata struct {
		Name string            `json:"name"`
		Bin  map[string]string `json:"bin"`
	}
	if json.Unmarshal(data, &metadata) != nil || metadata.Name != "@conductor-oss/conductor-cli" ||
		metadata.Bin["conductor"] != "cli.js" {
		return manInstallation{}, false
	}
	installation.npmPackage = packageDir
	return installation, true
}

func sameManFile(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

func npmManPagesInstalled(root *cobra.Command, installation manInstallation) bool {
	if installation.npmPackage == "" {
		return false
	}
	pages, err := availableManualPages(root)
	if err != nil {
		return false
	}
	for _, page := range pages {
		relative := filepath.Join("man"+page.section, page.name+"."+page.section)
		destination := filepath.Join(installation.directory, relative)
		info, err := os.Lstat(destination)
		if err != nil || info.Mode()&os.ModeSymlink == 0 ||
			!sameManFile(destination, filepath.Join(installation.npmPackage, "man", relative)) {
			return false
		}
	}
	return true
}

// A search path is not an installation destination. Ask the system only after
// installing, because manpath may omit directories that do not exist yet.
func warnManDirectory(cmd *cobra.Command, directory string) {
	reader, err := exec.LookPath("manpath")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Second)
	defer cancel()
	// #nosec G204 -- The system manpath utility is used only to query search directories.
	output, err := exec.CommandContext(ctx, reader, "-q").Output()
	if err != nil || strings.TrimSpace(string(output)) == "" {
		return
	}
	for _, entry := range filepath.SplitList(strings.TrimSpace(string(output))) {
		if sameManFile(entry, directory) {
			return
		}
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Warning: %s is not in the manual search path; add it to MANPATH.\n", directory)
}

// Replace the directory entry instead of writing through an existing package
// manager's symlink. Failed writes leave the previous manual intact.
func replaceManPage(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".conductor-man-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	defer func() { _ = file.Close() }()
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Chmod(0o644); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
