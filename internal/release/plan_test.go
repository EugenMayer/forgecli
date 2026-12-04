package release

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/EugenMayer/forgecli/internal/project"
)

type fakeTags []string

func (f fakeTags) Tags(_ context.Context, pattern string) ([]string, error) {
	var out []string
	for _, t := range f {
		if ok, _ := path.Match(pattern, t); ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func testProject(t *testing.T) *project.Project {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("jira/manifest.yml", "app: {}\n")
	write("confluence/manifest.yml", "app: {}\n")
	write(".env.dev", "FORGE_ENVIRONMENT=development\nFORGE_INSTANCE_URL=https://dev.example.net\n")
	write(".env.prod", "FORGE_ENVIRONMENT=production\nFORGE_INSTANCE_URL=https://prod.example.net\n")
	write(project.FileName, `
apps:
  - {name: jira, path: jira, product: Jira}
  - {name: confluence, path: confluence, product: Confluence}
environments:
  dev: {env_file: .env.dev}
  prod: {env_file: .env.prod, tag: true, forge_build_tag: true, require_notes: true}
releases:
  - {name: dev, environments: [dev]}
  - {name: prod, environments: [dev, prod]}
`)
	p, err := project.Load(filepath.Join(dir, project.FileName))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func options(p *project.Project, release string) Options {
	r, _ := p.Release(release)
	return Options{
		Project: p, Release: r, Apps: p.Apps,
		Now:    time.Date(2026, 12, 4, 10, 30, 0, 0, time.UTC),
		Commit: "abc1234def", ShortCommit: "abc1234",
	}
}

func TestNewPlanResolvesTargets(t *testing.T) {
	p := testProject(t)
	plan, err := NewPlan(context.Background(), fakeTags{}, options(p, "prod"))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Targets) != 2 || plan.Targets[1].ForgeEnv != "production" || plan.Targets[1].Site != "https://prod.example.net" {
		t.Fatalf("targets: %+v", plan.Targets)
	}
	if !plan.Tagging() || !plan.RequiresNotes() || plan.N != 1 {
		t.Fatalf("plan flags: tagging=%v notes=%v n=%d", plan.Tagging(), plan.RequiresNotes(), plan.N)
	}

	jira, prod := p.Apps[0], plan.Targets[1]
	if got := plan.GitTag(jira, prod, "3", ""); got != "jira/prod/v3-20261204-1" {
		t.Fatalf("git tag: %q", got)
	}
	if got := plan.GitTag(jira, prod, "3", "3.14.0"); got != "jira/prod/v3.14.0" {
		t.Fatalf("git tag with Marketplace version: %q", got)
	}
	if got := plan.BuildTag(jira, prod); got != "20261204-103000-abc1234" {
		t.Fatalf("build tag: %q", got)
	}
	if got := plan.BuildTag(jira, plan.Targets[0]); got != "" {
		t.Fatalf("dev must deploy without build tag, got %q", got)
	}
}

func TestNewPlanCounterSkipsExistingTags(t *testing.T) {
	p := testProject(t)
	existing := fakeTags{"jira/prod/v2-20261204-1", "confluence/prod/v5-20261204-2", "jira/prod/v2-20261203-3"}
	plan, err := NewPlan(context.Background(), existing, options(p, "prod"))
	if err != nil {
		t.Fatal(err)
	}
	if plan.N != 3 {
		t.Fatalf("got n=%d, want 3", plan.N)
	}
}

func TestNewPlanWithoutTagging(t *testing.T) {
	p := testProject(t)
	plan, err := NewPlan(context.Background(), fakeTags{"jira/prod/v2-20261204-1"}, options(p, "dev"))
	if err != nil {
		t.Fatal(err)
	}
	if plan.Tagging() || plan.N != 1 {
		t.Fatalf("tagging=%v n=%d", plan.Tagging(), plan.N)
	}
}

func TestNewPlanMissingEnvFile(t *testing.T) {
	p := testProject(t)
	if err := os.Remove(p.Path(".env.prod")); err != nil {
		t.Fatal(err)
	}
	if _, err := NewPlan(context.Background(), fakeTags{}, options(p, "prod")); err == nil || !strings.Contains(err.Error(), "prod") {
		t.Fatalf("got %v", err)
	}
}

func TestTagMessage(t *testing.T) {
	p := testProject(t)
	o := options(p, "prod")
	o.Notes = "Dark mode\nFullscreen editing"
	plan, err := NewPlan(context.Background(), fakeTags{}, o)
	if err != nil {
		t.Fatal(err)
	}
	msg := TagMessage(plan, Deployed{App: p.Apps[0], Target: plan.Targets[1], Major: "3", BuildTag: "b"})
	lines := strings.Split(msg, "\n")
	if lines[0] != "Dark mode" || !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "forge major:") && strings.HasSuffix(l, "3") }) {
		t.Fatalf("message:\n%s", msg)
	}
}

func TestNewPlanWithoutEnvFile(t *testing.T) {
	p := testProject(t)
	p.Environments["prod"] = project.Environment{ForgeEnvironment: "production", Site: "acme.atlassian.net", Tag: true}
	plan, err := NewPlan(context.Background(), fakeTags{}, options(p, "prod"))
	if err != nil {
		t.Fatal(err)
	}
	prod := plan.Targets[len(plan.Targets)-1]
	if prod.ForgeEnv != "production" || prod.Site != "acme.atlassian.net" || len(prod.Vars) != 0 {
		t.Fatalf("got %+v", prod)
	}
}

func TestNewPlanFromProcessEnvironment(t *testing.T) {
	t.Setenv("FORGE_ENVIRONMENT", "production")
	t.Setenv("FORGE_INSTANCE_URL", "ci.atlassian.net")
	p := testProject(t)
	p.Environments["prod"] = project.Environment{Tag: true}
	plan, err := NewPlan(context.Background(), fakeTags{}, options(p, "prod"))
	if err != nil {
		t.Fatal(err)
	}
	if prod := plan.Targets[len(plan.Targets)-1]; prod.ForgeEnv != "production" || prod.Site != "ci.atlassian.net" {
		t.Fatalf("got %+v", prod)
	}
	// dev has an env file, whose values win over the process environment
	if dev := plan.Targets[0]; dev.ForgeEnv != "development" || dev.Site != "https://dev.example.net" {
		t.Fatalf("got %+v", dev)
	}
}

func TestNewPlanWithoutForgeEnvironment(t *testing.T) {
	t.Setenv("FORGE_ENVIRONMENT", "")
	p := testProject(t)
	p.Environments["prod"] = project.Environment{Upgrade: new(bool)}
	if _, err := NewPlan(context.Background(), fakeTags{}, options(p, "prod")); err == nil || !strings.Contains(err.Error(), "no Forge environment") {
		t.Fatalf("got %v", err)
	}
}
