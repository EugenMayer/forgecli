// Package release plans and runs a release: build, deploy and upgrade every app in each
// environment of a release, in order, then tag what reached tagged environments.
package release

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/EugenMayer/forgecli/internal/dotenv"
	"github.com/EugenMayer/forgecli/internal/project"
)

// maxCounter bounds the search for a free {n}; reaching it means the tag format is broken.
const maxCounter = 999

// Target is one environment of a release, resolved from forgecli.yml and its env file.
type Target struct {
	Name     string
	Env      project.Environment
	Vars     map[string]string
	ForgeEnv string
	Site     string
}

// Plan is everything a release does, decided before anything is deployed.
type Plan struct {
	Project *project.Project
	Release project.Release
	Apps    []project.App
	Targets []Target
	Notes   string
	// Date and Time are the release's UTC timestamp as YYYYMMDD and HHMMSS.
	Date, Time string
	// N is the smallest counter for which no git tag of this release exists yet.
	N           int
	Commit      string
	ShortCommit string
}

// TagLister lists the git tags matching a glob pattern.
type TagLister interface {
	Tags(ctx context.Context, pattern string) ([]string, error)
}

// Options are the choices a plan is made from.
type Options struct {
	Project     *project.Project
	Release     project.Release
	Apps        []project.App
	Notes       string
	Now         time.Time
	Commit      string
	ShortCommit string
}

// NewPlan resolves the targets of o.Release and the tag counter.
func NewPlan(ctx context.Context, tags TagLister, o Options) (*Plan, error) {
	now := o.Now.UTC()
	p := &Plan{
		Project:     o.Project,
		Release:     o.Release,
		Apps:        o.Apps,
		Notes:       o.Notes,
		Date:        now.Format("20060102"),
		Time:        now.Format("150405"),
		Commit:      o.Commit,
		ShortCommit: o.ShortCommit,
	}

	for _, name := range o.Release.Environments {
		t, err := resolveTarget(o.Project, name)
		if err != nil {
			return nil, err
		}
		p.Targets = append(p.Targets, t)
	}

	n, err := p.freeCounter(ctx, tags)
	if err != nil {
		return nil, err
	}
	p.N = n
	return p, nil
}

func resolveTarget(p *project.Project, name string) (Target, error) {
	env := p.Environments[name]
	t := Target{Name: name, Env: env, Vars: map[string]string{}, ForgeEnv: env.ForgeEnvironment, Site: env.Site}
	if env.EnvFile != "" {
		vars, err := dotenv.Load(p.Path(env.EnvFile))
		if err != nil {
			return Target{}, fmt.Errorf("environment %s: %w", name, err)
		}
		t.Vars = vars
	}
	if t.ForgeEnv == "" {
		t.ForgeEnv = lookup(t.Vars, "FORGE_ENVIRONMENT")
	}
	if t.Site == "" {
		t.Site = lookup(t.Vars, "FORGE_INSTANCE_URL")
	}
	where := "the environment"
	if env.EnvFile != "" {
		where = env.EnvFile + " or the environment"
	}
	if t.ForgeEnv == "" {
		return Target{}, fmt.Errorf("environment %s: no Forge environment, set forge_environment, or FORGE_ENVIRONMENT in %s", name, where)
	}
	if env.UpgradeEnabled() && t.Site == "" {
		return Target{}, fmt.Errorf("environment %s: no site to upgrade, set site, or FORGE_INSTANCE_URL in %s (or upgrade: false)", name, where)
	}
	return t, nil
}

// lookup returns key from the env file's vars, else from the process environment, the order the
// build and the forge commands see them in.
func lookup(vars map[string]string, key string) string {
	if v, ok := vars[key]; ok {
		return v
	}
	return os.Getenv(key)
}

// freeCounter returns the smallest {n} with no existing git tag for any tagged target and app.
func (p *Plan) freeCounter(ctx context.Context, tags TagLister) (int, error) {
	if !p.Tagging() {
		return 1, nil
	}
	for n := 1; n <= maxCounter; n++ {
		taken := false
		for _, t := range p.Targets {
			if !t.Env.Tag {
				continue
			}
			for _, a := range p.Apps {
				pattern := project.Render(p.Project.Tag.Format, p.vars(a, t, "*", n))
				existing, err := tags.Tags(ctx, pattern)
				if err != nil {
					return 0, err
				}
				if len(existing) > 0 {
					taken = true
				}
			}
		}
		if !taken {
			return n, nil
		}
	}
	return 0, fmt.Errorf("no free tag counter up to %d for format %q", maxCounter, p.Project.Tag.Format)
}

// Tagging reports whether any target creates git tags.
func (p *Plan) Tagging() bool {
	for _, t := range p.Targets {
		if t.Env.Tag {
			return true
		}
	}
	return false
}

// RequiresNotes reports whether any target refuses a release without notes.
func (p *Plan) RequiresNotes() bool {
	for _, t := range p.Targets {
		if t.Env.RequireNotes {
			return true
		}
	}
	return false
}

// BuildTag is the Forge build tag of app in t, "" if t deploys without one.
func (p *Plan) BuildTag(a project.App, t Target) string {
	if !t.Env.ForgeBuildTag {
		return ""
	}
	return project.Render(p.Project.Tag.BuildFormat, p.vars(a, t, "", p.N))
}

// GitTag is the git tag of app in t after deploying major. With the Marketplace version known,
// tag.marketplace_format is used.
func (p *Plan) GitTag(a project.App, t Target, major, version string) string {
	if version != "" {
		vars := p.vars(a, t, major, p.N)
		vars["version"] = version
		return project.Render(p.Project.Tag.MarketplaceFormat, vars)
	}
	return project.Render(p.Project.Tag.Format, p.vars(a, t, major, p.N))
}

func (p *Plan) vars(a project.App, t Target, major string, n int) map[string]string {
	v := map[string]string{
		"app":       a.Name,
		"env":       t.Name,
		"forge_env": t.ForgeEnv,
		"date":      p.Date,
		"time":      p.Time,
		"n":         strconv.Itoa(n),
		"commit":    p.ShortCommit,
	}
	if major != "" {
		v["major"] = major
	}
	return v
}
