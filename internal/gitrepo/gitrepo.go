// Package gitrepo runs the git commands a release needs on one working tree.
package gitrepo

import (
	"context"
	"fmt"
	"strings"

	"github.com/EugenMayer/forgecli/internal/run"
)

// Repo is a git working tree.
type Repo struct {
	Runner *run.Runner
	Dir    string
}

func (g Repo) output(ctx context.Context, args ...string) (string, error) {
	out, err := g.Runner.Output(ctx, run.Cmd{Name: "git", Args: args, Dir: g.Dir})
	return strings.TrimSpace(out), err
}

// Root returns the top-level directory of the working tree.
func (g Repo) Root(ctx context.Context) (string, error) {
	return g.output(ctx, "rev-parse", "--show-toplevel")
}

// Status returns the uncommitted changes in porcelain format, "" for a clean tree.
func (g Repo) Status(ctx context.Context) (string, error) {
	return g.output(ctx, "status", "--porcelain")
}

// Branch returns the current branch, "" for a detached HEAD.
func (g Repo) Branch(ctx context.Context) (string, error) {
	out, err := g.output(ctx, "rev-parse", "--abbrev-ref", "HEAD")
	if out == "HEAD" {
		return "", err
	}
	return out, err
}

// Commit returns the full or, with short set, the abbreviated commit of ref.
func (g Repo) Commit(ctx context.Context, ref string, short bool) (string, error) {
	if short {
		return g.output(ctx, "rev-parse", "--short", ref)
	}
	return g.output(ctx, "rev-parse", ref)
}

// Fetch updates the remote-tracking branch of branch from remote. It changes no local branch,
// so it runs in dry-run mode too.
func (g Repo) Fetch(ctx context.Context, remote, branch string) error {
	_, err := g.output(ctx, "fetch", "--quiet", remote, branch)
	return err
}

// Tags returns the tags matching a glob pattern.
func (g Repo) Tags(ctx context.Context, pattern string) ([]string, error) {
	out, err := g.output(ctx, "tag", "--list", pattern)
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// CreateTag creates an annotated tag on HEAD with message.
func (g Repo) CreateTag(ctx context.Context, name, message string) error {
	return g.Runner.Run(ctx, run.Cmd{
		Name:  "git",
		Args:  []string{"tag", "--annotate", name, "--file", "-"},
		Dir:   g.Dir,
		Stdin: strings.NewReader(message),
	})
}

// PushTags pushes tags to remote.
func (g Repo) PushTags(ctx context.Context, remote string, tags []string) error {
	if len(tags) == 0 {
		return nil
	}
	args := []string{"push", remote}
	for _, t := range tags {
		args = append(args, "refs/tags/"+t)
	}
	if err := g.Runner.Run(ctx, run.Cmd{Name: "git", Args: args, Dir: g.Dir}); err != nil {
		return fmt.Errorf("pushing tags: %w", err)
	}
	return nil
}
