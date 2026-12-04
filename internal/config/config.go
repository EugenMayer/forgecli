// Package config reads the user config ~/.forgecli/config.yml. It is optional: credentials
// normally live in the OS keyring, and release settings in the project's forgecli.yml.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// Config mirrors ~/.forgecli/config.yml.
type Config struct {
	// Forge holds one deploying account per alias: forge.<alias>.email / .api_token.
	Forge map[string]Account `yaml:"forge"`
	// Marketplace holds one Marketplace account per alias: marketplace.<alias>.email / .api_token.
	Marketplace map[string]Account `yaml:"marketplace"`
}

// Accounts returns the accounts of the section called kind, "forge" or "marketplace".
func (c *Config) Accounts(kind string) map[string]Account {
	if kind == "marketplace" {
		return c.Marketplace
	}
	return c.Forge
}

// Account is an Atlassian account kept outside the OS keyring. Both values may be references
// resolved by keychain.ResolveRef, e.g. "cmd:pass show atlassian/forge" or "env:MY_TOKEN".
type Account struct {
	Email    string `yaml:"email"`
	APIToken string `yaml:"api_token"`
}

// DefaultPath returns ~/.forgecli/config.yml.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolving home directory: %w", err)
	}
	return filepath.Join(home, ".forgecli", "config.yml"), nil
}

// Load reads the config from path, or from DefaultPath when path is empty. A missing file at the
// default location yields an empty config.
func Load(path string) (*Config, error) {
	explicit := path != ""
	if !explicit {
		var err error
		if path, err = DefaultPath(); err != nil {
			return nil, err
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !explicit {
			return &Config{}, nil
		}
		return nil, fmt.Errorf("reading config %s: %w", path, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config %s: %w", path, err)
	}
	return &cfg, nil
}
