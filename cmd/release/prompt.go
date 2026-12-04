package release

import (
	"errors"
	"fmt"
	"strings"

	"github.com/manifoldco/promptui"

	"github.com/EugenMayer/forgecli/internal/project"
)

func selectRelease(releases []project.Release) (project.Release, error) {
	items := make([]string, len(releases))
	for i, r := range releases {
		items[i] = fmt.Sprintf("%-8s %s", r.Name, strings.Join(r.Environments, " → "))
		if r.Description != "" {
			items[i] += "  (" + r.Description + ")"
		}
	}
	i, _, err := (&promptui.Select{Label: "Release to", Items: items, Size: len(items)}).Run()
	if err != nil {
		return project.Release{}, err
	}
	return releases[i], nil
}

func selectApps(apps []project.App) ([]project.App, error) {
	items := []string{"all: " + appNames(apps)}
	for _, a := range apps {
		items = append(items, a.Name)
	}
	i, _, err := (&promptui.Select{Label: "Apps", Items: items, Size: len(items)}).Run()
	if err != nil {
		return nil, err
	}
	if i == 0 {
		return apps, nil
	}
	return []project.App{apps[i-1]}, nil
}

func selectAlias(aliases []string) (string, error) {
	_, alias, err := (&promptui.Select{Label: "Several Atlassian accounts are stored, which one to use?", Items: aliases}).Run()
	return alias, err
}

func askNotes(required bool) (string, error) {
	label := "Release notes (optional, enter to skip)"
	if required {
		label = "Release notes (required)"
	}
	prompt := promptui.Prompt{Label: label}
	if required {
		prompt.Validate = func(s string) error {
			if strings.TrimSpace(s) == "" {
				return errors.New("release notes are required")
			}
			return nil
		}
	}
	notes, err := prompt.Run()
	return strings.TrimSpace(notes), err
}

// confirm asks a yes/no question; anything but y/yes is no.
func confirm(question string) (bool, error) {
	_, err := (&promptui.Prompt{Label: question, IsConfirm: true}).Run()
	if errors.Is(err, promptui.ErrAbort) {
		return false, nil
	}
	return err == nil, err
}
