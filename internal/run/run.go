// Package run executes external commands, echoing each one, or only printing it in dry-run mode.
package run

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// Cmd is one external command.
type Cmd struct {
	Name string
	Args []string
	// Dir is the working directory; empty means the current one.
	Dir string
	// Env is the complete environment; nil means the current process' environment.
	Env []string
	// Stdin is passed to the command; nil means none.
	Stdin io.Reader
}

// Shell returns a command running script with sh -c.
func Shell(script string) Cmd { return Cmd{Name: "sh", Args: []string{"-c", script}} }

func (c Cmd) String() string {
	parts := append([]string{c.Name}, c.Args...)
	for i, p := range parts {
		if p == "" || strings.ContainsAny(p, " \t\"'$`\\|&;<>*?") {
			parts[i] = "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
		}
	}
	return strings.Join(parts, " ")
}

// Runner runs commands, writing their output to Out and Err.
type Runner struct {
	// DryRun prints mutating commands instead of running them.
	DryRun bool
	Out    io.Writer
	Err    io.Writer
}

// Run echoes and runs a mutating command, streaming its output. In dry-run mode it is only
// echoed.
func (r *Runner) Run(ctx context.Context, c Cmd) error {
	r.echo(c)
	if r.DryRun {
		return nil
	}
	cmd := r.command(ctx, c)
	cmd.Stdout, cmd.Stderr = r.Out, r.Err
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", c, err)
	}
	return nil
}

// Output runs a read-only command and returns its standard output, also in dry-run mode.
// Standard error is part of the error message on failure.
func (r *Runner) Output(ctx context.Context, c Cmd) (string, error) {
	cmd := r.command(ctx, c)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return stdout.String(), fmt.Errorf("%s: %w: %s", c, err, msg)
		}
		return stdout.String(), fmt.Errorf("%s: %w", c, err)
	}
	return stdout.String(), nil
}

func (r *Runner) echo(c Cmd) {
	prefix := "▶"
	if r.DryRun {
		prefix = "▷ (dry run)"
	}
	if c.Dir != "" {
		fmt.Fprintf(r.Out, "%s [%s] %s\n", prefix, c.Dir, c)
	} else {
		fmt.Fprintf(r.Out, "%s %s\n", prefix, c)
	}
}

func (r *Runner) command(ctx context.Context, c Cmd) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	cmd.Dir, cmd.Env, cmd.Stdin = c.Dir, c.Env, c.Stdin
	return cmd
}
