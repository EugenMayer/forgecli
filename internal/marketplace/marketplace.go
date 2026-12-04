// Package marketplace reads app versions from the Atlassian Marketplace REST API (v3).
package marketplace

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// DefaultBaseURL is the Marketplace v3 API root; its paths start with /rest/3.
const DefaultBaseURL = "https://api.atlassian.com/marketplace"

// BaseURLEnv overrides DefaultBaseURL, e.g. for a proxy or a test server.
const BaseURLEnv = "FORGECLI_MARKETPLACE_URL"

// maxPages bounds paging through an app's versions (50 per page).
const maxPages = 40

// Client reads versions with basic auth, as the Marketplace API takes an account's email and an
// API token.
type Client struct {
	BaseURL  string
	Email    string
	APIToken string
	HTTP     *http.Client

	mu          sync.Mutex
	softwareIDs map[string]string
}

// Version is the part of a Marketplace app version forgecli uses.
type Version struct {
	// Name is the version customers see, e.g. "3.14.0".
	Name        string `json:"versionNumber"`
	BuildNumber int64  `json:"buildNumber"`
	// Status is the version's state, e.g. "active" or "auto-approved".
	Status    string `json:"state"`
	CreatedAt string `json:"createdAt"`
}

// ErrNoVersion is returned for apps without any version yet.
var ErrNoVersion = errors.New("the app has no Marketplace version yet")

// Latest returns the cloud version of the app with key appKey with the highest build number.
// The API lists versions by descending build number, though it does not document an order: a
// first page in that order ends the search, any other order reads every page.
func (c *Client) Latest(ctx context.Context, appKey string) (Version, error) {
	id, err := c.SoftwareID(ctx, appKey)
	if err != nil {
		return Version{}, err
	}
	var latest Version
	next := "/rest/3/app-software/" + url.PathEscape(id) + "/versions?limit=50"
	for page := 0; next != "" && page < maxPages; page++ {
		var resp struct {
			Links    struct{ Next string } `json:"links"`
			Versions []Version             `json:"versions"`
		}
		if err := c.getJSON(ctx, next, appKey, &resp); err != nil {
			return Version{}, err
		}
		for _, v := range resp.Versions {
			if v.BuildNumber > latest.BuildNumber {
				latest = v
			}
		}
		if page == 0 && descending(resp.Versions) {
			break
		}
		next = apiPath(resp.Links.Next)
	}
	if latest.Name == "" {
		return Version{}, fmt.Errorf("Marketplace app %q: %w", appKey, ErrNoVersion)
	}
	return latest, nil
}

func descending(versions []Version) bool {
	for i := 1; i < len(versions); i++ {
		if versions[i].BuildNumber >= versions[i-1].BuildNumber {
			return false
		}
	}
	return true
}

// apiPath turns a paging link of a response into a path below the base URL. The API returns
// them without the /rest/3 prefix its paths have.
func apiPath(link string) string {
	if link == "" || strings.HasPrefix(link, "/rest/") || strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") {
		return link
	}
	return "/rest/3" + link
}

// Versions returns up to n cloud versions of the app, newest (highest build number) first.
func (c *Client) Versions(ctx context.Context, appKey string, n int) ([]Version, error) {
	id, err := c.SoftwareID(ctx, appKey)
	if err != nil {
		return nil, err
	}
	var all []Version
	next := "/rest/3/app-software/" + url.PathEscape(id) + "/versions?limit=50"
	for page := 0; next != "" && page < maxPages; page++ {
		var resp struct {
			Links    struct{ Next string } `json:"links"`
			Versions []Version             `json:"versions"`
		}
		if err := c.getJSON(ctx, next, appKey, &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.Versions...)
		if len(all) >= n && descending(resp.Versions) {
			break
		}
		next = apiPath(resp.Links.Next)
	}
	slices.SortFunc(all, func(a, b Version) int { return cmp.Compare(b.BuildNumber, a.BuildNumber) })
	return all[:min(n, len(all))], nil
}

// FindVersion returns the cloud version of the app named versionNumber, e.g. "9.12.0", searching
// from the newest. Several versions may carry the same number; the newest wins.
func (c *Client) FindVersion(ctx context.Context, appKey, versionNumber string) (Version, error) {
	id, err := c.SoftwareID(ctx, appKey)
	if err != nil {
		return Version{}, err
	}
	var found Version
	next := "/rest/3/app-software/" + url.PathEscape(id) + "/versions?limit=50"
	for page := 0; next != "" && page < maxPages; page++ {
		var resp struct {
			Links    struct{ Next string } `json:"links"`
			Versions []Version             `json:"versions"`
		}
		if err := c.getJSON(ctx, next, appKey, &resp); err != nil {
			return Version{}, err
		}
		for _, v := range resp.Versions {
			if v.Name == versionNumber && v.BuildNumber > found.BuildNumber {
				found = v
			}
		}
		if found.Name != "" && descending(resp.Versions) {
			break
		}
		next = apiPath(resp.Links.Next)
	}
	if found.Name == "" {
		return Version{}, fmt.Errorf("Marketplace app %q has no cloud version %s", appKey, versionNumber)
	}
	return found, nil
}

// VersionByBuild returns the cloud version of the app with buildNumber.
func (c *Client) VersionByBuild(ctx context.Context, appKey string, buildNumber int64) (Version, error) {
	path, err := c.versionPath(ctx, appKey, buildNumber)
	if err != nil {
		return Version{}, err
	}
	var v Version
	if err := c.getJSON(ctx, path, appKey, &v); err != nil {
		return Version{}, err
	}
	return v, nil
}

// SoftwareID returns the id of the app's cloud software, by which the API addresses its versions.
func (c *Client) SoftwareID(ctx context.Context, appKey string) (string, error) {
	c.mu.Lock()
	id, ok := c.softwareIDs[appKey]
	c.mu.Unlock()
	if ok {
		return id, nil
	}
	var mappings []struct {
		AppSoftwareID string `json:"appSoftwareId"`
		Hosting       string `json:"hosting"`
	}
	if err := c.getJSON(ctx, "/rest/3/app-software/app-key/"+url.PathEscape(appKey)+"?hosting=cloud", appKey, &mappings); err != nil {
		return "", err
	}
	for _, m := range mappings {
		if m.Hosting == "cloud" && m.AppSoftwareID != "" {
			c.mu.Lock()
			if c.softwareIDs == nil {
				c.softwareIDs = map[string]string{}
			}
			c.softwareIDs[appKey] = m.AppSoftwareID
			c.mu.Unlock()
			return m.AppSoftwareID, nil
		}
	}
	return "", fmt.Errorf("Marketplace app %q has no cloud software (wrong key, or the account can't see it)", appKey)
}

func (c *Client) getJSON(ctx context.Context, path, appKey string, out any) error {
	resp, body, err := c.Get(ctx, path)
	if err != nil {
		return err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("Marketplace app %q not found (wrong key, or the account can't see it)", appKey)
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("Marketplace API refused the account (%s): it needs an API token of a member of the partner account", resp.Status)
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("Marketplace API: %s: %s", resp.Status, truncate(string(body), 200))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("parsing the Marketplace response for %q: %w", appKey, err)
	}
	return nil
}

// Get sends an authenticated GET and returns the response with its body, read up to 1 MiB. Any
// status is returned without an error. path is either relative to the base URL, starting with
// /rest/, or an absolute URL.
func (c *Client) Get(ctx context.Context, path string) (*http.Response, []byte, error) {
	return c.do(ctx, http.MethodGet, path, nil)
}

func (c *Client) do(ctx context.Context, method, path string, body []byte) (*http.Response, []byte, error) {
	u := path
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		base := c.BaseURL
		if base == "" {
			base = DefaultBaseURL
		}
		u = strings.TrimSuffix(base, "/") + path
	}
	var reqBody io.Reader
	if body != nil {
		reqBody = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reqBody)
	if err != nil {
		return nil, nil, err
	}
	req.SetBasicAuth(c.Email, c.APIToken)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("Marketplace API: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, nil, fmt.Errorf("Marketplace API: reading the response: %w", err)
	}
	return resp, respBody, nil
}

// WaitForNew polls Latest until it returns a version other than before, and returns it. Forge
// creates the Marketplace version after the deployment, so it may take a while to appear.
func (c *Client) WaitForNew(ctx context.Context, appKey string, before Version, timeout, interval time.Duration) (Version, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var lastErr error
	for {
		v, err := c.Latest(ctx, appKey)
		switch {
		case err == nil && (v.BuildNumber != before.BuildNumber || v.Name != before.Name):
			return v, nil
		case err != nil:
			lastErr = err
		}
		select {
		case <-ctx.Done():
			if lastErr != nil && !errors.Is(lastErr, context.DeadlineExceeded) {
				return Version{}, fmt.Errorf("no new Marketplace version of %q within %s: %w", appKey, timeout, lastErr)
			}
			return Version{}, fmt.Errorf("no new Marketplace version of %q within %s, the latest is still %s", appKey, timeout, before.Name)
		case <-time.After(interval):
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
