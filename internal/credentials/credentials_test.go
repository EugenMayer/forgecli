package credentials

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EugenMayer/ghcli/pkg/keychain"
)

// isolate replaces the OS keyring with an in-memory one and clears env and config.
func isolate(t *testing.T) string {
	t.Helper()
	t.Cleanup(keychain.MockInit())
	for _, k := range Kinds {
		t.Setenv(k.EnvEmail, "")
		t.Setenv(k.EnvToken, "")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

func writeConfig(t *testing.T, home, content string) string {
	t.Helper()
	path := filepath.Join(home, ".forgecli", "config.yml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResolveEnvWins(t *testing.T) {
	isolate(t)
	if err := Forge.Store(DefaultAlias, "me@example.com", "stored"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(Forge.EnvEmail, "ci@example.com")
	t.Setenv(Forge.EnvToken, "from-env")

	c, err := Forge.Resolve(context.Background(), Request{}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if c.Source != SourceEnv || c.Email != "ci@example.com" || c.APIToken != "from-env" {
		t.Fatalf("got %+v", c)
	}
}

func TestResolveHalfEnvFails(t *testing.T) {
	isolate(t)
	t.Setenv(Forge.EnvToken, "only-token")
	if _, err := Forge.Resolve(context.Background(), Request{}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected an error when only FORGE_API_TOKEN is set")
	}
}

func TestResolveAliasSelection(t *testing.T) {
	isolate(t)
	ctx := context.Background()

	if _, err := Forge.Resolve(ctx, Request{}, &bytes.Buffer{}); !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("empty keyring: got %v", err)
	}

	if err := Forge.Store("ci", "ci@example.com", "t-ci"); err != nil {
		t.Fatal(err)
	}
	c, err := Forge.Resolve(ctx, Request{}, &bytes.Buffer{})
	if err != nil || c.Alias != "ci" || c.Reason != reasonOnly {
		t.Fatalf("only alias: got %+v, %v", c, err)
	}

	if err := Forge.Store("me", "me@example.com", "t-me"); err != nil {
		t.Fatal(err)
	}
	if _, err := Forge.Resolve(ctx, Request{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "--alias") {
		t.Fatalf("two aliases without default: got %v", err)
	}
	c, err = Forge.Resolve(ctx, Request{Ask: func([]string) (string, error) { return "me", nil }}, &bytes.Buffer{})
	if err != nil || c.Email != "me@example.com" || c.Reason != reasonAsked {
		t.Fatalf("asked: got %+v, %v", c, err)
	}

	if err := Forge.Store(DefaultAlias, "default@example.com", "t-default"); err != nil {
		t.Fatal(err)
	}
	c, err = Forge.Resolve(ctx, Request{}, &bytes.Buffer{})
	if err != nil || c.Alias != DefaultAlias {
		t.Fatalf("default alias: got %+v, %v", c, err)
	}
	c, err = Forge.Resolve(ctx, Request{Alias: "ci"}, &bytes.Buffer{})
	if err != nil || c.APIToken != "t-ci" || c.Reason != reasonFlag {
		t.Fatalf("--alias: got %+v, %v", c, err)
	}
}

func TestResolveFromConfig(t *testing.T) {
	home := isolate(t)
	t.Setenv("MY_FORGE_TOKEN", "t-from-ref")
	path := writeConfig(t, home, "forge:\n  default:\n    email: me@example.com\n    api_token: env:MY_FORGE_TOKEN\n")

	var out bytes.Buffer
	c, err := Forge.Resolve(context.Background(), Request{ConfigPath: path}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if c.Source != SourceConfig || c.APIToken != "t-from-ref" {
		t.Fatalf("got %+v", c)
	}
	if !strings.Contains(out.String(), "forgecli auth login forge") {
		t.Fatalf("expected a keyring recommendation, got %q", out.String())
	}
}

func TestStoreAndDelete(t *testing.T) {
	isolate(t)
	if err := Forge.Store("me", "not-an-email", "t"); err == nil {
		t.Fatal("expected an invalid email to be refused")
	}
	if err := Forge.Store("me", "me@example.com", "t"); err != nil {
		t.Fatal(err)
	}
	if aliases, _ := Forge.Aliases(""); len(aliases) != 1 || aliases[0] != "me" {
		t.Fatalf("aliases: %v", aliases)
	}
	if ok, err := Forge.Delete("me"); !ok || err != nil {
		t.Fatalf("delete: %v %v", ok, err)
	}
	if ok, _ := Forge.Delete("me"); ok {
		t.Fatal("second delete reported a removal")
	}
	if aliases, _ := Forge.Aliases(""); len(aliases) != 0 {
		t.Fatalf("aliases after delete: %v", aliases)
	}
}

func TestEnv(t *testing.T) {
	env := Credentials{Kind: Forge, Email: "a@b.c", APIToken: "x"}.Env()
	if env[0] != "FORGE_EMAIL=a@b.c" || env[1] != "FORGE_API_TOKEN=x" {
		t.Fatalf("got %v", env)
	}
}

func TestKindsAreSeparate(t *testing.T) {
	isolate(t)
	ctx := context.Background()
	if err := Marketplace.Store(DefaultAlias, "vendor@example.com", "classic"); err != nil {
		t.Fatal(err)
	}
	if _, err := Forge.Resolve(ctx, Request{}, &bytes.Buffer{}); !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("a Marketplace account must not serve Forge: %v", err)
	}
	c, err := Marketplace.Resolve(ctx, Request{}, &bytes.Buffer{})
	if err != nil || c.APIToken != "classic" || c.Kind != Marketplace {
		t.Fatalf("got %+v, %v", c, err)
	}
	t.Setenv(Forge.EnvEmail, "ci@example.com")
	t.Setenv(Forge.EnvToken, "forge-token")
	if c, _ := Marketplace.Resolve(ctx, Request{}, &bytes.Buffer{}); c.Source != SourceKeyring {
		t.Fatalf("Forge variables must not override the Marketplace account: %+v", c)
	}
	if _, err := KindByName("bitbucket"); err == nil {
		t.Fatal("expected an unknown kind to be refused")
	}
}
