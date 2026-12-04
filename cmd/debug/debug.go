// Package debug holds hidden commands for checking assumptions about Atlassian APIs against a real account.
package debug

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/EugenMayer/forgecli/internal/credentials"
	"github.com/EugenMayer/forgecli/internal/marketplace"
	"github.com/EugenMayer/forgecli/internal/project"
)

// NewCmd returns the hidden "debug" command.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "debug",
		Short:  "Diagnostics for the APIs forgecli uses",
		Hidden: true,
	}
	cmd.AddCommand(newChangelogCmd())
	return cmd
}

func newChangelogCmd() *cobra.Command {
	var keys []string
	cmd := &cobra.Command{
		Use:   "marketplace-changelog",
		Short: "Write the changelog of each app's latest Marketplace version back unchanged",
		Long: `Reads the latest Marketplace version of each app and writes its changelog back as it is, the way a
release with marketplace.release_notes sets new notes. Nothing visible changes; it shows whether the
account may update versions and whether the API accepts the request.

Without --key the marketplace_key of every app in forgecli.yml is used.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			out := cmd.OutOrStdout()
			configPath, _ := cmd.Flags().GetString("config")
			alias, _ := cmd.Flags().GetString("alias")
			creds, err := credentials.Marketplace.Resolve(ctx, credentials.Request{ConfigPath: configPath, Alias: alias}, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "account: %s\n", creds.Where())
			client := &marketplace.Client{BaseURL: os.Getenv(marketplace.BaseURLEnv), Email: creds.Email, APIToken: creds.APIToken}

			if len(keys) == 0 {
				keys = keysFromProject()
			}
			if len(keys) == 0 {
				return errors.New("no app key: pass --key <app key>, or run inside a repository whose forgecli.yml has marketplace_key entries")
			}
			failed := false
			for _, key := range keys {
				fmt.Fprintf(out, "\n━━━ %s ━━━\n", key)
				v, err := client.Latest(ctx, key)
				if err != nil {
					fmt.Fprintf(out, "✘ reading the latest version: %v\n", err)
					failed = true
					continue
				}
				cl, err := client.Changelog(ctx, key, v.BuildNumber)
				if err != nil {
					fmt.Fprintf(out, "✘ reading the changelog of %s: %v\n", v.Name, err)
					failed = true
					continue
				}
				fmt.Fprintf(out, "version %s (build %d, %s)\n  summary: %q\n  notes:   %q\n", v.Name, v.BuildNumber, v.Status, cl.ReleaseSummary, cl.ReleaseNotes)
				if err := client.SetChangelog(ctx, key, v.BuildNumber, cl); err != nil {
					fmt.Fprintf(out, "✘ writing it back: %v\n", err)
					failed = true
					continue
				}
				after, err := client.Changelog(ctx, key, v.BuildNumber)
				switch {
				case err != nil:
					fmt.Fprintf(out, "⚠ written, but reading it again failed: %v\n", err)
				case after != cl:
					fmt.Fprintf(out, "⚠ written, but it reads back differently: summary %q, notes %q\n", after.ReleaseSummary, after.ReleaseNotes)
				default:
					fmt.Fprintln(out, "✔ written back unchanged and read back identical")
				}
			}
			if failed {
				return errors.New("at least one app failed, see above")
			}
			return nil
		},
	}
	cmd.Flags().StringSliceVar(&keys, "key", nil, "Marketplace app key(s) (default: marketplace_key of the apps in forgecli.yml)")
	return cmd
}

func keysFromProject() []string {
	wd, err := os.Getwd()
	if err != nil {
		return nil
	}
	path, err := project.Find(wd)
	if err != nil {
		return nil
	}
	p, err := project.Load(path)
	if err != nil {
		return nil
	}
	var keys []string
	for _, a := range p.Apps {
		if a.MarketplaceKey != "" {
			keys = append(keys, a.MarketplaceKey)
		}
	}
	return keys
}
