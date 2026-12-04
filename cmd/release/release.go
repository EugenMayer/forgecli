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

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/EugenMayer/forgecli/internal/credentials"
	"github.com/EugenMayer/forgecli/internal/forge"
	"github.com/EugenMayer/forgecli/internal/gitrepo"
	"github.com/EugenMayer/forgecli/internal/marketplace"
	"github.com/EugenMayer/forgecli/internal/project"
	rel "github.com/EugenMayer/forgecli/internal/release"
	"github.com/EugenMayer/forgecli/internal/run"
)

type options struct {
	projectPath string
	release     string
	apps        string
	notes       string
	notesFile   string
	yes         bool
	dryRun      bool
	allowDirty  bool
	push        bool
	noPush      bool
}

// NewCmd returns the 'release' command.
func NewCmd() *cobra.Command {
	o := &options{}

	cmd := &cobra.Command{
		Use:   "release",
		Short: "Build, deploy and upgrade the Forge apps in the environments of a release, then tag it",
		Long: `Releases the Forge apps of the repository as configured in forgecli.yml, found in the current
directory or the nearest parent.

A release deploys to its environments in order, e.g. dev, then beta, then prod, and stops at the
first failure. For each environment the build command runs once with the variables of the
environment's env file, then every app is deployed with 'forge deploy' and its installation on
the environment's site upgraded with 'forge install --upgrade'.

Environments with 'tag: true' get one annotated git tag per app, holding the Forge major version
the deployment created and the release notes. Forge assigns minor versions without reporting
them, so the tag names the major version only.

Without flags, forgecli asks which release and apps to deploy, for release notes, and for a
confirmation. In scripts and CI, pass --release and --yes.`,
		Example: `  forgecli release
  forgecli release --release prod --notes "Dark mode, fullscreen editing"
  forgecli release --release beta --apps jira --dry-run
  forgecli release --release prod --notes-file notes.md --yes --push`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runRelease(cmd, o)
		},
	}

	f := cmd.Flags()
	f.StringVar(&o.projectPath, "project", "", "path to forgecli.yml (default: found from the current directory upwards)")
	f.StringVarP(&o.release, "release", "r", "", "release to run, as named in forgecli.yml (asked for if omitted)")
	f.StringVar(&o.apps, "apps", "", "comma-separated apps to release, or all (asked for if omitted)")
	f.StringVar(&o.notes, "notes", "", "release notes, stored in the git tags")
	f.StringVar(&o.notesFile, "notes-file", "", "read the release notes from a file")
	f.BoolVarP(&o.yes, "yes", "y", false, "do not ask for confirmation")
	f.BoolVar(&o.dryRun, "dry-run", false, "print the commands that would change something instead of running them")
	f.BoolVar(&o.allowDirty, "allow-dirty", false, "allow uncommitted changes, for releases without tagged environments")
	f.BoolVar(&o.push, "push", false, "push the tags without asking")
	f.BoolVar(&o.noPush, "no-push", false, "do not push the tags")
	cmd.MarkFlagsMutuallyExclusive("notes", "notes-file")
	cmd.MarkFlagsMutuallyExclusive("push", "no-push")

	return cmd
}

func runRelease(cmd *cobra.Command, o *options) error {
	ctx := cmd.Context()
	out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
	interactive := isTerminal(cmd.InOrStdin())
	runner := &run.Runner{DryRun: o.dryRun, Out: out, Err: errOut}

	p, err := loadProject(o.projectPath)
	if err != nil {
		return err
	}
	release, err := chooseRelease(p, o.release, interactive)
	if err != nil {
		return err
	}
	apps, err := chooseApps(p, o.apps, interactive)
	if err != nil {
		return err
	}

	repo := gitrepo.Repo{Runner: runner, Dir: p.Dir}
	commit, err := repo.Commit(ctx, "HEAD", false)
	if err != nil {
		return fmt.Errorf("%s is not inside a git repository with commits: %w", p.Dir, err)
	}
	shortCommit, err := repo.Commit(ctx, "HEAD", true)
	if err != nil {
		return err
	}
	branch, err := repo.Branch(ctx)
	if err != nil {
		return err
	}

	notes, err := readNotes(o)
	if err != nil {
		return err
	}
	plan, err := rel.NewPlan(ctx, repo, rel.Options{
		Project: p, Release: release, Apps: apps, Notes: notes,
		Now: time.Now(), Commit: commit, ShortCommit: shortCommit,
	})
	if err != nil {
		return err
	}

	if err := checkWorkingTree(ctx, repo, plan, branch, commit, o.allowDirty); err != nil {
		return err
	}
	if plan.Notes == "" && interactive {
		if plan.Notes, err = askNotes(plan.RequiresNotes()); err != nil {
			return err
		}
	}
	if plan.Notes == "" && plan.RequiresNotes() {
		return errors.New("this release requires release notes: pass --notes or --notes-file")
	}

	creds, err := resolveCredentials(cmd, interactive)
	if err != nil {
		if !o.dryRun {
			return err
		}
		fmt.Fprintf(errOut, "⚠ dry run without credentials: %v\n", err)
	}
	if err := checkForge(ctx, runner, p, creds, o.dryRun, errOut); err != nil {
		return err
	}

	x := &rel.Executor{Runner: runner, Repo: repo, Credentials: creds.Env(), Out: out}
	x.Marketplace = marketplaceClient(cmd, plan, errOut)

	printPlan(out, plan, branch, creds, x)
	if !o.yes {
		if !interactive {
			return errors.New("not running in a terminal: pass --yes to release without confirmation")
		}
		ok, err := confirm(fmt.Sprintf("Release %s to %s", appNames(apps), strings.Join(release.Environments, " → ")))
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintln(out, "aborted, nothing was deployed")
			return nil
		}
	}

	deployed, execErr := x.Execute(ctx, plan)
	tags, tagErr := x.CreateTags(ctx, plan, deployed)
	pushErr := pushTags(ctx, out, repo, p, tags, o, interactive)

	fmt.Fprintln(out)
	switch {
	case execErr != nil && len(tags) > 0:
		fmt.Fprintf(errOut, "✘ release %s failed, the deployments before the failure are tagged:\n", release.Name)
	case execErr != nil:
		// the error itself is printed by cobra
	case o.dryRun:
		fmt.Fprintf(out, "✔ dry run of release %s finished, nothing was changed\n", release.Name)
	default:
		fmt.Fprintf(out, "✔ release %s finished\n", release.Name)
	}
	for _, t := range tags {
		fmt.Fprintf(out, "  tag %s\n", t)
	}
	return errors.Join(execErr, tagErr, pushErr)
}

func loadProject(path string) (*project.Project, error) {
	if path == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		if path, err = project.Find(wd); err != nil {
			return nil, err
		}
	}
	return project.Load(path)
}

func chooseRelease(p *project.Project, name string, interactive bool) (project.Release, error) {
	if name != "" {
		r, ok := p.Release(name)
		if !ok {
			return project.Release{}, fmt.Errorf("unknown release %q, known: %s", name, strings.Join(releaseNames(p), ", "))
		}
		return r, nil
	}
	if len(p.Releases) == 1 {
		return p.Releases[0], nil
	}
	if !interactive {
		return project.Release{}, fmt.Errorf("not running in a terminal: choose a release with --release (%s)", strings.Join(releaseNames(p), ", "))
	}
	return selectRelease(p.Releases)
}

func releaseNames(p *project.Project) []string {
	names := make([]string, len(p.Releases))
	for i, r := range p.Releases {
		names[i] = r.Name
	}
	return names
}

func chooseApps(p *project.Project, flag string, interactive bool) ([]project.App, error) {
	switch {
	case flag == "all" || (flag == "" && len(p.Apps) == 1):
		return p.Apps, nil
	case flag == "" && !interactive:
		return nil, errors.New("not running in a terminal: choose the apps with --apps (comma-separated, or all)")
	case flag == "":
		return selectApps(p.Apps)
	}
	var apps []project.App
	for _, name := range strings.Split(flag, ",") {
		a, ok := p.App(strings.TrimSpace(name))
		if !ok {
			return nil, fmt.Errorf("unknown app %q in --apps, known: %s", name, appNames(p.Apps))
		}
		if !slices.Contains(apps, a) {
			apps = append(apps, a)
		}
	}
	return apps, nil
}

func appNames(apps []project.App) string {
	names := make([]string, len(apps))
	for i, a := range apps {
		names[i] = a.Name
	}
	return strings.Join(names, ", ")
}

func readNotes(o *options) (string, error) {
	if o.notesFile == "" {
		return strings.TrimSpace(o.notes), nil
	}
	data, err := os.ReadFile(o.notesFile)
	if err != nil {
		return "", fmt.Errorf("reading release notes: %w", err)
	}
	return strings.TrimSpace(string(data)), nil
}

// checkWorkingTree refuses releases that could not be traced back to a commit: uncommitted
// changes (unless allowed for untagged releases), and the wrong or an outdated branch where an
// environment requires one.
func checkWorkingTree(ctx context.Context, repo gitrepo.Repo, plan *rel.Plan, branch, commit string, allowDirty bool) error {
	status, err := repo.Status(ctx)
	if err != nil {
		return err
	}
	if status != "" {
		switch {
		case !allowDirty:
			return fmt.Errorf("the working tree has uncommitted changes, commit or stash them (or pass --allow-dirty):\n%s", status)
		case plan.Tagging():
			return errors.New("--allow-dirty is refused for releases with tagged environments: the tags would not match what was deployed")
		}
	}

	remote := plan.Project.Git.Remote
	checked := map[string]bool{}
	for _, t := range plan.Targets {
		required := t.Env.RequireBranch
		if required == "" || checked[required] {
			continue
		}
		checked[required] = true
		if branch != required {
			return fmt.Errorf("environment %s is only released from branch %s, you are on %q", t.Name, required, branch)
		}
		if err := repo.Fetch(ctx, remote, required); err != nil {
			return err
		}
		upstream, err := repo.Commit(ctx, remote+"/"+required, false)
		if err != nil {
			return err
		}
		if upstream != commit {
			return fmt.Errorf("environment %s requires %s to be level with %s/%s: push or pull first", t.Name, required, remote, required)
		}
	}
	return nil
}

func resolveCredentials(cmd *cobra.Command, interactive bool) (credentials.Credentials, error) {
	cfgPath, _ := cmd.Flags().GetString("config")
	alias, _ := cmd.Flags().GetString("alias")
	req := credentials.Request{ConfigPath: cfgPath, Alias: alias}
	if interactive {
		req.Ask = selectAlias
	}
	return credentials.Forge.Resolve(cmd.Context(), req, cmd.ErrOrStderr())
}

// marketplaceClient returns a client for the Marketplace account, or nil if the release creates
// no Marketplace version worth looking up or there is no account; tags then name the major only.
func marketplaceClient(cmd *cobra.Command, plan *rel.Plan, errOut io.Writer) *marketplace.Client {
	var keys []string
	for _, t := range plan.Targets {
		for _, a := range plan.Apps {
			if t.Env.Tag && t.ForgeEnv == rel.MarketplaceEnvironment && a.MarketplaceKey != "" && !slices.Contains(keys, a.MarketplaceKey) {
				keys = append(keys, a.MarketplaceKey)
			}
		}
	}
	if len(keys) == 0 {
		return nil
	}
	without := "tags name the Forge major version only"
	if plan.Project.Marketplace.ReleaseNotes {
		without += " and the release notes are not set on Marketplace"
	}
	cfgPath, _ := cmd.Flags().GetString("config")
	alias, _ := cmd.Flags().GetString("alias")
	c, err := credentials.Marketplace.Resolve(cmd.Context(), credentials.Request{ConfigPath: cfgPath, Alias: alias}, errOut)
	switch {
	case errors.Is(err, credentials.ErrNoCredentials):
		fmt.Fprintf(errOut, "ℹ no Marketplace account, so %s. Add one with '%s'.\n", without, credentials.Marketplace.LoginCommand(""))
		return nil
	case err != nil:
		fmt.Fprintf(errOut, "⚠ Marketplace account unusable, %s: %v\n", without, err)
		return nil
	}
	client := &marketplace.Client{BaseURL: os.Getenv(marketplace.BaseURLEnv), Email: c.Email, APIToken: c.APIToken}
	for _, key := range keys {
		if _, err := client.Latest(cmd.Context(), key); err != nil && !errors.Is(err, marketplace.ErrNoVersion) {
			fmt.Fprintf(errOut, "⚠ the Marketplace account %s does not work, %s: %v\n", c.Email, without, err)
			return nil
		}
	}
	return client
}

// checkForge makes sure the Forge CLI runs and accepts the account before anything is built.
// A dry run only warns.
func checkForge(ctx context.Context, r *run.Runner, p *project.Project, creds credentials.Credentials, dryRun bool, errOut io.Writer) error {
	fail := func(err error) error {
		if dryRun {
			fmt.Fprintf(errOut, "⚠ %v\n", err)
			return nil
		}
		return err
	}
	if _, err := forge.Installed(ctx, r); err != nil {
		return fail(err)
	}
	if creds.APIToken == "" {
		return nil
	}
	cli := forge.CLI{Runner: r, Dir: p.Path(p.Apps[0].Path), Env: append(os.Environ(), creds.Env()...)}
	if _, err := cli.Whoami(ctx); err != nil {
		return fail(fmt.Errorf("the Forge CLI does not accept the account %s (from %s): %w", creds.Email, creds.Where(), err))
	}
	return nil
}

func printPlan(out io.Writer, plan *rel.Plan, branch string, creds credentials.Credentials, x *rel.Executor) {
	fmt.Fprintf(out, "\nRelease %s: %s\n", plan.Release.Name, strings.Join(plan.Release.Environments, " → "))
	apps := make([]string, len(plan.Apps))
	for i, a := range plan.Apps {
		apps[i] = fmt.Sprintf("%s (%s)", a.Name, a.Product)
	}
	fmt.Fprintf(out, "  apps:     %s\n", strings.Join(apps, ", "))
	if branch == "" {
		branch = "detached HEAD"
	}
	fmt.Fprintf(out, "  commit:   %s on %s\n", plan.ShortCommit, branch)
	if creds.Email != "" {
		fmt.Fprintf(out, "  account:  %s from %s\n", creds.Email, creds.Where())
	}
	if x.Marketplace != nil {
		fmt.Fprintf(out, "  market:   %s reads the Marketplace versions\n", x.Marketplace.Email)
	}
	for _, t := range plan.Targets {
		line := fmt.Sprintf("  %-9s Forge %s", t.Name+":", t.ForgeEnv)
		if t.Env.UpgradeEnabled() {
			line += ", upgrades " + t.Site
		}
		fmt.Fprintln(out, line)
		for _, a := range plan.Apps {
			if bt := plan.BuildTag(a, t); bt != "" {
				fmt.Fprintf(out, "            %s: forge build tag %s\n", a.Name, bt)
			}
			if t.Env.Tag {
				if x.LooksUpVersion(a, t) {
					fmt.Fprintf(out, "            %s: git tag %s (if the Marketplace version shows up, else %s)\n", a.Name,
						plan.GitTag(a, t, rel.DryRunMajor, rel.DryRunVersion), plan.GitTag(a, t, rel.DryRunMajor, ""))
				} else {
					fmt.Fprintf(out, "            %s: git tag %s\n", a.Name, plan.GitTag(a, t, rel.DryRunMajor, ""))
				}
				if x.SetsChangelog(plan, a, t) {
					fmt.Fprintf(out, "            %s: release notes set on the new Marketplace version\n", a.Name)
				}
			}
		}
	}
	if plan.Notes != "" {
		fmt.Fprintf(out, "  notes:    %s\n", strings.ReplaceAll(plan.Notes, "\n", "\n            "))
	}
	fmt.Fprintln(out)
}

func pushTags(ctx context.Context, out io.Writer, repo gitrepo.Repo, p *project.Project, tags []string, o *options, interactive bool) error {
	if len(tags) == 0 {
		return nil
	}
	push := o.push || p.Tag.Push == "always"
	switch {
	case o.noPush || (!o.push && p.Tag.Push == "never"):
		push = false
	case !push && interactive && !o.dryRun:
		var err error
		if push, err = confirm(fmt.Sprintf("Push %d tag(s) to %s", len(tags), p.Git.Remote)); err != nil {
			return err
		}
	}
	if !push {
		fmt.Fprintf(out, "ℹ tags not pushed, push them with: git push %s %s\n", p.Git.Remote, strings.Join(tags, " "))
		return nil
	}
	return repo.PushTags(ctx, p.Git.Remote, tags)
}

func isTerminal(in io.Reader) bool {
	f, ok := in.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}
