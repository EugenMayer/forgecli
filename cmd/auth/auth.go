package auth

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/EugenMayer/forgecli/internal/credentials"
)

// NewCmd returns the 'auth' namespace command.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Manage the Atlassian accounts forgecli works with",
		Long: `Manage the Atlassian accounts forgecli works with. Atlassian issues separate tokens for them:

  forge        the account the Forge CLI deploys with (required for releases)
  marketplace  the account reading the apps' Marketplace versions (optional: tags then name the
               Marketplace version, e.g. jira/prod/v3.14.0)

Each kind keeps one account per alias, e.g. "default" for your own and "ci" for a shared one.
An account is looked up in this order:
  1. its environment variables, if both are set:
     forge: FORGE_EMAIL / FORGE_API_TOKEN
     marketplace: FORGECLI_MARKETPLACE_EMAIL / FORGECLI_MARKETPLACE_API_TOKEN
  2. the OS keyring (GNOME Keyring / KWallet, macOS Keychain, Windows Credential Manager)
  3. <kind>.<alias> in ~/.forgecli/config.yml`,
	}

	cmd.AddCommand(newLoginCmd(), newLogoutCmd(), newStatusCmd())

	return cmd
}

// kindNames are the valid kind arguments.
var kindNames = []string{credentials.Forge.Name, credentials.Marketplace.Name}

// kindArgs requires exactly one argument naming a kind.
func kindArgs(_ *cobra.Command, args []string) error {
	if len(args) != 1 {
		return errors.New("name the account kind: forge (the account that deploys) or marketplace (reads Marketplace versions)")
	}
	_, err := credentials.KindByName(args[0])
	return err
}

// kindArg returns the kind named by the command's only argument.
func kindArg(args []string) (*credentials.Kind, error) {
	return credentials.KindByName(args[0])
}

// aliasFlag returns --alias, or the default alias.
func aliasFlag(cmd *cobra.Command) (string, error) {
	alias, _ := cmd.Flags().GetString("alias")
	if alias == "" {
		alias = credentials.DefaultAlias
	}
	return alias, credentials.ValidateAlias(alias)
}
