package marketplace

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeAPI serves one app with key com.acme.app over two pages, the first not in descending order
// so both are read; latest returns the versions JSON of the second page.
func fakeAPI(t *testing.T, latest func() string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "vendor@example.com" || pass != "token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/rest/3/app-software/app-key/com.acme.app":
			_, _ = w.Write([]byte(`[{"appSoftwareId":"dc-id","hosting":"datacenter"},{"appSoftwareId":"cloud-id","hosting":"cloud","complianceBoundaries":["commercial"]}]`))
		case r.URL.Path == "/rest/3/app-software/cloud-id/versions" && r.URL.Query().Get("cursor") == "":
			_, _ = w.Write([]byte(`{"links":{"next":"/app-software/cloud-id/versions?cursor=p2"},"versions":[
				{"versionNumber":"3.2.0","buildNumber":2,"state":"active"},{"versionNumber":"3.13.0","buildNumber":13,"state":"active"}]}`))
		case r.URL.Path == "/rest/3/app-software/cloud-id/versions" && r.URL.Query().Get("cursor") == "p2":
			_, _ = w.Write([]byte(`{"links":{},"versions":[` + latest() + `]}`))
		case strings.HasPrefix(r.URL.Path, "/rest/3/app-software/app-key/"):
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
}

func TestLatest(t *testing.T) {
	srv := fakeAPI(t, func() string { return `{"versionNumber":"3.14.0","buildNumber":14,"state":"auto-approved"}` })
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, Email: "vendor@example.com", APIToken: "token"}
	v, err := c.Latest(context.Background(), "com.acme.app")
	if err != nil || v.Name != "3.14.0" || v.BuildNumber != 14 || v.Status != "auto-approved" {
		t.Fatalf("got %+v, %v", v, err)
	}

	if _, err := c.Latest(context.Background(), "com.acme.other"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown app: got %v", err)
	}
	bad := &Client{BaseURL: srv.URL, Email: "vendor@example.com", APIToken: "wrong"}
	if _, err := bad.Latest(context.Background(), "com.acme.app"); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("refused token: got %v", err)
	}
}

func TestLatestWithoutVersions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/rest/3/app-software/app-key/") {
			_, _ = w.Write([]byte(`[{"appSoftwareId":"x","hosting":"cloud"}]`))
			return
		}
		_, _ = w.Write([]byte(`{"links":{},"versions":[]}`))
	}))
	defer srv.Close()
	if _, err := (&Client{BaseURL: srv.URL}).Latest(context.Background(), "k"); !errors.Is(err, ErrNoVersion) {
		t.Fatalf("got %v", err)
	}
}

func TestWaitForNew(t *testing.T) {
	var calls atomic.Int32
	srv := fakeAPI(t, func() string {
		if calls.Add(1) < 3 {
			return ""
		}
		return `{"versionNumber":"3.14.0","buildNumber":14}`
	})
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, Email: "vendor@example.com", APIToken: "token"}
	before := Version{Name: "3.13.0", BuildNumber: 13}
	v, err := c.WaitForNew(context.Background(), "com.acme.app", before, time.Second, 10*time.Millisecond)
	if err != nil || v.Name != "3.14.0" {
		t.Fatalf("got %+v, %v", v, err)
	}

	calls.Store(-1000)
	if _, err := c.WaitForNew(context.Background(), "com.acme.app", before, 50*time.Millisecond, 10*time.Millisecond); err == nil {
		t.Fatal("expected a timeout")
	}
}

func TestLatestStopsAtDescendingFirstPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/rest/3/app-software/app-key/"):
			_, _ = w.Write([]byte(`[{"appSoftwareId":"x","hosting":"cloud"}]`))
		case r.URL.Query().Get("cursor") == "":
			_, _ = w.Write([]byte(`{"links":{"next":"/app-software/x/versions?cursor=p2"},"versions":[
				{"versionNumber":"2.12.0","buildNumber":20140911},{"versionNumber":"2.11.0","buildNumber":20140871}]}`))
		default:
			t.Error("read a second page although the first was in descending order")
		}
	}))
	defer srv.Close()
	v, err := (&Client{BaseURL: srv.URL}).Latest(context.Background(), "k")
	if err != nil || v.Name != "2.12.0" {
		t.Fatalf("got %+v, %v", v, err)
	}
}

func TestAPIPath(t *testing.T) {
	for in, want := range map[string]string{
		"":                                  "",
		"/app-software/x/versions?cursor=c": "/rest/3/app-software/x/versions?cursor=c",
		"/rest/3/app-software/x/versions":   "/rest/3/app-software/x/versions",
		"https://example.com/rest/3/x":      "https://example.com/rest/3/x",
	} {
		if got := apiPath(in); got != want {
			t.Errorf("apiPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFindVersion(t *testing.T) {
	srv := fakeAPI(t, func() string { return `{"versionNumber":"3.14.0","buildNumber":14}` })
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Email: "vendor@example.com", APIToken: "token"}
	if v, err := c.FindVersion(context.Background(), "com.acme.app", "3.2.0"); err != nil || v.BuildNumber != 2 {
		t.Fatalf("got %+v, %v", v, err)
	}
	if v, err := c.FindVersion(context.Background(), "com.acme.app", "3.14.0"); err != nil || v.BuildNumber != 14 {
		t.Fatalf("second page: got %+v, %v", v, err)
	}
	if _, err := c.FindVersion(context.Background(), "com.acme.app", "1.0.0"); err == nil {
		t.Fatal("expected an unknown version to fail")
	}
}

func TestVersions(t *testing.T) {
	srv := fakeAPI(t, func() string { return `{"versionNumber":"3.14.0","buildNumber":14}` })
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Email: "vendor@example.com", APIToken: "token"}
	vs, err := c.Versions(context.Background(), "com.acme.app", 2)
	if err != nil || len(vs) != 2 || vs[0].Name != "3.14.0" || vs[1].Name != "3.13.0" {
		t.Fatalf("got %+v, %v", vs, err)
	}
}
