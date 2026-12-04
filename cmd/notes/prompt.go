package notes

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/manifoldco/promptui"

	"github.com/EugenMayer/forgecli/internal/marketplace"
	"github.com/EugenMayer/forgecli/internal/project"
)

func selectApp(apps []project.App) (project.App, error) {
	items := make([]string, len(apps))
	for i, a := range apps {
		items[i] = fmt.Sprintf("%-12s %s", a.Name, a.MarketplaceKey)
	}
	i, _, err := (&promptui.Select{Label: "App", Items: items, Size: len(items)}).Run()
	if err != nil {
		return project.App{}, err
	}
	return apps[i], nil
}

func chooseVersion(ctx context.Context, c *marketplace.Client, app project.App) (marketplace.Version, error) {
	versions, err := c.Versions(ctx, app.MarketplaceKey, selectableVersions)
	if err != nil {
		return marketplace.Version{}, err
	}
	if len(versions) == 0 {
		return marketplace.Version{}, fmt.Errorf("Marketplace app %q has no cloud version yet", app.MarketplaceKey)
	}
	items := make([]string, len(versions))
	for i, v := range versions {
		date, _, _ := strings.Cut(v.CreatedAt, "T")
		items[i] = fmt.Sprintf("%-10s %-16s %-10s %s", v.Name, buildLabel(v.BuildNumber), date, v.Status)
	}
	i, _, err := (&promptui.Select{Label: "Version of " + app.Name, Items: items, Size: min(10, len(items))}).Run()
	if err != nil {
		return marketplace.Version{}, err
	}
	return versions[i], nil
}

func selectAlias(aliases []string) (string, error) {
	_, alias, err := (&promptui.Select{Label: "Several Marketplace accounts are stored, which one to use?", Items: aliases}).Run()
	return alias, err
}

func askNotes() (string, error) {
	notes, err := (&promptui.Prompt{Label: "Release notes (one line; set $EDITOR for several)", Validate: func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New("release notes are required")
		}
		return nil
	}}).Run()
	return strings.TrimSpace(notes), err
}

func askSummary(def string) (string, error) {
	summary, err := (&promptui.Prompt{Label: "New release summary", Default: def, AllowEdit: true, Validate: func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New("the release summary is required")
		}
		return nil
	}}).Run()
	return strings.TrimSpace(summary), err
}

// confirm asks a yes/no question; anything but y/yes is no.
func confirm(question string) (bool, error) {
	_, err := (&promptui.Prompt{Label: question, IsConfirm: true}).Run()
	if errors.Is(err, promptui.ErrAbort) {
		return false, nil
	}
	return err == nil, err
}

// editorCommand returns $VISUAL or $EDITOR, "" if neither is set.
func editorCommand() string {
	for _, v := range []string{"VISUAL", "EDITOR"} {
		if e := strings.TrimSpace(os.Getenv(v)); e != "" {
			return e
		}
	}
	return ""
}

// cutLine separates the notes from the explanation below it in the editor; everything from it on
// is ignored, so the notes may use Markdown headings.
const cutLine = "------------------------ >8 ------------------------"

const editorTemplate = `

` + cutLine + `
Release notes for %s, above the line; everything from the line on is ignored.

Plain text or simple Markdown. A heading as first line ("# Bulk edit") becomes the release summary,
otherwise the first line does; you can change it afterwards. Blank lines separate paragraphs, lines
starting with "- " or "* " become a list. Leave the notes empty to abort.
`

// editNotes opens editor (which may carry arguments, e.g. "code --wait") on a template and returns
// the text above the cut line.
func editNotes(editor, what string) (string, error) {
	f, err := os.CreateTemp("", "forgecli-notes-*.md")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if _, err := fmt.Fprintf(f, editorTemplate, what); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}

	args := strings.Fields(editor)
	c := exec.Command(args[0], append(args[1:], f.Name())...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("editor %q: %w", editor, err)
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		return "", err
	}
	return aboveCutLine(string(data)), nil
}

func aboveCutLine(text string) string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == cutLine {
			break
		}
		lines = append(lines, strings.TrimRight(line, " \t\r"))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
