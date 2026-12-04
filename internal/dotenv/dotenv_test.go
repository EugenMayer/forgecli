package dotenv

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := `# comment
GOEDIT_URL=https://example.com/path
export FORGE_ENVIRONMENT=staging
QUOTED="a # b"
SINGLE='x y'
TRAILING=value # comment

EMPTY=
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	vars, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"GOEDIT_URL":        "https://example.com/path",
		"FORGE_ENVIRONMENT": "staging",
		"QUOTED":            "a # b",
		"SINGLE":            "x y",
		"TRAILING":          "value",
		"EMPTY":             "",
	}
	for k, v := range want {
		if vars[k] != v {
			t.Errorf("%s: got %q, want %q", k, vars[k], v)
		}
	}
	if len(vars) != len(want) {
		t.Errorf("got %d variables, want %d", len(vars), len(want))
	}
}

func TestLoadRejectsGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("not a variable\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected an error")
	}
}

func TestMerge(t *testing.T) {
	got := Merge([]string{"A=1", "B=2"}, map[string]string{"B": "3", "C": "4"})
	slices.Sort(got)
	if !slices.Equal(got, []string{"A=1", "B=3", "C=4"}) {
		t.Fatalf("got %v", got)
	}
}
