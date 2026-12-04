package release

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/EugenMayer/forgecli/internal/dotenv"
	"github.com/EugenMayer/forgecli/internal/forge"
	"github.com/EugenMayer/forgecli/internal/gitrepo"
	"github.com/EugenMayer/forgecli/internal/marketplace"
	"github.com/EugenMayer/forgecli/internal/project"
	"github.com/EugenMayer/forgecli/internal/run"
)

// clockSkew widens the window in which a deployment without build tag counts as the one just
// made, as its createdAt comes from Atlassian's clock.
const clockSkew = 2 * time.Minute

// DryRunMajor and DryRunVersion stand in for the Forge major and the Marketplace version in a
// dry run.
const (
	DryRunMajor   = "<major>"
	DryRunVersion = "<version>"
)

// MarketplaceEnvironment is the only Forge environment whose deployments become Marketplace
// versions.
const MarketplaceEnvironment = "production"

// defaultPollInterval is how often the Marketplace is asked for a new version.
const defaultPollInterval = 15 * time.Second

// Deployed is an app deployed to a tagged target.
type Deployed struct {
	App      project.App
	Target   Target
	BuildTag string
	Major    string
	// Version is the Marketplace version the deployment became, "" if unknown.
	Version string
	// Err is set when the deployment succeeded but its major version could not be determined.
	Err error
}

// Executor runs a plan.
type Executor struct {
	Runner *run.Runner
	Repo   gitrepo.Repo
	// Credentials are the FORGE_EMAIL/FORGE_API_TOKEN entries handed to forge commands only.
	Credentials []string
	// Marketplace reads the Marketplace version of production deployments; nil skips that.
	Marketplace *marketplace.Client
	// PollInterval is how often the Marketplace is asked for a new version; default 15s.
	PollInterval time.Duration
	Out          io.Writer
}

// SetsChangelog reports whether the release notes are written into the changelog of the new
// Marketplace version of a in t.
func (x *Executor) SetsChangelog(plan *Plan, a project.App, t Target) bool {
	return x.LooksUpVersion(a, t) && plan.Project.Marketplace.ReleaseNotes && strings.TrimSpace(plan.Notes) != ""
}

// LooksUpVersion reports whether the Marketplace version of a in t is read after deploying.
func (x *Executor) LooksUpVersion(a project.App, t Target) bool {
	return x.Marketplace != nil && t.Env.Tag && t.ForgeEnv == MarketplaceEnvironment && a.MarketplaceKey != ""
}

// Execute builds, deploys and upgrades every app in every target of plan, in order, and stops
// at the first failure. It returns the deployments to tagged targets that succeeded, also when
// it fails later, so what is live can still be tagged.
func (x *Executor) Execute(ctx context.Context, plan *Plan) ([]Deployed, error) {
	var deployed []Deployed
	for i, t := range plan.Targets {
		fmt.Fprintf(x.Out, "\n=== [%d/%d] %s: Forge environment %s", i+1, len(plan.Targets), t.Name, t.ForgeEnv)
		if t.Env.UpgradeEnabled() {
			fmt.Fprintf(x.Out, ", site %s", t.Site)
		}
		fmt.Fprintln(x.Out, " ===")

		env := dotenv.Merge(os.Environ(), t.Vars)
		if command := plan.Project.Build.Command; command != "" {
			c := run.Shell(command)
			c.Dir, c.Env = plan.Project.Dir, env
			if err := x.Runner.Run(ctx, c); err != nil {
				return deployed, fmt.Errorf("%s: build: %w", t.Name, err)
			}
		}

		for _, a := range plan.Apps {
			d, err := x.deployApp(ctx, plan, a, t, slices.Concat(env, x.Credentials))
			if err != nil {
				return deployed, fmt.Errorf("%s: %s: %w", t.Name, a.Name, err)
			}
			if t.Env.Tag {
				deployed = append(deployed, d)
			}
		}
	}
	return deployed, nil
}

func (x *Executor) deployApp(ctx context.Context, plan *Plan, a project.App, t Target, env []string) (Deployed, error) {
	cli := forge.CLI{Runner: x.Runner, Dir: plan.Project.Path(a.Path), Env: env}
	d := Deployed{App: a, Target: t, BuildTag: plan.BuildTag(a, t)}

	if d.BuildTag != "" {
		if err := cli.Build(ctx, d.BuildTag); err != nil {
			return d, err
		}
	}
	lookup := x.LooksUpVersion(a, t) && !x.Runner.DryRun
	var before marketplace.Version
	if lookup {
		var err error
		if before, err = x.Marketplace.Latest(ctx, a.MarketplaceKey); err != nil && !errors.Is(err, marketplace.ErrNoVersion) {
			fmt.Fprintf(x.Out, "⚠ %s: skipping the Marketplace version, reading the current one failed: %v\n", a.Name, err)
			lookup = false
		}
	}

	since := time.Now().Add(-clockSkew)
	if err := cli.Deploy(ctx, forge.DeployOptions{Environment: t.ForgeEnv, Approve: plan.Project.Deploy.Approve, Tag: d.BuildTag}); err != nil {
		return d, err
	}
	if t.Env.UpgradeEnabled() {
		if err := cli.Upgrade(ctx, t.Site, a.Product, t.ForgeEnv); err != nil {
			return d, err
		}
	}

	if !t.Env.Tag {
		return d, nil
	}
	if x.Runner.DryRun {
		d.Major = DryRunMajor
		if x.LooksUpVersion(a, t) {
			d.Version = DryRunVersion
		}
		return d, nil
	}
	list, err := cli.Deployments(ctx)
	if err == nil {
		var dep forge.Deployment
		if dep, err = forge.FindDeployment(list, t.ForgeEnv, d.BuildTag, since); err == nil {
			d.Major = dep.MajorVersion
			fmt.Fprintf(x.Out, "✔ %s deployed to %s as major version %s\n", a.Name, t.ForgeEnv, d.Major)
		}
	}
	d.Err = err

	if lookup {
		interval := x.PollInterval
		if interval <= 0 {
			interval = defaultPollInterval
		}
		wait := plan.Project.Marketplace.WaitDuration()
		fmt.Fprintf(x.Out, "… waiting up to %s for the Marketplace version of %s\n", wait, a.Name)
		if v, err := x.Marketplace.WaitForNew(ctx, a.MarketplaceKey, before, wait, interval); err != nil {
			fmt.Fprintf(x.Out, "⚠ %s: %v, the tag names the Forge major version only\n", a.Name, err)
		} else {
			d.Version = v.Name
			fmt.Fprintf(x.Out, "✔ %s is Marketplace version %s (%s)\n", a.Name, v.Name, v.Status)
			if x.SetsChangelog(plan, a, t) {
				x.setChangelog(ctx, plan, a, v)
			}
		}
	}
	return d, nil
}

// setChangelog writes the release notes into the changelog of version v. A failure is only
// reported: the app is deployed, and the notes are still kept in the git tag.
func (x *Executor) setChangelog(ctx context.Context, plan *Plan, a project.App, v marketplace.Version) {
	if err := x.Marketplace.SetChangelog(ctx, a.MarketplaceKey, v.BuildNumber, marketplace.ChangelogFromNotes(plan.Notes)); err != nil {
		fmt.Fprintf(x.Out, "⚠ %s: the release notes could not be set on Marketplace version %s, set them later with 'forgecli notes %s --app %s': %v\n",
			a.Name, v.Name, v.Name, a.Name, err)
		return
	}
	fmt.Fprintf(x.Out, "✔ %s: release notes set on Marketplace version %s\n", a.Name, v.Name)
}

// TagMessage is the annotation of a release tag: the notes, then what was released.
func TagMessage(plan *Plan, d Deployed) string {
	var b strings.Builder
	if plan.Notes != "" {
		b.WriteString(strings.TrimSpace(plan.Notes) + "\n\n")
	} else {
		fmt.Fprintf(&b, "Release %s-%d\n\n", plan.Date, plan.N)
	}
	fmt.Fprintf(&b, "app:               %s (%s)\n", d.App.Name, d.App.Product)
	fmt.Fprintf(&b, "environment:       %s (Forge %s)\n", d.Target.Name, d.Target.ForgeEnv)
	if d.Target.Env.UpgradeEnabled() {
		fmt.Fprintf(&b, "upgraded site:     %s\n", d.Target.Site)
	}
	if d.Version != "" {
		fmt.Fprintf(&b, "marketplace:       %s\n", d.Version)
	}
	fmt.Fprintf(&b, "forge major:       %s\n", d.Major)
	if d.BuildTag != "" {
		fmt.Fprintf(&b, "forge build tag:   %s\n", d.BuildTag)
	}
	fmt.Fprintf(&b, "commit:            %s\n", plan.Commit)
	return b.String()
}

// CreateTags tags HEAD for every deployment whose major version is known and returns the tags.
// Deployments without one are reported in the error, after the others are tagged.
func (x *Executor) CreateTags(ctx context.Context, plan *Plan, deployed []Deployed) ([]string, error) {
	var tags []string
	var errs []error
	for _, d := range deployed {
		if d.Err != nil {
			errs = append(errs, fmt.Errorf("%s in %s is deployed, but not tagged: its major version is unknown: %w", d.App.Name, d.Target.Name, d.Err))
			continue
		}
		tag := plan.GitTag(d.App, d.Target, d.Major, d.Version)
		if err := x.Repo.CreateTag(ctx, tag, TagMessage(plan, d)); err != nil {
			errs = append(errs, err)
			continue
		}
		tags = append(tags, tag)
	}
	return tags, errors.Join(errs...)
}
