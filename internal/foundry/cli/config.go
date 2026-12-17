package cli

import (
	"strconv"
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/spf13/cobra"
)

func (a *app) configCommand() *cobra.Command {
	parent := &cobra.Command{Use: "config", Short: "Manage local CLI configuration", Long: `Manage local display settings. Writes edit the user file or the file selected by
FOUNDRY_CONFIG. Reads show effective values, including environment and flag overrides.

See conductor-deployments-configuration(7) for supported keys, file paths, and precedence.`, Args: cobra.NoArgs}
	parent.AddCommand(a.configReadCommand(false), a.configReadCommand(true), a.configWriteCommand(false), a.configWriteCommand(true))

	parent.AddCommand(&cobra.Command{Use: "path", Short: "Show the local config file path used for writes", Args: cobra.NoArgs, RunE: a.configPath})
	return parent
}

func (a *app) configReadCommand(single bool) *cobra.Command {
	showOrigin := false
	cmd := &cobra.Command{Use: "list", Short: "Show effective local settings", Args: cobra.NoArgs}
	if single {
		cmd.Use = "get KEY"
		cmd.Args = cobra.ExactArgs(1)
		cmd.ValidArgsFunction = completeConfig
	}
	cmd.Flags().BoolVar(&showOrigin, "show-origin", false, "Include the source of each setting")
	cmd.RunE = func(cmd *cobra.Command, args []string) error { return a.readConfig(cmd, args, showOrigin) }
	return cmd
}

func (a *app) readConfig(cmd *cobra.Command, args []string, showOrigin bool) error {
	if len(args) > 0 {
		if err := config.ValidateSetting(args[0], nil); err != nil {
			return err
		}
	}
	if err := a.resolveSettings(cmd); err != nil {
		return err
	}
	settings, err := a.localSettings(cmd)
	if err != nil {
		return err
	}
	a.mode.ShowOrigin = showOrigin
	for i := range settings {
		if !showOrigin {
			settings[i].Origin = ""
		}
	}
	if len(args) == 0 {
		return render.Result(a.streams.Out, settings, a.mode)
	}
	return a.renderConfigSetting(settings, args[0])
}

func (a *app) renderConfigSetting(settings []config.Setting, key string) error {
	for _, setting := range settings {
		if setting.Key != key {
			continue
		}
		return render.Result(a.streams.Out, setting, a.mode)
	}
	return nil
}

func (a *app) configWriteCommand(set bool) *cobra.Command {
	cmd := &cobra.Command{Use: "unset KEY", Short: "Remove a setting from the local config file", Args: cobra.ExactArgs(1)}
	cmd.ValidArgsFunction = completeConfig
	if set {
		cmd.Use = "set KEY VALUE"
		cmd.Short = "Write a setting to the local config file"
		cmd.Args = cobra.ExactArgs(2)
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		var value *string
		if len(args) == 2 {
			value = &args[1]
		}
		if err := config.ValidateSetting(args[0], value); err != nil {
			return err
		}
		if err := a.resolveSettings(cmd); err != nil {
			return err
		}
		path, err := a.dirs.WritePath(a.env["FOUNDRY_CONFIG"])
		if err != nil {
			return err
		}
		return config.WriteSetting(path, args[0], value)
	}
	return cmd
}

func (a *app) configPath(cmd *cobra.Command, _ []string) error {
	if err := a.resolveSettings(cmd); err != nil {
		return err
	}
	path, err := a.dirs.WritePath(a.env["FOUNDRY_CONFIG"])
	if err != nil {
		return err
	}
	return render.Result(a.streams.Out, map[string]string{"path": path}, a.mode)
}

func (a *app) localSettings(cmd *cobra.Command) ([]config.Setting, error) {
	paths, err := a.dirs.Paths(a.env["FOUNDRY_CONFIG"])
	if err != nil {
		return nil, err
	}
	settings, err := config.Settings(paths)
	if err != nil {
		return nil, err
	}
	flags := foundryCommand(cmd).PersistentFlags()
	for i := range settings {
		setting := &settings[i]
		name := strings.TrimPrefix(setting.Key, "display.")
		env := "FOUNDRY_" + strings.ToUpper(name)
		if value := a.env[env]; value != "" {
			setting.Value, setting.Origin = value, "env:"+env
		}
		if flags.Changed(name) {
			setting.Value, setting.Origin = flags.Lookup(name).Value.String(), "flag:--"+name
		}
		if name == "ascii" {
			setting.Value = strconv.FormatBool(a.mode.ASCII)
		}
	}
	return settings, nil
}
