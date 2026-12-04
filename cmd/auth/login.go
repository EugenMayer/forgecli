package auth

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/EugenMayer/ghcli/pkg/keychain/keychaincmd"
	"github.com/spf13/cobra"

	"github.com/EugenMayer/forgecli/internal/browser"
	"github.com/EugenMayer/forgecli/internal/credentials"
)

func newLoginCmd() *cobra.Command {
	var (
		email     string
		withToken bool
		web       bool
		noVerify  bool
	)

	cmd := &cobra.Command{
		Use:   "login <forge|marketplace>",
		Short: "Store an Atlassian account in the OS keyring",
		Long: `Store an Atlassian account (email and API token) in the OS keyring, under the alias given with
--alias ("default" if omitted).

forge:

` + indent(credentials.Forge.Requirements) + `
marketplace:

` + indent(credentials.Marketplace.Requirements) + `
After storing, a forge account is checked with 'forge whoami', a marketplace account by reading
the version of an app with marketplace_key in forgecli.yml, if there is one.`,
		Example: `  forgecli auth login forge
  forgecli auth login marketplace
  forgecli auth login forge --alias ci --email ci@example.com --web
  pass show atlassian/forge | forgecli auth login forge --email me@example.com --with-token`,
		Args:      kindArgs,
		ValidArgs: kindNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, err := kindArg(args)
			if err != nil {
				return err
			}
			alias, err := aliasFlag(cmd)
			if err != nil {
				return err
			}
			in, errOut := bufio.NewReader(cmd.InOrStdin()), cmd.ErrOrStderr()
			if !withToken {
				fmt.Fprintln(errOut, kind.Requirements)
			}

			if email == "" {
				if withToken {
					return errors.New("--with-token reads the token from standard input, so --email is required")
				}
				if email, err = readLine(in, errOut, fmt.Sprintf("%s account email for %s: ", kind.Title, alias)); err != nil {
					return err
				}
			}
			if err := credentials.ValidateEmail(email); err != nil {
				return err
			}

			if !withToken {
				fmt.Fprintf(errOut, "Create the API token for %s as described above, then paste it below:\n  %s\n", email, credentials.TokenURL)
				if web {
					if err := browser.Open(credentials.TokenURL); err != nil {
						fmt.Fprintf(errOut, "  (could not open a browser: %v)\n", err)
					}
				}
				fmt.Fprintln(errOut)
			}
			token, err := keychaincmd.ReadSecret(readerFor(cmd, in), errOut, fmt.Sprintf("API token for %s: ", email), withToken)
			if err != nil {
				return err
			}

			if err := kind.Store(alias, email, token); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "✔ %s account %s stored in the OS keyring as alias %q\n", kind.Title, email, alias)

			if !noVerify {
				verify(cmd.Context(), cmd.OutOrStdout(), errOut, credentials.Credentials{Kind: kind, Email: email, APIToken: token})
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&email, "email", "", "email of the Atlassian account (asked for if omitted)")
	cmd.Flags().BoolVar(&withToken, "with-token", false, "read the API token from standard input")
	cmd.Flags().BoolVar(&web, "web", false, "open the API token page in the browser")
	cmd.Flags().BoolVar(&noVerify, "no-verify", false, "do not check the account after storing it")

	return cmd
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n  ") + "\n"
}

// readerFor returns the command's stdin for a hidden terminal prompt, or the buffered reader
// once it may hold input read ahead by readLine.
func readerFor(cmd *cobra.Command, buffered *bufio.Reader) io.Reader {
	if buffered.Buffered() > 0 {
		return buffered
	}
	return cmd.InOrStdin()
}

func readLine(in *bufio.Reader, out io.Writer, prompt string) (string, error) {
	fmt.Fprint(out, prompt)
	line, err := in.ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("reading input: %w", err)
	}
	return strings.TrimSpace(line), nil
}
