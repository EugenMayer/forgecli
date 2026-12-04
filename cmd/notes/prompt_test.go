package notes

import "testing"

func TestAboveCutLine(t *testing.T) {
	in := "# Updated dependencies\n\nFixes:\n- frontend  \n\n" + cutLine + "\nRelease notes for jira 9.12.0\n"
	if got, want := aboveCutLine(in), "# Updated dependencies\n\nFixes:\n- frontend"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
