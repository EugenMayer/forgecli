// Package credentials resolves the Atlassian accounts (email and API token) forgecli works with,
// built on ghcli's pkg/keychain.
//
// There are two kinds, as Atlassian issues separate tokens for them: Forge, the account the Forge
// CLI deploys with, and Marketplace, the account reading the apps' Marketplace versions. Each kind
// keeps one account per alias, e.g. a personal and a CI account.
package credentials

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/EugenMayer/ghcli/pkg/keychain"

	"github.com/EugenMayer/forgecli/internal/config"
)

const (
	// DefaultAlias is the alias used when none is given.
	DefaultAlias = "default"

	// TokenURL is where Atlassian API tokens are created.
	TokenURL = "https://id.atlassian.com/manage-profile/security/api-tokens"
)

// Kind is a kind of account: what it is for, where it is stored and which variables override it.
type Kind struct {
	// Name is used in commands, keychain paths and the config file, e.g. "forge".
	Name string
	// Title names the kind in messages, e.g. "Forge".
	Title string
	// EnvEmail and EnvToken, set together, override all other sources, e.g. in CI.
	EnvEmail string
	EnvToken string
	// Requirements describes the account to the user before logging in.
	Requirements string
}

// Forge is the account the Forge CLI deploys with. It is handed to every forge command as
// FORGE_EMAIL / FORGE_API_TOKEN, the Forge CLI's own variables, so no 'forge login' is needed.
var Forge = &Kind{
	Name:     "forge",
	Title:    "Forge",
	EnvEmail: "FORGE_EMAIL",
	EnvToken: "FORGE_API_TOKEN",
	Requirements: `forgecli needs the Atlassian account that deploys your Forge apps, the same one 'forge login' takes:

  email       the email address of the Atlassian account
  API token   a scoped API token for Forge, created at
              ` + TokenURL + `
              with "Create API token with scopes", app "Forge", the recommended scopes,
              and an expiry you are willing to renew (forgecli does not warn before it expires)
  access      the account must own the apps (or be a contributor allowed to deploy them),
              and be an admin of the sites whose installations a release upgrades
`,
}

// Marketplace is the account reading the Marketplace versions a production deployment creates,
// and setting their release notes. Scoped tokens can't be created for the Marketplace API yet, so
// it needs a classic token of its own.
var Marketplace = &Kind{
	Name:     "marketplace",
	Title:    "Marketplace",
	EnvEmail: "FORGECLI_MARKETPLACE_EMAIL",
	EnvToken: "FORGECLI_MARKETPLACE_API_TOKEN",
	Requirements: `Optional: with a Marketplace account, forgecli reads the version (e.g. 3.14.0) Marketplace creates for a
production deployment and puts it into the release tag, and with marketplace.release_notes sets its release
notes. Without one, tags name the Forge major version only.

  email       the email address of the Atlassian account
  API token   a classic API token without scopes, created at
              ` + TokenURL + `
              with "Create API token", and an expiry you are willing to renew. Atlassian offers no
              Marketplace scope for scoped tokens yet, so a classic token is the only kind the
              Marketplace API accepts
  access      the account must belong to the Marketplace partner (vendor) account listing the apps,
              with access to their versions (and allowed to edit them for marketplace.release_notes)
`,
}

// Kinds are all kinds, in the order they are shown.
var Kinds = []*Kind{Forge, Marketplace}

// KindByName returns the kind called name.
func KindByName(name string) (*Kind, error) {
	for _, k := range Kinds {
		if k.Name == name {
			return k, nil
		}
	}
	return nil, fmt.Errorf("unknown account kind %q: use forge or marketplace", name)
}

// Keychain holds forgecli's secrets in the OS keyring.
var Keychain = keychain.New("forgecli")

// ErrNoCredentials is returned when no source provides an account.
var ErrNoCredentials = errors.New("no Atlassian credentials found")

// EmailPath and TokenPath are the keychain paths of an alias' account, e.g. service
// "forgecli.forge.default.api_token".
func (k *Kind) EmailPath(alias string) string { return k.Name + "." + alias + ".email" }
func (k *Kind) TokenPath(alias string) string { return k.Name + "." + alias + ".api_token" }

// aliasesPath lists the aliases stored in the keychain, as keyrings can't enumerate.
func (k *Kind) aliasesPath() string { return k.Name + ".aliases" }

var aliasRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ValidateAlias checks that alias is usable as part of a keychain path.
func ValidateAlias(alias string) error {
	if !aliasRe.MatchString(alias) {
		return fmt.Errorf("invalid alias %q: use letters, digits and . _ -", alias)
	}
	return nil
}

// ValidateEmail rejects values that can't be an account email.
func ValidateEmail(email string) error {
	if !strings.Contains(email, "@") || strings.ContainsAny(email, " \t") {
		return fmt.Errorf("invalid email %q", email)
	}
	return nil
}

// Source describes where credentials came from.
type Source int

const (
	SourceEnv Source = iota + 1
	SourceKeyring
	SourceConfig
)

// Credentials is a resolved Atlassian account.
type Credentials struct {
	Kind     *Kind
	Email    string
	APIToken string
	Source   Source
	// Alias is empty for SourceEnv, which ignores aliases.
	Alias string
	// Reason tells why Alias was chosen, e.g. "the only alias".
	Reason string
}

// Where describes the source, e.g. "OS keyring (alias default)".
func (c Credentials) Where() string {
	switch c.Source {
	case SourceEnv:
		return "environment variables " + c.Kind.EnvEmail + "/" + c.Kind.EnvToken
	case SourceKeyring:
		return fmt.Sprintf("OS keyring (alias %s)", c.Alias)
	default:
		return fmt.Sprintf("%s.%s in the config file", c.Kind.Name, c.Alias)
	}
}

// Env returns the variables the account is handed over in: for Forge, those the Forge CLI reads.
func (c Credentials) Env() []string {
	return []string{c.Kind.EnvEmail + "=" + c.Email, c.Kind.EnvToken + "=" + c.APIToken}
}

// Request describes which credentials to resolve.
type Request struct {
	ConfigPath string
	// Alias forces an alias, e.g. from --alias. May be empty.
	Alias string
	// Ask lets the user pick an alias if several exist without a default. nil means fail.
	Ask func(aliases []string) (string, error)
}

const (
	reasonFlag    = "set with --alias"
	reasonOnly    = "the only alias"
	reasonDefault = "the default alias"
	reasonAsked   = "selected"
)

// Resolve returns the account of kind k for req:
//
//  1. the kind's email and token variables, if both are set
//  2. otherwise the account of an alias: req.Alias, the only alias, "default", or one picked via
//     req.Ask. Its values come from the OS keyring, else from <kind>.<alias> in the config.
//
// A notice recommending the OS keyring is written to out for accounts from the config file.
func (k *Kind) Resolve(ctx context.Context, req Request, out io.Writer) (Credentials, error) {
	email, token := strings.TrimSpace(os.Getenv(k.EnvEmail)), strings.TrimSpace(os.Getenv(k.EnvToken))
	switch {
	case email != "" && token != "":
		return Credentials{Kind: k, Email: email, APIToken: token, Source: SourceEnv}, nil
	case email != "" || token != "":
		return Credentials{}, fmt.Errorf("only one of %s and %s is set: set both, or neither to use a stored alias", k.EnvEmail, k.EnvToken)
	}

	if req.Alias != "" {
		if err := ValidateAlias(req.Alias); err != nil {
			return Credentials{}, err
		}
	}
	cfg, err := config.Load(req.ConfigPath)
	if err != nil {
		return Credentials{}, err
	}

	aliases, keychainErr := k.knownAliases(cfg)
	alias, reason, err := selectAlias(req, aliases)
	if err != nil {
		return Credentials{}, err
	}
	c, err := k.resolveAlias(ctx, cfg, alias, keychainErr)
	if err != nil {
		return Credentials{}, err
	}
	c.Reason = reason
	if c.Source == SourceConfig {
		fmt.Fprintf(out, "ℹ the %s account of alias %q comes from the config file. Recommended: run '%s' "+
			"to store it in the OS keyring, then remove %s.%s from the config.\n", k.Title, alias, k.LoginCommand(alias), k.Name, alias)
	}
	return c, nil
}

// ResolveAlias returns the account of one alias, ignoring the kind's variables.
func (k *Kind) ResolveAlias(ctx context.Context, configPath, alias string) (Credentials, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return Credentials{}, err
	}
	return k.resolveAlias(ctx, cfg, alias, nil)
}

func selectAlias(req Request, aliases []string) (alias, reason string, err error) {
	switch {
	case req.Alias != "":
		return req.Alias, reasonFlag, nil
	case len(aliases) == 0:
		return DefaultAlias, "", nil
	case len(aliases) == 1:
		return aliases[0], reasonOnly, nil
	case slices.Contains(aliases, DefaultAlias):
		return DefaultAlias, reasonDefault, nil
	case req.Ask != nil:
		alias, err := req.Ask(aliases)
		return alias, reasonAsked, err
	default:
		return "", "", fmt.Errorf("several aliases exist (%s) and none is %q: choose one with --alias",
			strings.Join(aliases, ", "), DefaultAlias)
	}
}

// resolveAlias reads the account of alias from the OS keyring, else from the config file.
// keychainErr is a known keyring failure, so an unavailable keyring isn't waited for twice.
func (k *Kind) resolveAlias(ctx context.Context, cfg *config.Config, alias string, keychainErr error) (Credentials, error) {
	if keychainErr == nil {
		email, err := Keychain.Get(k.EmailPath(alias))
		if err == nil {
			token, tokenErr := Keychain.Get(k.TokenPath(alias))
			if tokenErr != nil {
				return Credentials{}, fmt.Errorf("%s alias %q: email stored, but no API token: run '%s' again: %w",
					k.Title, alias, k.LoginCommand(alias), tokenErr)
			}
			return Credentials{Kind: k, Email: email, APIToken: token, Source: SourceKeyring, Alias: alias}, nil
		}
		keychainErr = err
	}

	if account, ok := cfg.Accounts(k.Name)[alias]; ok && strings.TrimSpace(account.APIToken) != "" {
		field := k.Name + "." + alias
		email, err := keychain.ResolveRef(ctx, Keychain, strings.TrimSpace(account.Email))
		if err != nil {
			return Credentials{}, fmt.Errorf("%s.email: %w", field, err)
		}
		token, err := keychain.ResolveRef(ctx, Keychain, strings.TrimSpace(account.APIToken))
		if err != nil {
			return Credentials{}, fmt.Errorf("%s.api_token: %w", field, err)
		}
		if err := ValidateEmail(email); err != nil {
			return Credentials{}, fmt.Errorf("%s.email: %w", field, err)
		}
		return Credentials{Kind: k, Email: email, APIToken: token, Source: SourceConfig, Alias: alias}, nil
	}

	msg := fmt.Sprintf("run '%s' to store an account in the OS keyring (recommended), "+
		"or set %s and %s", k.LoginCommand(alias), k.EnvEmail, k.EnvToken)
	if errors.Is(keychainErr, keychain.ErrUnavailable) {
		msg += fmt.Sprintf(" (%v)", keychainErr)
	}
	if alias != DefaultAlias {
		return Credentials{}, fmt.Errorf("%w for %s alias %q: %s", ErrNoCredentials, k.Title, alias, msg)
	}
	return Credentials{}, fmt.Errorf("%w for %s: %s", ErrNoCredentials, k.Title, msg)
}

// knownAliases returns the aliases stored in the keychain or the config, sorted. A keyring
// failure is returned as keychainErr.
func (k *Kind) knownAliases(cfg *config.Config) (aliases []string, keychainErr error) {
	aliases, keychainErr = Keychain.List(k.aliasesPath())
	for alias, account := range cfg.Accounts(k.Name) {
		if strings.TrimSpace(account.APIToken) != "" {
			aliases = append(aliases, alias)
		}
	}
	slices.Sort(aliases)
	return slices.Compact(aliases), keychainErr
}

// Aliases returns the aliases stored in the OS keyring or the config file, sorted.
func (k *Kind) Aliases(configPath string) ([]string, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, err
	}
	aliases, _ := k.knownAliases(cfg)
	return aliases, nil
}

// LoginCommand is the command storing the account of alias.
func (k *Kind) LoginCommand(alias string) string {
	if alias == DefaultAlias || alias == "" {
		return "forgecli auth login " + k.Name
	}
	return "forgecli auth login " + k.Name + " --alias " + alias
}

// Store saves the account of alias in the OS keyring.
func (k *Kind) Store(alias, email, token string) error {
	if err := ValidateAlias(alias); err != nil {
		return err
	}
	if err := ValidateEmail(email); err != nil {
		return err
	}
	for path, value := range map[string]string{k.EmailPath(alias): email, k.TokenPath(alias): token} {
		if err := Keychain.Set(path, value); err != nil {
			return fmt.Errorf("storing credentials in the OS keyring: %w", err)
		}
	}
	if err := Keychain.AddToList(k.aliasesPath(), alias); err != nil {
		return fmt.Errorf("storing credentials in the OS keyring: %w", err)
	}
	return nil
}

// Delete removes the account of alias from the OS keyring. It reports false if none was stored.
func (k *Kind) Delete(alias string) (bool, error) {
	if err := ValidateAlias(alias); err != nil {
		return false, err
	}
	deletedToken, err := Keychain.Delete(k.TokenPath(alias))
	if err != nil {
		return false, fmt.Errorf("removing credentials from the OS keyring: %w", err)
	}
	deletedEmail, err := Keychain.Delete(k.EmailPath(alias))
	if err != nil {
		return deletedToken, fmt.Errorf("removing credentials from the OS keyring: %w", err)
	}
	if err := Keychain.RemoveFromList(k.aliasesPath(), alias); err != nil {
		return deletedToken || deletedEmail, fmt.Errorf("removing credentials from the OS keyring: %w", err)
	}
	return deletedToken || deletedEmail, nil
}

// DeleteAll removes the accounts of all aliases from the OS keyring and returns their aliases.
func (k *Kind) DeleteAll() ([]string, error) {
	aliases, err := Keychain.List(k.aliasesPath())
	if err != nil {
		return nil, fmt.Errorf("removing credentials from the OS keyring: %w", err)
	}
	var deleted []string
	for _, alias := range aliases {
		ok, err := k.Delete(alias)
		if err != nil {
			return deleted, err
		}
		if ok {
			deleted = append(deleted, alias)
		}
	}
	return deleted, nil
}

// KeyringBackend describes the OS keyring in use, e.g. "GNOME Keyring (Secret Service)".
func KeyringBackend(ctx context.Context) (string, error) {
	return Keychain.Backend(ctx)
}
