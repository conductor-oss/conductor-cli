package cli

import (
	"fmt"
	"io"

	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/spf13/cobra"
)

func (a *app) ssoCommand() *cobra.Command {
	sso := &cobra.Command{Use: "sso", Short: "Sign in through your browser", Args: cobra.NoArgs}
	var noBrowser, printEnv bool
	var shell string
	login := &cobra.Command{
		Use: "login", Short: "Sign in to Foundry through your browser",
		Long: `Open your browser to sign in and save a session. Verify that the browser shows
the code printed here before approving. Use --no-browser for manual URL opening
or sign-in from another device. Repeat when the session expires.

See conductor-deployments-configuration(7) for endpoint setup, credential restrictions, and session management.`,
		Example: "  conductor deployments sso login\n  conductor deployments sso login --no-browser",
		Args:    cobra.NoArgs,
	}
	login.Flags().BoolVar(&noBrowser, "no-browser", false, "Display the sign-in URL without opening a browser")
	login.Flags().BoolVar(&printEnv, "print-env", false, "Print shell code that sets FOUNDRY_TOKEN instead of saving a session")
	login.Flags().StringVar(&shell, "shell", "sh", "Shell for --print-env: sh, bash, zsh, fish, powershell")
	_ = login.RegisterFlagCompletionFunc("shell", cobra.FixedCompletions([]string{"sh", "bash", "zsh", "fish", "powershell"}, cobra.ShellCompDirectiveNoFileComp))
	login.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := a.validateLoginOutput(cmd, printEnv, shell); err != nil {
			return err
		}
		resolver, creds, err := a.credentials(cmd)
		if err != nil {
			return err
		}
		session, err := resolver.HumanLogin(cmd.Context(), creds, a.timeouts, !printEnv, func(link, code string) error {
			return a.showSSOApproval(cmd, link, code, noBrowser)
		})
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
		return render.Result(a.streams.Out, session.Identity(), a.mode)
	}
	sso.AddCommand(login)
	return sso
}

func (a *app) showSSOApproval(cmd *cobra.Command, link, code string, noBrowser bool) error {
	message := "Open this URL to sign in:"
	if !noBrowser {
		message = "Attempting to open your default browser.\nIf it does not open, visit this URL:"
	}
	if _, err := fmt.Fprintf(a.streams.Err, "%s\n\n%s\n\nConfirm the browser shows code %s before approving this CLI login.\n", message, link, code); err != nil {
		return err
	}
	if noBrowser {
		return nil
	}
	open := a.openBrowser
	if open == nil {
		open = openBrowser
	}
	if err := open(cmd.Context(), link); err != nil {
		if cmd.Context().Err() != nil {
			return cmd.Context().Err()
		}
		_, err = fmt.Fprintln(a.streams.Err, "Could not open the browser. Open the URL above to continue.")
		return err
	}
	return nil
}
