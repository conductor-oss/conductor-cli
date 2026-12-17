package cli

import (
	"io"
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/auth"
	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/spf13/cobra"
)

func (a *app) loginCommand() *cobra.Command {
	var printEnv bool
	var shell, token string
	cmd := &cobra.Command{
		Use: "login", Short: "Save an API key or reuse a saved session",
		Long: `Pass --token or set FOUNDRY_TOKEN to the credential copied from Foundry's API keys page.
The flag takes precedence over the environment variable.
Login verifies workspace access with Foundry and saves the credential privately.
Set FOUNDRY_URL to select the endpoint.

For browser sign-in, use conductor deployments sso login.
See conductor-deployments-configuration(7) for account selection and credential precedence.`,
		Example: "  conductor deployments login --token YOUR_API_KEY\n  conductor deployments identity show\n  conductor deployments list",
		Args:    cobra.NoArgs,
	}
	cmd.Flags().StringVar(&token, "token", "", "API key to verify and save; overrides FOUNDRY_TOKEN")
	_ = cmd.RegisterFlagCompletionFunc("token", cobra.NoFileCompletions)
	cmd.Flags().BoolVar(&printEnv, "print-env", false, "Print shell code that sets FOUNDRY_TOKEN instead of saving a session")
	cmd.Flags().StringVar(&shell, "shell", "sh", "Shell for --print-env: sh, bash, zsh, fish, powershell")
	_ = cmd.RegisterFlagCompletionFunc("shell", cobra.FixedCompletions([]string{"sh", "bash", "zsh", "fish", "powershell"}, cobra.ShellCompDirectiveNoFileComp))
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := a.validateLoginOutput(cmd, printEnv, shell); err != nil {
			return err
		}
		resolver, creds, err := a.credentials(cmd)
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("token") {
			creds.Token, creds.HasToken = token, true
		}
		session, err := resolver.Login(cmd.Context(), creds, !printEnv)
		if err != nil {
			return err
		}
		if printEnv {
			token, tokenErr := session.Token(cmd.Context())
			if tokenErr != nil {
				return tokenErr
			}
			_, err = io.WriteString(a.streams.Out, shellExport(shell, token))
			return err
		}
		identity, err := session.Inspect(cmd.Context(), a.timeouts)
		if err != nil {
			return err
		}
		return render.Result(a.streams.Out, identity, a.mode)
	}
	return cmd
}

func (a *app) logoutCommand() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use: "logout", Short: "Remove a saved session",
		Long: "Remove the saved session selected by FOUNDRY_KEY_ID and the Foundry URL, the only saved session, or every saved session with --all.",
		Args: cobra.NoArgs,
	}
	cmd.Flags().BoolVar(&all, "all", false, "Remove every saved session, including unreadable files")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := a.validateOutput(false); err != nil {
			return err
		}
		resolver, creds, err := a.credentials(cmd)
		if err != nil {
			return err
		}
		removed, err := resolver.Logout(creds, all)
		if err != nil {
			return err
		}
		return render.Result(a.streams.Out, auth.LogoutResult{Removed: removed}, a.mode)
	}
	return cmd
}

func (a *app) identityCommand() *cobra.Command {
	identity := &cobra.Command{Use: "identity", Short: "Inspect which credentials commands use", Args: cobra.NoArgs}
	show := &cobra.Command{
		Use: "show", Short: "Show the identity the next command would use",
		Long: "Resolve credentials exactly as other commands do and authenticate with them. Calls Foundry to verify the identity and report its current tenant and capabilities.",
		Args: cobra.NoArgs,
	}
	show.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := a.validateOutput(false); err != nil {
			return err
		}
		resolver, creds, err := a.credentials(cmd)
		if err != nil {
			return err
		}
		session, err := resolver.Resolve(creds)
		if err != nil {
			return err
		}
		identity, err := session.Inspect(cmd.Context(), a.timeouts)
		if renderErr := render.Result(a.streams.Out, identity, a.mode); renderErr != nil {
			return renderErr
		}
		return err
	}
	list := &cobra.Command{
		Use: "list", Short: "List saved sessions and the environment identity",
		Long: "List every saved session and any identity set in the environment, marking the one the next command would use. No server is contacted.",
		Args: cobra.NoArgs,
	}
	list.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := a.validateOutput(true); err != nil {
			return err
		}
		resolver, creds, err := a.credentials(cmd)
		if err != nil {
			return err
		}
		rows, err := resolver.List(creds)
		if err != nil {
			return err
		}
		return render.Result(a.streams.Out, rows, a.mode)
	}
	identity.AddCommand(show, list)
	return identity
}

// credentials resolves settings and gathers authentication inputs for the
// commands that manage identities rather than call Foundry.
func (a *app) credentials(cmd *cobra.Command) (*auth.Resolver, config.Auth, error) {
	if err := a.resolveSettings(cmd); err != nil {
		return nil, config.Auth{}, err
	}
	creds := config.Credentials(a.connectionOverrides(foundryCommand(cmd).PersistentFlags()), a.env)
	return auth.NewResolver(a.dirs, a.timeouts), creds, nil
}

func (a *app) validateLoginOutput(cmd *cobra.Command, printEnv bool, shell string) error {
	if err := a.validateOutput(false); err != nil {
		return err
	}
	if printEnv && (a.output.JSON || a.output.CSV || a.output.Format != "") {
		return fault.New(2, "--print-env cannot be combined with --json, --csv, or --format")
	}
	if !printEnv && cmd.Flags().Changed("shell") {
		return fault.New(2, "--shell requires --print-env")
	}
	switch shell {
	case "sh", "bash", "zsh", "fish", "powershell", "pwsh":
		return nil
	default:
		return fault.New(2, "invalid --shell; expected sh, bash, zsh, fish, or powershell")
	}
}

// shellExport quotes the token for eval. Tokens are limited to the RFC 6750
// alphabet before they get here, so the quoting is a second line of defense.
func shellExport(shell, token string) string {
	switch shell {
	case "powershell", "pwsh":
		return "$env:FOUNDRY_TOKEN = '" + strings.ReplaceAll(token, "'", "''") + "'\n"
	case "fish":
		escaped := strings.ReplaceAll(token, "\\", "\\\\")
		return "set -gx FOUNDRY_TOKEN '" + strings.ReplaceAll(escaped, "'", "\\'") + "'\n"
	default:
		return "export FOUNDRY_TOKEN='" + strings.ReplaceAll(token, "'", "'\"'\"'") + "'\n"
	}
}
