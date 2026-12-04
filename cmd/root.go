package cmd

import (
	"runtime/debug"

	"github.com/spf13/cobra"

	"github.com/EugenMayer/forgecli/cmd/auth"
	debugcmd "github.com/EugenMayer/forgecli/cmd/debug"
	"github.com/EugenMayer/forgecli/cmd/release"
)

// Set via -ldflags at build time (Makefile, releases).
var (
	version = "dev"
	commit  = "none"
)

// versionString returns the version and commit. Builds without ldflags, such as
// `go install github.com/EugenMayer/forgecli@v1.2.3`, fall back to the build info Go embeds.
func versionString() string {
	v, c := version, commit
	if info, ok := debug.ReadBuildInfo(); ok {
		if v == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			v = info.Main.Version
		}
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && c == "none" {
				c = s.Value[:min(7, len(s.Value))]
			}
		}
	}
	return v + " (" + c + ")"
}

var rootCmd = &cobra.Command{
	Use:           "forgecli",
	Short:         "Release automation for Atlassian Forge apps",
	Version:       versionString(),
	SilenceUsage:  true,
	SilenceErrors: false,
}

func init() {
	rootCmd.PersistentFlags().String("config", "", "path to the user config file (default ~/.forgecli/config.yml)")
	rootCmd.PersistentFlags().String("alias", "", "credentials alias to use, e.g. the Atlassian account (default: the only or the \"default\" alias, for auth login/logout: \"default\")")

	rootCmd.AddCommand(auth.NewCmd(), release.NewCmd(), debugcmd.NewCmd())
}

// Execute runs the root command.
func Execute() error {
	return rootCmd.Execute()
}
