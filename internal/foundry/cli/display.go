package cli

import (
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/spf13/cobra"
)

func (a *app) loadDisplay() (config.Display, []string, error) {
	paths, err := a.dirs.Paths(a.env["FOUNDRY_CONFIG"])
	if err != nil {
		return config.Display{}, nil, err
	}
	display, err := config.Load(paths)
	return display, paths, err
}

// Local commands remain usable without a readable configuration file.
func (a *app) resolveLocalDisplay(cmd *cobra.Command) error {
	display, _, configErr := a.loadDisplay()
	if err := a.resolveDisplay(cmd, display); err != nil {
		return err
	}
	if configErr != nil {
		return render.Warning(a.streams.Err, "Ignoring configuration: "+configErr.Error(), a.mode)
	}
	return nil
}

func (a *app) resolveDisplay(cmd *cobra.Command, display config.Display) error {
	defer func() {
		a.mode = render.Resolve(a.output, a.env,
			render.Stream{Terminal: a.streams.OutTTY, Width: a.streams.Width},
			render.Stream{Terminal: a.streams.ErrTTY, Width: a.streams.ErrWidth})
		// Login and logs commands default to plain output.
		// The planned conductor signup command must use the same default.
		root := foundryCommand(cmd)
		a.mode.Plain = (cmd.Parent() == root && (cmd.Name() == "login" || cmd.Name() == "logs")) ||
			(cmd.Name() == "login" && cmd.Parent() != nil && cmd.Parent().Name() == "sso" && cmd.Parent().Parent() == root)
		a.displayResolved = true
	}()
	flags := foundryCommand(cmd).PersistentFlags()
	if !flags.Changed("color") {
		a.output.Color = firstSetting(a.env, "FOUNDRY_COLOR", display.Color, "auto")
	}
	if err := a.resolveASCII(flags.Changed("ascii"), display.ASCII); err != nil {
		return err
	}
	if !flags.Changed("timezone") {
		a.output.Timezone = firstSetting(a.env, "FOUNDRY_TIMEZONE", display.Timezone, "local")
	}
	return a.validateOutput(true)
}

func (a *app) resolveErrorDisplay(cmd *cobra.Command, args []string) {
	if a.displayResolved {
		return
	}
	recoverOutputFlags(cmd, args)
	display, _, _ := a.loadDisplay()
	_ = a.resolveDisplay(cmd, display)
}

// Parsing can stop before later display flags. Skip known flag values so a
// value such as --name '--csv' cannot select a different error format.
func recoverOutputFlags(cmd *cobra.Command, args []string) {
	flags := cmd.Flags()
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "--") {
			if strings.HasPrefix(arg, "-") && consumesFlagValue(arg, flags) {
				i++
			}
			continue
		}
		name, value, assigned := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		flag := flags.Lookup(name)
		if flag == nil {
			flag = foundryCommand(cmd).PersistentFlags().Lookup(name)
		}
		if flag == nil {
			continue
		}
		if !assigned {
			value = flag.NoOptDefVal
			if value == "" {
				i++
				if i == len(args) {
					break
				}
				value = args[i]
			}
		}
		switch name {
		case "json", "csv", "ascii", "color", "timezone", "no-headers", "format":
			_ = foundryCommand(cmd).PersistentFlags().Set(name, value)
		}
	}
}
