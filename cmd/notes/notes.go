// Package notes holds 'forgecli notes', which sets the release notes of a Marketplace version.
package notes

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/EugenMayer/forgecli/internal/credentials"
	"github.com/EugenMayer/forgecli/internal/marketplace"
	"github.com/EugenMayer/forgecli/internal/project"
)

// selectableVersions is how many of the newest versions are offered to choose from.
const selectableVersions = 15

type options struct {
	projectPath string
	app         string
	build       int64
	notes       string
	notesFile   string
	summary     string
	yes         bool
}

// NewCmd returns the "notes" command.
func NewCmd() *cobra.Command {
	o := &options{}
	cmd := &cobra.Command{
		Use:     "notes [version]",
		Aliases: []string{"release-notes"},
		Short:   "Set the release notes of a Marketplace version",
		Long: `Sets the release summary and release notes customers see on a Marketplace version of an app,
replacing e.g. the "Minor version update" Forge creates versions with. Releases do the same with
marketplace.release_notes; this command is for any version, e.g. to add or correct notes later.

Without arguments, forgecli asks for the app (if several have a marketplace_key in forgecli.yml),
offers the newest versions to choose from, opens $VISUAL or $EDITOR for the notes, asks for the
summary and shows what will be set before writing it.

Notes are plain text or simple Markdown. A heading as first line ("# Bulk edit") is the summary and
not repeated in the notes; otherwise the first line is the summary. --summary overrides both.
Marketplace shows the notes as HTML, so they are converted: blank lines separate paragraphs, lines
starting with "- " or "* " become a list, further headings bold lines, other line breaks are kept.

Needs the Marketplace account ('forgecli auth login marketplace') to be allowed to edit the app's
versions.`,
		Example: `  forgecli notes
  forgecli notes 9.12.0 --app jira --notes-file notes.md
  forgecli notes --app confluence --build 20140912 --notes "Bulk edit" --yes`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			version := ""
			if len(args) == 1 {
				version = args[0]
			}
			return run(cmd, o, version)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.projectPath, "project", "", "path to forgecli.yml (default: found from the current directory upwards)")
	f.StringVar(&o.app, "app", "", "app name in forgecli.yml")
	f.Int64Var(&o.build, "build", 0, "select the version by build number instead of version number")
	f.StringVar(&o.notes, "notes", "", "the release notes")
	f.StringVar(&o.notesFile, "notes-file", "", "read the release notes from a file")
	f.StringVar(&o.summary, "summary", "", "the release summary (default: the first line of the notes)")
	f.BoolVarP(&o.yes, "yes", "y", false, "set the notes without asking for confirmation")
	cmd.MarkFlagsMutuallyExclusive("notes", "notes-file")
	return cmd
}

func run(cmd *cobra.Command, o *options, version string) error {
	ctx := cmd.Context()
	out := cmd.OutOrStdout()
	interactive := isTerminal(cmd.InOrStdin())
	if version != "" && o.build != 0 {
		return errors.New("give either a version or --build, not both")
	}

	p, err := loadProject(o.projectPath)
	if err != nil {
		return err
	}
	app, err := chooseApp(p, o.app, interactive)
	if err != nil {
		return err
	}

	configPath, _ := cmd.Flags().GetString("config")
	alias, _ := cmd.Flags().GetString("alias")
	req := credentials.Request{ConfigPath: configPath, Alias: alias}
	if interactive {
		req.Ask = selectAlias
	}
	creds, err := credentials.Marketplace.Resolve(ctx, req, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	client := &marketplace.Client{BaseURL: os.Getenv(marketplace.BaseURLEnv), Email: creds.Email, APIToken: creds.APIToken}

	var v marketplace.Version
	switch {
	case o.build != 0:
		v, err = client.VersionByBuild(ctx, app.MarketplaceKey, o.build)
	case version != "":
		v, err = client.FindVersion(ctx, app.MarketplaceKey, version)
	case interactive:
		v, err = chooseVersion(ctx, client, app)
	default:
		return errors.New("not running in a terminal: give the version, e.g. 'forgecli notes 9.12.0 --app " + app.Name + "', or --build")
	}
	if err != nil {
		return err
	}
	current, err := client.Changelog(ctx, app.MarketplaceKey, v.BuildNumber)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s %s (build %d, %s, created %s)\n\nOn Marketplace now:\n  Current release summary: %s\n  Current release details: %s\n",
		app.Name, v.Name, v.BuildNumber, v.Status, v.CreatedAt, orNone(current.ReleaseSummary), indent(orNone(current.ReleaseNotes)))

	text, source, err := readNotes(o, interactive, app, v)
	if err != nil {
		return err
	}
	cl := marketplace.ChangelogFromNotes(text)
	switch {
	case o.summary != "":
		cl.ReleaseSummary = strings.TrimSpace(o.summary)
	case interactive:
		if cl.ReleaseSummary, err = askSummary(cl.ReleaseSummary); err != nil {
			return err
		}
	}

	fmt.Fprintf(out, "\nTo be set, from %s:\n  New release summary:     %s\n  New release details:     %s\n\n", source, cl.ReleaseSummary, indent(cl.ReleaseNotes))
	if !o.yes {
		if !interactive {
			return errors.New("not running in a terminal: pass --yes to set the notes without confirmation")
		}
		ok, err := confirm(fmt.Sprintf("Set these notes on %s %s", app.Name, v.Name))
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintln(out, "aborted, nothing was changed")
			return nil
		}
	}
	if err := client.SetChangelog(ctx, app.MarketplaceKey, v.BuildNumber, cl); err != nil {
		return err
	}
	after, err := client.Changelog(ctx, app.MarketplaceKey, v.BuildNumber)
	switch {
	case err != nil:
		fmt.Fprintf(out, "⚠ set, but reading it back failed: %v\n", err)
	case after != cl:
		fmt.Fprintf(out, "⚠ set, but Marketplace returns it differently:\n  Release summary: %s\n  Release details: %s\n", after.ReleaseSummary, after.ReleaseNotes)
	default:
		fmt.Fprintf(out, "✔ release notes of %s %s set\n", app.Name, v.Name)
	}
	return nil
}

// chooseApp returns the app named name, the only app with a marketplace_key, or asks.
func chooseApp(p *project.Project, name string, interactive bool) (project.App, error) {
	var apps []project.App
	var names []string
	for _, a := range p.Apps {
		if a.MarketplaceKey != "" {
			apps = append(apps, a)
			names = append(names, a.Name)
		}
	}
	switch {
	case len(apps) == 0:
		return project.App{}, errors.New("no app in forgecli.yml has a marketplace_key")
	case name != "":
		for _, a := range apps {
			if a.Name == name {
				return a, nil
			}
		}
		return project.App{}, fmt.Errorf("no app %q with a marketplace_key in forgecli.yml, known: %s", name, strings.Join(names, ", "))
	case len(apps) == 1:
		return apps[0], nil
	case !interactive:
		return project.App{}, fmt.Errorf("not running in a terminal: choose the app with --app (%s)", strings.Join(names, ", "))
	}
	return selectApp(apps)
}

// readNotes returns the notes from --notes, --notes-file, the editor, or a one-line prompt, and
// where they came from.
func readNotes(o *options, interactive bool, app project.App, v marketplace.Version) (text, source string, err error) {
	text, source = strings.TrimSpace(o.notes), "--notes"
	if o.notesFile != "" {
		data, err := os.ReadFile(o.notesFile)
		if err != nil {
			return "", "", fmt.Errorf("reading release notes: %w", err)
		}
		text, source = strings.TrimSpace(string(data)), o.notesFile
	}
	if text == "" && interactive {
		if editor := editorCommand(); editor != "" {
			text, err = editNotes(editor, fmt.Sprintf("%s %s (build %d)", app.Name, v.Name, v.BuildNumber))
			source = "the editor"
		} else {
			text, err = askNotes()
			source = "the prompt"
		}
		if err != nil {
			return "", "", err
		}
	}
	if text == "" {
		return "", "", errors.New("no release notes: pass --notes or --notes-file")
	}
	return text, source, nil
}

func indent(s string) string { return strings.ReplaceAll(s, "\n", "\n                           ") }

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

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(none)"
	}
	return s
}

func isTerminal(in io.Reader) bool {
	f, ok := in.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// buildLabel formats a build number for the version list.
func buildLabel(n int64) string { return "build " + strconv.FormatInt(n, 10) }
