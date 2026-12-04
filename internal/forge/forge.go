// Package forge wraps the Forge CLI commands a release needs.
package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/EugenMayer/forgecli/internal/run"
)

// Binary is the Forge CLI executable.
const Binary = "forge"

// CLI runs forge commands inside one app root (the directory holding manifest.yml).
type CLI struct {
	Runner *run.Runner
	// Dir is the app root.
	Dir string
	// Env is the complete environment of every command, including FORGE_EMAIL/FORGE_API_TOKEN.
	Env []string
}

func (f CLI) cmd(args ...string) run.Cmd {
	return run.Cmd{Name: Binary, Args: args, Dir: f.Dir, Env: f.Env}
}

// Installed reports whether the Forge CLI is on the PATH, with its version.
func Installed(ctx context.Context, r *run.Runner) (string, error) {
	if _, err := exec.LookPath(Binary); err != nil {
		return "", fmt.Errorf("the Forge CLI (%s) is not on the PATH, install it with 'npm install -g @forge/cli'", Binary)
	}
	out, err := r.Output(ctx, run.Cmd{Name: Binary, Args: []string{"--version"}})
	return strings.TrimSpace(out), err
}

// Whoami returns the account the CLI is logged in with, e.g. "Logged in as Jane Doe (jane@…)".
func (f CLI) Whoami(ctx context.Context) (string, error) {
	out, err := f.Runner.Output(ctx, f.cmd("whoami"))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line, nil
		}
	}
	return "", errors.New("forge whoami printed nothing")
}

// Build creates a build of the app under tag, deployable with Deploy.
func (f CLI) Build(ctx context.Context, tag string) error {
	return f.Runner.Run(ctx, f.cmd("build", "--tag", tag, "--non-interactive"))
}

// DeployOptions configure Deploy.
type DeployOptions struct {
	Environment string
	// Approve lists validation rules to approve, e.g. MAJOR_VERSION_RULE.
	Approve []string
	// Tag deploys a build created with Build instead of building anew.
	Tag string
}

// Deploy deploys the app to an environment.
func (f CLI) Deploy(ctx context.Context, o DeployOptions) error {
	args := []string{"deploy", "--environment", o.Environment, "--non-interactive"}
	if o.Tag != "" {
		args = append(args, "--tag", o.Tag)
	}
	if len(o.Approve) > 0 {
		// --approve takes several values, so it goes last.
		args = append(append(args, "--approve"), o.Approve...)
	}
	return f.Runner.Run(ctx, f.cmd(args...))
}

// Upgrade upgrades the app's installation on site to the latest deployment of environment.
func (f CLI) Upgrade(ctx context.Context, site, product, environment string) error {
	return f.Runner.Run(ctx, f.cmd("install", "--upgrade", "--site", site, "--product", product,
		"--environment", environment, "--confirm-scopes", "--non-interactive"))
}

// Deployment is one entry of 'forge deploy list --json'.
type Deployment struct {
	CreatedAt      time.Time `json:"createdAt"`
	CreatedBy      string    `json:"createdBy"`
	EnvironmentKey string    `json:"environmentKey"`
	MajorVersion   string    `json:"majorVersion"`
	Status         string    `json:"status"`
	BuildTag       string    `json:"buildTag"`
}

// Deployments lists the app's deployments across all environments.
func (f CLI) Deployments(ctx context.Context) ([]Deployment, error) {
	out, err := f.Runner.Output(ctx, f.cmd("deploy", "list", "--json", "--non-interactive"))
	if err != nil {
		return nil, err
	}
	return ParseDeployments(out)
}

// ParseDeployments parses the output of 'forge deploy list --json'. Text the CLI prints around
// the JSON array, such as update notices, is ignored.
func ParseDeployments(out string) ([]Deployment, error) {
	start, end := strings.Index(out, "["), strings.LastIndex(out, "]")
	if start < 0 || end < start {
		return nil, fmt.Errorf("no JSON array in the output of forge deploy list: %q", truncate(out, 200))
	}
	var list []Deployment
	if err := json.Unmarshal([]byte(out[start:end+1]), &list); err != nil {
		return nil, fmt.Errorf("parsing the output of forge deploy list: %w", err)
	}
	return list, nil
}

// FindDeployment returns the newest successful deployment to environment. With buildTag set, it
// must carry that tag; otherwise it must have been created at or after since.
func FindDeployment(list []Deployment, environment, buildTag string, since time.Time) (Deployment, error) {
	matching := slices.DeleteFunc(slices.Clone(list), func(d Deployment) bool {
		if d.EnvironmentKey != environment || !strings.EqualFold(d.Status, "Success") {
			return true
		}
		if buildTag != "" {
			return d.BuildTag != buildTag
		}
		return d.CreatedAt.Before(since)
	})
	if len(matching) == 0 {
		if buildTag != "" {
			return Deployment{}, fmt.Errorf("no successful deployment to %s with build tag %q found", environment, buildTag)
		}
		return Deployment{}, fmt.Errorf("no successful deployment to %s since %s found", environment, since.Format(time.RFC3339))
	}
	return slices.MaxFunc(matching, func(a, b Deployment) int { return a.CreatedAt.Compare(b.CreatedAt) }), nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
