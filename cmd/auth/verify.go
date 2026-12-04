package auth

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/EugenMayer/forgecli/internal/credentials"
	"github.com/EugenMayer/forgecli/internal/forge"
	"github.com/EugenMayer/forgecli/internal/marketplace"
	"github.com/EugenMayer/forgecli/internal/project"
	"github.com/EugenMayer/forgecli/internal/run"
)

// verify reports whether the account works. Failures are only reported, as the Forge CLI or a
// forgecli.yml may simply not be at hand.
func verify(ctx context.Context, out, errOut io.Writer, c credentials.Credentials) {
	if c.Kind == credentials.Marketplace {
		verifyMarketplace(ctx, out, errOut, c)
		return
	}
	r := &run.Runner{Out: out, Err: errOut}
	if _, err := forge.Installed(ctx, r); err != nil {
		fmt.Fprintf(errOut, "ℹ Forge account not checked: %v\n", err)
		return
	}
	who, err := forge.CLI{Runner: r, Env: append(environ(), c.Env()...)}.Whoami(ctx)
	if err != nil {
		fmt.Fprintf(errOut, "⚠ forge whoami failed with this account: %v\n", err)
		return
	}
	fmt.Fprintf(out, "✔ forge whoami: %s\n", who)
}

// verifyMarketplace reads the latest version of every app with a marketplace_key in the
// forgecli.yml of the current directory or the nearest parent directory that has one.
func verifyMarketplace(ctx context.Context, out, errOut io.Writer, c credentials.Credentials) {
	var p *project.Project
	path := ""
	if wd, err := os.Getwd(); err == nil {
		if path, err = project.Find(wd); err == nil {
			p, _ = project.Load(path)
		}
	}
	switch {
	case path == "":
		fmt.Fprintln(errOut, "ℹ Marketplace account not checked: there is no forgecli.yml in this directory or any parent directory.")
		return
	case p == nil:
		fmt.Fprintf(errOut, "ℹ Marketplace account not checked: %s could not be loaded.\n", path)
		return
	}
	client := &marketplace.Client{BaseURL: os.Getenv(marketplace.BaseURLEnv), Email: c.Email, APIToken: c.APIToken}
	apps := appsWithKey(p)
	if len(apps) == 0 {
		fmt.Fprintf(errOut, "ℹ Marketplace account not checked: no app in %s has a marketplace_key.\n", path)
		return
	}
	for _, a := range apps {
		v, err := client.Latest(ctx, a.MarketplaceKey)
		if err != nil {
			fmt.Fprintf(errOut, "⚠ %s (%s): %v\n", a.Name, a.MarketplaceKey, err)
			continue
		}
		fmt.Fprintf(out, "✔ %s (%s): latest Marketplace version %s (%s)\n", a.Name, a.MarketplaceKey, v.Name, v.Status)
	}
}

func appsWithKey(p *project.Project) []project.App {
	var apps []project.App
	for _, a := range p.Apps {
		if a.MarketplaceKey != "" {
			apps = append(apps, a)
		}
	}
	return apps
}

// environ returns the process environment without the Forge login variables, so the account
// being checked is the one the Forge CLI sees.
func environ() []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, credentials.Forge.EnvEmail+"=") || strings.HasPrefix(kv, credentials.Forge.EnvToken+"=") {
			continue
		}
		env = append(env, kv)
	}
	return env
}
