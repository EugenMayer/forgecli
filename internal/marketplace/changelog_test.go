package marketplace

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const storedVersion = `{"buildNumber":1001341,"versionNumber":"9.11.0","compatibilities":[{"parentSoftwareId":"jira"}],
	"supportedPaymentModel":"paid-via-atlassian","frameworkDetails":{"frameworkId":"forge","attributes":{"appId":"ari:x"}},
	"licenseType":{"id":"commercial","name":"Commercial","link":null},"sourceCodeLicense":{"url":"https://example.com/eula"},
	"changelog":{"releaseSummary":"Minor version update","releaseNotes":"Minor version update"},
	"supported":true,"beta":false,"state":"active","revision":%d,"approvalDetails":null,
	"releaseDetails":{"releasedAt":"2026-12-01T11:57:40Z"},"editionsEnabled":false,"futureField":{"kept":true},
	"createdBy":"me@example.com","createdAt":"2026-12-01T11:57:40Z"}`

func TestSetChangelog(t *testing.T) {
	revision := 2
	conflicts := 1
	var put map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/rest/3/app-software/app-key/"):
			_, _ = w.Write([]byte(`[{"appSoftwareId":"sw","hosting":"cloud"}]`))
		case r.URL.Path == "/rest/3/app-software/sw/versions/1001341" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(strings.Replace(storedVersion, "%d", itoa(revision), 1)))
		case r.URL.Path == "/rest/3/app-software/sw/versions/1001341" && r.Method == http.MethodPut:
			if conflicts > 0 {
				conflicts--
				revision++
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errors":[{"detail":"revision mismatch"}]}`))
				return
			}
			if r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("Content-Type %q", r.Header.Get("Content-Type"))
			}
			body, _ := io.ReadAll(r.Body)
			put = nil
			if err := json.Unmarshal(body, &put); err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write(body)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL}
	if err := c.SetChangelog(context.Background(), "k", 1001341, ChangelogFromNotes("Dark mode\n\n- dark theme\n- fixes")); err != nil {
		t.Fatal(err)
	}
	for _, f := range readOnlyVersionFields {
		if _, ok := put[f]; ok {
			t.Errorf("read-only field %s sent", f)
		}
	}
	cl := put["changelog"].(map[string]any)
	if cl["releaseSummary"] != "Dark mode" || cl["releaseNotes"] != "<p>Dark mode</p><ul><li>dark theme</li><li>fixes</li></ul>" {
		t.Errorf("changelog %v", cl)
	}
	if lt := put["licenseType"].(map[string]any); len(lt) != 1 || lt["id"] != "commercial" {
		t.Errorf("licenseType %v", lt)
	}
	if put["revision"] != float64(3) || put["state"] != "active" || put["futureField"] == nil || put["frameworkDetails"] == nil {
		t.Errorf("fields not kept: %v", put)
	}
}

func TestChangelogFromNotes(t *testing.T) {
	cl := ChangelogFromNotes("\n  Bulk edit  \nmore\n")
	if cl.ReleaseSummary != "Bulk edit" || cl.ReleaseNotes != "<p>Bulk edit<br>more</p>" {
		t.Fatalf("%+v", cl)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestNotesHTML(t *testing.T) {
	for in, want := range map[string]string{
		"Fixes:\n - updated frontend dependencies":              "<p>Fixes:</p><ul><li>updated frontend dependencies</li></ul>",
		"New:\n* bulk edit\n* dark mode\n\nFixes:\n- a < b & c": "<p>New:</p><ul><li>bulk edit</li><li>dark mode</li></ul><p>Fixes:</p><ul><li>a &lt; b &amp; c</li></ul>",
		"one\r\ntwo\n\nthree":                                   "<p>one<br>two</p><p>three</p>",
		"- only\n- items":                                       "<ul><li>only</li><li>items</li></ul>",
		"-5 degrees":                                            "<p>-5 degrees</p>",
	} {
		if got := NotesHTML(in); got != want {
			t.Errorf("NotesHTML(%q)\n got %s\nwant %s", in, got, want)
		}
	}
}

func TestChangelogFromMarkdown(t *testing.T) {
	cl := ChangelogFromNotes("# Heading\nUpdate frontend dependencies\n\nFixes:\n - updated frontend dependencies\n")
	want := Changelog{
		ReleaseSummary: "Heading",
		ReleaseNotes:   "<p>Update frontend dependencies</p><p>Fixes:</p><ul><li>updated frontend dependencies</li></ul>",
	}
	if cl != want {
		t.Fatalf("got %+v", cl)
	}
	cl = ChangelogFromNotes("Bulk edit\n\n## Fixes ##\n- dates")
	if cl.ReleaseSummary != "Bulk edit" || cl.ReleaseNotes != "<p>Bulk edit</p><p><strong>Fixes</strong></p><ul><li>dates</li></ul>" {
		t.Fatalf("got %+v", cl)
	}
	for _, line := range []string{"#hashtag", "#", "####### seven", "- # not"} {
		if _, ok := markdownHeading(line); ok {
			t.Errorf("%q is no heading", line)
		}
	}
}
