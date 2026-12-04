// Package project reads forgecli.yml, the release configuration of a repository holding one or
// more Forge apps.
package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// FileName is the project config looked up from the current directory upwards.
const FileName = "forgecli.yml"

const (
	DefaultTagFormat      = "{app}/{env}/v{major}-{date}-{n}"
	DefaultBuildTagFormat = "{date}-{time}-{commit}"
	DefaultRemote         = "origin"

	DefaultMarketplaceTagFormat = "{app}/{env}/v{version}"
	DefaultMarketplaceWait      = 5 * time.Minute
)

// Project mirrors forgecli.yml.
type Project struct {
	// Dir is the directory holding forgecli.yml; relative paths are resolved against it.
	Dir string `yaml:"-"`

	Apps         []App                  `yaml:"apps"`
	Build        Build                  `yaml:"build"`
	Environments map[string]Environment `yaml:"environments"`
	Releases     []Release              `yaml:"releases"`
	Deploy       Deploy                 `yaml:"deploy"`
	Tag          Tag                    `yaml:"tag"`
	Git          Git                    `yaml:"git"`
	Marketplace  Marketplace            `yaml:"marketplace"`
}

// App is one Forge app of the repository.
type App struct {
	Name string `yaml:"name"`
	// Path is the app root holding manifest.yml.
	Path string `yaml:"path"`
	// Product is passed to 'forge install --product', e.g. Jira or Confluence.
	Product string `yaml:"product"`
	// MarketplaceKey is the app key of the Marketplace listing (not the numeric listing id). With
	// it and a Marketplace account, production releases are tagged with the Marketplace version.
	MarketplaceKey string `yaml:"marketplace_key"`
}

// Build is the command preparing all apps for a deployment, run once per environment with that
// environment's variables.
type Build struct {
	Command string `yaml:"command"`
}

// Environment is a deployment target.
type Environment struct {
	// EnvFile holds the variables of the environment, used by Build and every forge command on top
	// of the process environment, winning over it. Optional.
	EnvFile string `yaml:"env_file"`
	// ForgeEnvironment is the Forge environment; default: FORGE_ENVIRONMENT from EnvFile, else
	// from the process environment.
	ForgeEnvironment string `yaml:"forge_environment"`
	// Site is the site whose installation is upgraded; default: FORGE_INSTANCE_URL from EnvFile,
	// else from the process environment.
	Site string `yaml:"site"`
	// Upgrade upgrades the installation on Site after deploying; default true.
	Upgrade *bool `yaml:"upgrade"`
	// Tag creates a git tag per app after deploying, holding the Forge major version.
	Tag bool `yaml:"tag"`
	// ForgeBuildTag deploys a tagged 'forge build', so the deployment can be matched exactly. Not
	// possible for apps whose manifest.yml uses environment variables.
	ForgeBuildTag bool `yaml:"forge_build_tag"`
	// RequireNotes refuses a release without release notes.
	RequireNotes bool `yaml:"require_notes"`
	// RequireBranch only allows releasing from this branch, level with its remote.
	RequireBranch string `yaml:"require_branch"`
}

// UpgradeEnabled reports whether the installation on the site is upgraded.
func (e Environment) UpgradeEnabled() bool { return e.Upgrade == nil || *e.Upgrade }

// Release is a choice offered by 'forgecli release': environments deployed in order.
type Release struct {
	Name         string   `yaml:"name"`
	Description  string   `yaml:"description"`
	Environments []string `yaml:"environments"`
}

// Deploy configures 'forge deploy'.
type Deploy struct {
	// Approve lists validation rules approved non-interactively, e.g. MAJOR_VERSION_RULE.
	Approve []string `yaml:"approve"`
}

// Tag configures the git tags and Forge build tags.
type Tag struct {
	// Format of the git tags, see Placeholders. Default DefaultTagFormat.
	Format string `yaml:"format"`
	// BuildFormat of the Forge build tags; {major} is unknown before deploying, and {n} only
	// counts git tags, so a retried release needs {time} to get a fresh build tag. Default
	// DefaultBuildTagFormat.
	BuildFormat string `yaml:"forge_build_format"`
	// MarketplaceFormat replaces Format for deployments whose Marketplace version is known.
	// Default DefaultMarketplaceTagFormat.
	MarketplaceFormat string `yaml:"marketplace_format"`
	// Push is ask (default), always or never.
	Push string `yaml:"push"`
}

// Marketplace configures the Marketplace version lookup.
type Marketplace struct {
	// Wait is how long to wait for the Marketplace version of a production deployment, e.g. "5m".
	// Default DefaultMarketplaceWait.
	Wait string `yaml:"wait"`
	// ReleaseNotes writes the release notes into the changelog of each new Marketplace version,
	// replacing the generic text Forge sets.
	ReleaseNotes bool `yaml:"release_notes"`
}

// WaitDuration returns Wait as a duration.
func (m Marketplace) WaitDuration() time.Duration {
	d, err := time.ParseDuration(m.Wait)
	if err != nil || d <= 0 {
		return DefaultMarketplaceWait
	}
	return d
}

// Git configures the repository.
type Git struct {
	// Remote is checked by RequireBranch and receives the tags. Default DefaultRemote.
	Remote string `yaml:"remote"`
}

// manifestVarRe matches a variable in manifest.yml, e.g. ${BACKEND_URL}.
var manifestVarRe = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*\}`)

// checkBuildTags refuses forge_build_tag for apps whose manifest.yml uses environment variables,
// which 'forge build' rejects ("Manifest environment variables are not supported for builds")
// while 'forge deploy' without a build tag resolves them.
func (p *Project) checkBuildTags() []error {
	var envs []string
	for name, e := range p.Environments {
		if e.ForgeBuildTag {
			envs = append(envs, name)
		}
	}
	if len(envs) == 0 {
		return nil
	}
	slices.Sort(envs)
	var errs []error
	for _, a := range p.Apps {
		data, err := os.ReadFile(filepath.Join(p.Path(a.Path), "manifest.yml"))
		if err != nil {
			continue
		}
		var vars []string
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			for _, v := range manifestVarRe.FindAllString(line, -1) {
				if !slices.Contains(vars, v) {
					vars = append(vars, v)
				}
			}
		}
		if len(vars) > 0 {
			errs = append(errs, fmt.Errorf("apps.%s: manifest.yml uses environment variables (%s), which forge build does not support: turn off forge_build_tag in %s",
				a.Name, strings.Join(vars, ", "), strings.Join(envs, ", ")))
		}
	}
	return errs
}

// Placeholders are replaced in tag formats: {app}, {env}, {forge_env}, {major} (Forge major
// version), {version} (Marketplace version, tag.marketplace_format only), {date} (YYYYMMDD),
// {time} (HHMMSS, UTC like {date}), {n} (counter making a git tag unique per day), {commit} (short).
var Placeholders = []string{"app", "env", "forge_env", "major", "version", "date", "time", "n", "commit"}

// Find returns the path of forgecli.yml in dir or the nearest parent directory.
func Find(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		path := filepath.Join(dir, FileName)
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no %s found in this directory or any parent, see 'forgecli release --help'", FileName)
		}
		dir = parent
	}
}

// Load reads and validates the project config at path, applying defaults.
func Load(path string) (*Project, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var p Project
	if err := yaml.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	p.Dir = filepath.Dir(abs)
	p.applyDefaults()
	if err := p.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &p, nil
}

func (p *Project) applyDefaults() {
	if p.Tag.Format == "" {
		p.Tag.Format = DefaultTagFormat
	}
	if p.Tag.BuildFormat == "" {
		p.Tag.BuildFormat = DefaultBuildTagFormat
	}
	if p.Tag.MarketplaceFormat == "" {
		p.Tag.MarketplaceFormat = DefaultMarketplaceTagFormat
	}
	if p.Tag.Push == "" {
		p.Tag.Push = "ask"
	}
	if p.Git.Remote == "" {
		p.Git.Remote = DefaultRemote
	}
}

var (
	nameRe        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	placeholderRe = regexp.MustCompile(`\{([^}]*)\}`)
)

func (p *Project) validate() error {
	var errs []error
	if len(p.Apps) == 0 {
		errs = append(errs, errors.New("apps: at least one app is required"))
	}
	seen := map[string]bool{}
	for i, a := range p.Apps {
		switch {
		case !nameRe.MatchString(a.Name):
			errs = append(errs, fmt.Errorf("apps[%d]: invalid name %q", i, a.Name))
		case seen[a.Name]:
			errs = append(errs, fmt.Errorf("apps[%d]: duplicate name %q", i, a.Name))
		}
		seen[a.Name] = true
		if a.Path == "" {
			errs = append(errs, fmt.Errorf("apps.%s: path is required", a.Name))
		} else if _, err := os.Stat(filepath.Join(p.Path(a.Path), "manifest.yml")); err != nil {
			errs = append(errs, fmt.Errorf("apps.%s: no manifest.yml in %s", a.Name, a.Path))
		}
		if a.Product == "" {
			errs = append(errs, fmt.Errorf("apps.%s: product is required, e.g. Jira or Confluence", a.Name))
		}
	}

	if len(p.Environments) == 0 {
		errs = append(errs, errors.New("environments: at least one environment is required"))
	}
	for name := range p.Environments {
		if !nameRe.MatchString(name) {
			errs = append(errs, fmt.Errorf("environments: invalid name %q", name))
		}
	}

	errs = append(errs, p.checkBuildTags()...)

	if len(p.Releases) == 0 {
		errs = append(errs, errors.New("releases: at least one release is required"))
	}
	releaseNames := map[string]bool{}
	for i, r := range p.Releases {
		if !nameRe.MatchString(r.Name) || releaseNames[r.Name] {
			errs = append(errs, fmt.Errorf("releases[%d]: invalid or duplicate name %q", i, r.Name))
		}
		releaseNames[r.Name] = true
		if len(r.Environments) == 0 {
			errs = append(errs, fmt.Errorf("releases.%s: environments must not be empty", r.Name))
		}
		for _, env := range r.Environments {
			if _, ok := p.Environments[env]; !ok {
				errs = append(errs, fmt.Errorf("releases.%s: unknown environment %q", r.Name, env))
			}
		}
	}

	formats := map[string]string{"tag.format": p.Tag.Format, "tag.forge_build_format": p.Tag.BuildFormat, "tag.marketplace_format": p.Tag.MarketplaceFormat}
	for field, format := range formats {
		for _, m := range placeholderRe.FindAllStringSubmatch(format, -1) {
			if !slices.Contains(Placeholders, m[1]) {
				errs = append(errs, fmt.Errorf("%s: unknown placeholder {%s}, known: %s", field, m[1], strings.Join(Placeholders, ", ")))
			}
		}
	}
	if !strings.Contains(p.Tag.Format, "{n}") {
		errs = append(errs, errors.New("tag.format: {n} is required, it keeps tags unique"))
	}
	if strings.Contains(p.Tag.BuildFormat, "{major}") || strings.Contains(p.Tag.BuildFormat, "{version}") {
		errs = append(errs, errors.New("tag.forge_build_format: {major} and {version} are unknown before deploying"))
	}
	if strings.Contains(p.Tag.Format, "{version}") {
		errs = append(errs, errors.New("tag.format: {version} is only known with a Marketplace account, use it in tag.marketplace_format"))
	}
	if !strings.Contains(p.Tag.MarketplaceFormat, "{version}") {
		errs = append(errs, errors.New("tag.marketplace_format: {version} is required"))
	}
	if len(p.Apps) > 1 {
		for _, field := range []string{"tag.format", "tag.marketplace_format"} {
			if !strings.Contains(formats[field], "{app}") {
				errs = append(errs, fmt.Errorf("%s: {app} is required with several apps", field))
			}
		}
	}
	if p.Marketplace.Wait != "" {
		if d, err := time.ParseDuration(p.Marketplace.Wait); err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("marketplace.wait: %q is not a duration like 5m", p.Marketplace.Wait))
		}
	}
	if !slices.Contains([]string{"ask", "always", "never"}, p.Tag.Push) {
		errs = append(errs, fmt.Errorf("tag.push: %q is not one of ask, always, never", p.Tag.Push))
	}
	return errors.Join(errs...)
}

// Path resolves a path from forgecli.yml against the project directory.
func (p *Project) Path(rel string) string {
	if filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(p.Dir, rel)
}

// App returns the app called name.
func (p *Project) App(name string) (App, bool) {
	i := slices.IndexFunc(p.Apps, func(a App) bool { return a.Name == name })
	if i < 0 {
		return App{}, false
	}
	return p.Apps[i], true
}

// Release returns the release called name.
func (p *Project) Release(name string) (Release, bool) {
	i := slices.IndexFunc(p.Releases, func(r Release) bool { return r.Name == name })
	if i < 0 {
		return Release{}, false
	}
	return p.Releases[i], true
}

// Render replaces the placeholders in format with vars; placeholders without a value stay.
func Render(format string, vars map[string]string) string {
	return placeholderRe.ReplaceAllStringFunc(format, func(m string) string {
		if v, ok := vars[m[1:len(m)-1]]; ok {
			return v
		}
		return m
	})
}
