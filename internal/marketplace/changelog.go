package marketplace

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Changelog is what customers read about a version on the Marketplace.
type Changelog struct {
	ReleaseSummary string `json:"releaseSummary"`
	ReleaseNotes   string `json:"releaseNotes"`
}

// readOnlyVersionFields are returned when reading a version but refused when writing one.
var readOnlyVersionFields = []string{"approvalDetails", "releaseDetails", "createdAt", "createdBy"}

// ChangelogFromNotes turns release notes into a changelog: the first non-empty line is the
// summary, the whole text the notes.
func ChangelogFromNotes(notes string) Changelog {
	notes = strings.TrimSpace(notes)
	summary, _, _ := strings.Cut(notes, "\n")
	return Changelog{ReleaseSummary: strings.TrimSpace(summary), ReleaseNotes: notes}
}

// Changelog returns the changelog of the version with buildNumber.
func (c *Client) Changelog(ctx context.Context, appKey string, buildNumber int64) (Changelog, error) {
	version, err := c.rawVersion(ctx, appKey, buildNumber)
	if err != nil {
		return Changelog{}, err
	}
	var cl Changelog
	if raw, ok := version["changelog"]; ok {
		if err := json.Unmarshal(raw, &cl); err != nil {
			return Changelog{}, fmt.Errorf("parsing the changelog of %q build %d: %w", appKey, buildNumber, err)
		}
	}
	return cl, nil
}

// SetChangelog replaces the changelog of the version with buildNumber. The API only replaces a
// version as a whole, so the version is read and written back with every other field as it was,
// unknown ones included; a revision conflict with a concurrent edit is retried once.
func (c *Client) SetChangelog(ctx context.Context, appKey string, buildNumber int64, cl Changelog) error {
	var err error
	for range 2 {
		var conflict bool
		if conflict, err = c.setChangelog(ctx, appKey, buildNumber, cl); err == nil || !conflict {
			return err
		}
	}
	return err
}

func (c *Client) setChangelog(ctx context.Context, appKey string, buildNumber int64, cl Changelog) (conflict bool, err error) {
	version, err := c.rawVersion(ctx, appKey, buildNumber)
	if err != nil {
		return false, err
	}
	if err := toUpdateRequest(version); err != nil {
		return false, fmt.Errorf("preparing the update of %q build %d: %w", appKey, buildNumber, err)
	}
	if version["changelog"], err = json.Marshal(cl); err != nil {
		return false, err
	}
	body, err := json.Marshal(version)
	if err != nil {
		return false, err
	}

	path, err := c.versionPath(ctx, appKey, buildNumber)
	if err != nil {
		return false, err
	}
	resp, respBody, err := c.do(ctx, http.MethodPut, path, body)
	if err != nil {
		return false, err
	}
	switch {
	case resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent:
		return false, nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return false, fmt.Errorf("Marketplace API refused to update %q (%s): the account needs to be allowed to edit the app's versions", appKey, resp.Status)
	case resp.StatusCode == http.StatusBadRequest && strings.Contains(strings.ToLower(string(respBody)), "revision"):
		return true, fmt.Errorf("Marketplace API: %q build %d was changed concurrently: %s", appKey, buildNumber, truncate(string(respBody), 300))
	default:
		return false, fmt.Errorf("Marketplace API: updating %q build %d: %s: %s", appKey, buildNumber, resp.Status, truncate(string(respBody), 300))
	}
}

// toUpdateRequest turns a version as read into the body that replaces it: read-only fields are
// dropped, and licenseType, read as {id, name, link}, is written as {id}.
func toUpdateRequest(version map[string]json.RawMessage) error {
	for _, f := range readOnlyVersionFields {
		delete(version, f)
	}
	raw, ok := version["licenseType"]
	if !ok || string(raw) == "null" {
		return nil
	}
	var lt struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &lt); err != nil {
		return fmt.Errorf("licenseType: %w", err)
	}
	var err error
	version["licenseType"], err = json.Marshal(lt)
	return err
}

func (c *Client) rawVersion(ctx context.Context, appKey string, buildNumber int64) (map[string]json.RawMessage, error) {
	path, err := c.versionPath(ctx, appKey, buildNumber)
	if err != nil {
		return nil, err
	}
	var version map[string]json.RawMessage
	if err := c.getJSON(ctx, path, appKey, &version); err != nil {
		return nil, err
	}
	return version, nil
}

func (c *Client) versionPath(ctx context.Context, appKey string, buildNumber int64) (string, error) {
	id, err := c.SoftwareID(ctx, appKey)
	if err != nil {
		return "", err
	}
	return "/rest/3/app-software/" + url.PathEscape(id) + "/versions/" + strconv.FormatInt(buildNumber, 10), nil
}
