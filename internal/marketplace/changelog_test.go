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
	if cl["releaseSummary"] != "Dark mode" || cl["releaseNotes"] != "Dark mode\n\n- dark theme\n- fixes" {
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
	if cl.ReleaseSummary != "Bulk edit" || cl.ReleaseNotes != "Bulk edit  \nmore" {
		t.Fatalf("%+v", cl)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
