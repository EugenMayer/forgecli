package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validConfig = `
apps:
  - name: jira
    path: jira
    product: Jira
  - name: confluence
    path: confluence
    product: Confluence
build:
  command: make build
environments:
  dev:
    env_file: .env.dev
  prod:
    env_file: .env.prod
    tag: true
    require_branch: main
releases:
  - name: dev
    environments: [dev]
  - name: prod
    environments: [dev, prod]
`

func writeProject(t *testing.T, config string) string {
	t.Helper()
	dir := t.TempDir()
	for _, app := range []string{"jira", "confluence"} {
		if err := os.MkdirAll(filepath.Join(dir, app), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, app, "manifest.yml"), []byte("app: {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, FileName)
	if err := os.WriteFile(path, []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadValid(t *testing.T) {
	path := writeProject(t, validConfig)
	p, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if p.Tag.Format != DefaultTagFormat || p.Tag.Push != "ask" || p.Git.Remote != "origin" {
		t.Fatalf("defaults not applied: %+v %+v", p.Tag, p.Git)
	}
	if !p.Environments["dev"].UpgradeEnabled() {
		t.Fatal("upgrade must default to true")
	}
	if r, ok := p.Release("prod"); !ok || len(r.Environments) != 2 {
		t.Fatalf("release prod: %+v", r)
	}
}

func TestFind(t *testing.T) {
	path := writeProject(t, validConfig)
	found, err := Find(filepath.Join(filepath.Dir(path), "jira"))
	if err != nil || found != path {
		t.Fatalf("got %q, %v", found, err)
	}
}

func TestValidate(t *testing.T) {
	cases := map[string]struct{ replace, with, wantErr string }{
		"unknown env":       {"environments: [dev, prod]", "environments: [dev, stage]", `unknown environment "stage"`},
		"missing manifest":  {"path: confluence", "path: nowhere", "no manifest.yml"},
		"no counter":        {"build:", "tag:\n  format: \"{app}/{major}\"\nbuild:", "{n} is required"},
		"unknown holder":    {"build:", "tag:\n  format: \"{app}/{n}/{semver}\"\nbuild:", "unknown placeholder {semver}"},
		"major before":      {"build:", "tag:\n  forge_build_format: \"{n}-{major}\"\nbuild:", "unknown before deploying"},
		"app needed":        {"build:", "tag:\n  format: \"{env}-{n}\"\nbuild:", "{app} is required"},
		"bad push":          {"build:", "tag:\n  push: sometimes\nbuild:", "tag.push"},
		"duplicate release": {"- name: prod", "- name: dev", "duplicate name"},
		"version in format": {"build:", "tag:\n  format: \"{app}/v{version}-{n}\"\nbuild:", "tag.marketplace_format"},
		"mp no version":     {"build:", "tag:\n  marketplace_format: \"{app}/{n}\"\nbuild:", "{version} is required"},
		"mp no app":         {"build:", "tag:\n  marketplace_format: \"v{version}\"\nbuild:", "tag.marketplace_format: {app}"},
		"bad wait":          {"build:", "marketplace:\n  wait: soon\nbuild:", "marketplace.wait"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			config := strings.Replace(validConfig, tc.replace, tc.with, 1)
			_, err := Load(writeProject(t, config))
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("want error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestRender(t *testing.T) {
	got := Render(DefaultTagFormat, map[string]string{"app": "jira", "env": "prod", "major": "3", "date": "20261204", "n": "2"})
	if got != "jira/prod/v3-20261204-2" {
		t.Fatalf("got %q", got)
	}
	if got := Render("{app}-{major}", map[string]string{"app": "x"}); got != "x-{major}" {
		t.Fatalf("missing values must stay: got %q", got)
	}
}

func TestExampleIsValid(t *testing.T) {
	example, err := os.ReadFile("../../forgecli.yml.example")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, app := range []string{"jira", "confluence"} {
		if err := os.MkdirAll(filepath.Join(dir, app), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, app, "manifest.yml"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), example, 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Load(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Apps) != 2 || p.Apps[0].MarketplaceKey == "" || len(p.Releases) != 3 || !p.Environments["prod"].Tag || !p.Marketplace.ReleaseNotes {
		t.Fatalf("unexpected example: %+v", p)
	}
}

func TestBuildTagWithManifestVariables(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("jira/manifest.yml", "remotes:\n  - key: backend\n    baseUrl: ${BACKEND_URL}\n# ${COMMENTED}\n")
	config := `
apps:
  - {name: jira, path: jira, product: Jira}
environments:
  dev: {forge_environment: development, site: dev.example.net, forge_build_tag: %s}
releases:
  - {name: dev, environments: [dev]}
`
	write(FileName, strings.Replace(config, "%s", "true", 1))
	_, err := Load(filepath.Join(dir, FileName))
	if err == nil || !strings.Contains(err.Error(), "${BACKEND_URL}") || strings.Contains(err.Error(), "COMMENTED") || !strings.Contains(err.Error(), "forge_build_tag in dev") {
		t.Fatalf("got %v", err)
	}
	write(FileName, strings.Replace(config, "%s", "false", 1))
	if _, err := Load(filepath.Join(dir, FileName)); err != nil {
		t.Fatalf("without forge_build_tag: %v", err)
	}
}
