package forge

import (
	"testing"
	"time"
)

// listOutput is the shape 'forge deploy list --json' prints, with a notice before it.
const listOutput = `A new version of the Forge CLI is available.
[
  {
    "createdAt": "2026-11-05T05:42:39.892Z",
    "createdBy": "Jane Doe",
    "environmentKey": "production",
    "majorVersion": "2",
    "status": "Success",
    "buildTag": "N/A"
  },
  {
    "createdAt": "2026-12-04T10:00:00.000Z",
    "createdBy": "Jane Doe",
    "environmentKey": "production",
    "majorVersion": "3",
    "status": "Success",
    "buildTag": "20261204-1-abc1234"
  },
  {
    "createdAt": "2026-12-04T11:00:00.000Z",
    "createdBy": "Jane Doe",
    "environmentKey": "production",
    "majorVersion": "3",
    "status": "Failed",
    "buildTag": "N/A"
  },
  {
    "createdAt": "2026-12-04T12:00:00.000Z",
    "createdBy": "Jane Doe",
    "environmentKey": "staging",
    "majorVersion": "7",
    "status": "Success",
    "buildTag": "N/A"
  }
]`

func TestParseAndFind(t *testing.T) {
	list, err := ParseDeployments(listOutput)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 4 {
		t.Fatalf("got %d deployments", len(list))
	}

	d, err := FindDeployment(list, "production", "20261204-1-abc1234", time.Time{})
	if err != nil || d.MajorVersion != "3" {
		t.Fatalf("by build tag: got %+v, %v", d, err)
	}

	since := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	d, err = FindDeployment(list, "production", "", since)
	if err != nil || d.BuildTag != "20261204-1-abc1234" {
		t.Fatalf("since, failed one skipped: got %+v, %v", d, err)
	}

	if _, err := FindDeployment(list, "production", "", since.Add(5*time.Hour)); err == nil {
		t.Fatal("expected no deployment after the cut-off")
	}
	if _, err := FindDeployment(list, "production", "missing", time.Time{}); err == nil {
		t.Fatal("expected no deployment with an unknown build tag")
	}
}

func TestParseDeploymentsWithoutJSON(t *testing.T) {
	if _, err := ParseDeployments("Error: not logged in"); err == nil {
		t.Fatal("expected an error")
	}
}
