package auth

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func newLogoutCmd() *cobra.Command {
	var all bool

	cmd := &cobra.Command{
		Use:       "logout <forge|marketplace>",
		Short:     "Remove an Atlassian account from the OS keyring",
		Long:      `Remove the account of --alias ("default" if omitted) of a kind from the OS keyring, or all its accounts with --all.`,
		Example:   "  forgecli auth logout forge\n  forgecli auth logout marketplace --all",
		Args:      kindArgs,
		ValidArgs: kindNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, err := kindArg(args)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if all {
				deleted, err := kind.DeleteAll()
				if err != nil {
					return err
				}
				if len(deleted) == 0 {
					fmt.Fprintf(out, "no %s accounts stored in the OS keyring\n", kind.Title)
				} else {
					fmt.Fprintf(out, "✔ %s accounts removed from the OS keyring: %s\n", kind.Title, strings.Join(deleted, ", "))
				}
				return nil
			}

			alias, err := aliasFlag(cmd)
			if err != nil {
				return err
			}
			deleted, err := kind.Delete(alias)
			if err != nil {
				return err
			}
			if deleted {
				fmt.Fprintf(out, "✔ %s account of alias %q removed from the OS keyring\n", kind.Title, alias)
			} else {
				fmt.Fprintf(out, "no %s account for alias %q stored in the OS keyring\n", kind.Title, alias)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&all, "all", false, "remove the accounts of all aliases")

	return cmd
}
