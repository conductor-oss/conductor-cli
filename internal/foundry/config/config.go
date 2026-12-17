// Package config manages local display settings and resolves connection options.
package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/cliconfig"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"gopkg.in/yaml.v3"
)

// Auth carries the raw authentication inputs. Package auth decides which apply.
type Auth struct {
	Token      string // --token or FOUNDRY_TOKEN
	KeyID      string
	FoundryURL string
	HasToken   bool // A token was supplied, even when blank.
}

func (a Auth) String() string   { return "authentication [REDACTED]" }
func (a Auth) GoString() string { return a.String() }

type Connection struct {
	FoundryURL  string
	Target      string
	WorkspaceID string
	Auth        Auth
}

type Display struct {
	Color    string `yaml:"color"`
	ASCII    *bool  `yaml:"ascii"`
	Timezone string `yaml:"timezone"`
}

type File struct {
	Display Display `yaml:"display"`
}

// Paths selects the same YAML profile as Conductor. Explicit paths override profiles.
func (d Directories) Paths(explicit string) ([]string, error) {
	if explicit != "" {
		if filepath.Ext(explicit) != ".yaml" {
			return nil, fault.New(2, "configuration file must have a .yaml extension")
		}
		if _, err := os.Stat(explicit); err != nil {
			return nil, fault.New(2, "configuration: "+err.Error())
		}
		return []string{explicit}, nil
	}
	if !filepath.IsAbs(d.ConfigHome) {
		return nil, fault.New(2, "cannot resolve user configuration directory")
	}
	path := cliconfig.Resolve(d.ConfigHome, d.Profile)
	if !cliconfig.IsDefault(d.Profile) {
		if _, err := os.Stat(path); err != nil {
			return nil, fault.New(2, "profile: "+err.Error())
		}
	}
	return []string{path}, nil
}

// Load reads optional files once and merges display keys individually.
func Load(paths []string) (Display, error) {
	var merged Display
	for _, path := range paths {
		data, err := os.ReadFile(path) //nolint:gosec // The user selects the local YAML profile.
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Display{}, err
		}
		f, err := Parse(path, data)
		if err != nil {
			return Display{}, err
		}
		if f.Display.Color != "" {
			merged.Color = f.Display.Color
		}
		if f.Display.ASCII != nil {
			merged.ASCII = f.Display.ASCII
		}
		if f.Display.Timezone != "" {
			merged.Timezone = f.Display.Timezone
		}
	}
	return merged, nil
}

func Parse(path string, data []byte) (File, error) {
	var document struct {
		Foundry File `yaml:"foundry"`
	}
	if err := yaml.Unmarshal(data, &document); err != nil {
		return File{}, fault.New(2, "invalid YAML configuration in "+path)
	}
	f := document.Foundry
	if f.Display.Color != "" && !slices.Contains([]string{"auto", "always", "never"}, f.Display.Color) {
		return File{}, fault.New(2, "invalid display.color in "+path)
	}
	if f.Display.Timezone != "" && !slices.Contains([]string{"local", "utc"}, f.Display.Timezone) {
		return File{}, fault.New(2, "invalid display.timezone in "+path)
	}
	return f, nil
}

type Overrides struct {
	FoundryURL  *string
	KeyID       *string
	Target      *string
	WorkspaceID *string
}

// ResolveConnection applies explicit flags over environment values and defaults.
func ResolveConnection(flags Overrides, env map[string]string) (Connection, error) {
	p := Connection{
		FoundryURL:  pick(flags.FoundryURL, env, "FOUNDRY_URL"),
		Target:      pick(flags.Target, env, "FOUNDRY_TARGET"),
		WorkspaceID: pick(flags.WorkspaceID, env, "FOUNDRY_WORKSPACE_ID"),
	}
	if strings.TrimSpace(p.FoundryURL) == "" {
		err := fault.New(2, "Foundry endpoint is not configured; set --foundry-url or FOUNDRY_URL")
		err.Hint = "Obtain your Foundry URL from your organization. For connection and authentication setup, run conductor deployments login --help."
		return p, err
	}
	_, targetInEnv := env["FOUNDRY_TARGET"]
	if (flags.Target != nil || targetInEnv) && strings.TrimSpace(p.Target) == "" {
		return p, fault.New(2, "workspace target must not be blank; set --target or FOUNDRY_TARGET")
	}
	p.Auth = Credentials(flags, env)
	return p, nil
}

// Credentials collects authentication inputs from flags and environment without
// deciding which of them apply.
func Credentials(flags Overrides, env map[string]string) Auth {
	a := Auth{KeyID: pick(flags.KeyID, env, "FOUNDRY_KEY_ID"), FoundryURL: pick(flags.FoundryURL, env, "FOUNDRY_URL")}
	a.Token, a.HasToken = env["FOUNDRY_TOKEN"]
	return a
}

func pick(flag *string, env map[string]string, name string) string {
	if flag != nil {
		return *flag
	}
	if value, ok := env[name]; ok {
		return value
	}
	return ""
}
