package auth

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/EugenMayer/ghcli/pkg/keychain"
	"github.com/EugenMayer/ghcli/pkg/keychain/keychaincmd"
	"github.com/spf13/cobra"

	"github.com/EugenMayer/forgecli/internal/credentials"
)

func newStatusCmd() *cobra.Command {
	var noVerify bool

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the stored accounts of both kinds, which ones are used, and whether they work",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
			cfgPath, _ := cmd.Flags().GetString("config")
			aliasArg, _ := cmd.Flags().GetString("alias")

			if backend, err := credentials.KeyringBackend(ctx); err != nil {
				fmt.Fprintf(out, "keyring: unavailable: %s\n", keychain.UnavailableReason(err))
			} else {
				fmt.Fprintf(out, "keyring: %s\n", backend)
			}

			var forgeErr error
			for _, kind := range credentials.Kinds {
				fmt.Fprintf(out, "\n%s:\n", kind.Title)
				used, err := kind.Resolve(ctx, credentials.Request{ConfigPath: cfgPath, Alias: aliasArg}, errOut)
				printAccounts(ctx, out, kind, cfgPath, used, err)
				switch {
				case err != nil && kind == credentials.Forge:
					forgeErr = err
					fmt.Fprintf(out, "  %v\n", err)
				case errors.Is(err, credentials.ErrNoCredentials):
					fmt.Fprintf(out, "  none: release tags name the Forge major version only ('%s' to add one)\n", kind.LoginCommand(""))
				case err != nil:
					fmt.Fprintf(out, "  %v\n", err)
				default:
					fmt.Fprintf(out, "  used: %s from %s", used.Email, used.Where())
					if used.Reason != "" {
						fmt.Fprintf(out, " (%s)", used.Reason)
					}
					fmt.Fprintln(out)
					if !noVerify {
						verify(ctx, out, errOut, used)
					}
				}
			}
			return forgeErr
		},
	}

	cmd.Flags().BoolVar(&noVerify, "no-verify", false, "do not check the used accounts")

	return cmd
}

func printAccounts(ctx context.Context, out io.Writer, kind *credentials.Kind, cfgPath string, used credentials.Credentials, usedErr error) {
	aliases, err := kind.Aliases(cfgPath)
	if err != nil {
		fmt.Fprintf(out, "  %v\n", err)
		return
	}
	for _, alias := range aliases {
		marker := " "
		if usedErr == nil && used.Source != credentials.SourceEnv && alias == used.Alias {
			marker = "›"
		}
		c, err := kind.ResolveAlias(ctx, cfgPath, alias)
		if err != nil {
			fmt.Fprintf(out, "%s %-12s %v\n", marker, alias, err)
			continue
		}
		fmt.Fprintf(out, "%s %-12s %s, token %s, from %s\n", marker, alias, c.Email, keychaincmd.Mask(c.APIToken), c.Where())
	}
}
