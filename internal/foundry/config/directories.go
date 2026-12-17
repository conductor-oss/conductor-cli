package config

import (
	"path/filepath"

	"github.com/conductor-oss/conductor-cli/internal/cliconfig"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
)

// Directories uses the Conductor configuration directory for settings and state.
type Directories struct {
	ConfigHome string
	StateHome  string
	Profile    string
}

func DefaultDirectories() Directories {
	dir, _ := cliconfig.Dir()
	return Directories{ConfigHome: dir, StateHome: dir}
}

func (d Directories) StateDir() (string, error) {
	if !filepath.IsAbs(d.StateHome) {
		return "", fault.New(2, "cannot resolve user state directory")
	}
	return filepath.Join(d.StateHome, "foundry"), nil
}
