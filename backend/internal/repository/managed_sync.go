package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"golang.org/x/mod/semver"
)

const ganglAPI = "https://api.github.com/repos/Zzq123746/zzq_GanglAPI/"

var upstreamStable = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

type cloudRun struct {
	ID         int64     `json:"id"`
	Path       string    `json:"path"`
	Branch     string    `json:"head_branch"`
	Event      string    `json:"event"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	Created    time.Time `json:"created_at"`
}

func (c *githubReleaseClient) ManagedSyncInterval() time.Duration {
	if c.updateGitHubToken != "" {
		return time.Minute
	}
	// Up to 3 requests per snapshot. The host agent also checks GitHub every
	// five minutes, so keep anonymous app polling below the API rate limit.
	return 15 * time.Minute
}

func (c *githubReleaseClient) readCloud(ctx context.Context, path string, target any) error {
	req, err := c.newAPIRequest(ctx, ganglAPI+path)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("cloud status returned %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(target)
}

// A quiet schedule alone does not mean a release is late. Give newly
// published versions a full check window even if the last probe is old.
func syncProbePhase(probe cloudRun, ahead bool, publishedAt time.Time) string {
	const grace = 30 * time.Minute
	switch {
	case probe.Status == "completed" && probe.Conclusion != "success":
		return "failed"
	case !ahead:
		return "ready"
	case (probe.ID == 0 || time.Since(probe.Created) > grace) && time.Since(publishedAt) > grace:
		return "delayed"
	case probe.ID != 0 && probe.Status != "completed" && time.Since(probe.Created) <= grace:
		return "syncing"
	default:
		return "detected"
	}
}

func (c *githubReleaseClient) FetchManagedSync(ctx context.Context, published string) (service.ManagedSyncStatus, error) {
	var data service.ManagedSyncStatus
	official, err := c.FetchLatestRelease(ctx, "Wei-Shaw/sub2api")
	if err != nil {
		return data, err
	}
	if !upstreamStable.MatchString(official.TagName) || !semver.IsValid(official.TagName) || official.Draft || official.Prerelease {
		return data, fmt.Errorf("invalid stable release")
	}
	data.OfficialVersion = official.TagName
	var runs struct {
		Runs []cloudRun `json:"workflow_runs"`
	}
	if err = c.readCloud(ctx, "actions/runs?per_page=40", &runs); err != nil {
		return data, err
	}
	var probe, release cloudRun
	for _, run := range runs.Runs {
		if run.Event == "pull_request" || run.Event == "pull_request_target" {
			continue
		}
		switch run.Path {
		case ".github/workflows/gangl-upstream.yml":
			if run.Branch == "main" && probe.ID == 0 {
				probe = run
			}
		case ".github/workflows/gangl-release.yml":
			if release.ID == 0 && (run.Branch == "main" || run.Branch == "upstream/"+official.TagName) {
				release = run
			}
		}
	}
	if probe.ID != 0 {
		data.CloudAt = probe.Created.UTC().Format(time.RFC3339)
		data.RunID = probe.ID
	}
	version, _, _ := strings.Cut(strings.TrimPrefix(published, "v"), "-")
	if !semver.IsValid("v" + version) {
		return data, fmt.Errorf("invalid published release")
	}
	ahead := semver.Compare(official.TagName, "v"+version) > 0
	publishedAt, _ := time.Parse(time.RFC3339, official.PublishedAt)
	data.Phase = syncProbePhase(probe, ahead, publishedAt)
	// A main build can also be a new GanglAPI revision of the same upstream version.
	if release.ID != 0 && (release.Branch != "main" || !ahead || !release.Created.Before(publishedAt)) {
		switch {
		case release.Status != "completed":
			data.RunID = release.ID
			data.Phase = "testing"
			if time.Since(release.Created) > 90*time.Minute {
				data.Phase = "delayed"
				return data, nil
			}
			var jobs struct {
				Jobs []struct {
					Name   string `json:"name"`
					Status string `json:"status"`
				} `json:"jobs"`
			}
			if err = c.readCloud(ctx, fmt.Sprintf("actions/runs/%d/jobs", release.ID), &jobs); err != nil {
				return data, err
			}
			for _, job := range jobs.Jobs {
				if job.Status != "in_progress" {
					continue
				}
				switch job.Name {
				case "publish":
					data.Phase = "building"
				case "merge-upstream":
					data.Phase = "merging"
				}
			}
			return data, nil
		case release.Conclusion != "success" && (ahead || release.Branch == "main"):
			data.RunID = release.ID
			data.Phase = "failed"
			return data, nil
		case ahead && release.Branch != "main" && time.Since(release.Created) < 45*time.Minute && data.Phase == "detected":
			data.Phase = "merging"
			data.RunID = release.ID
		}
	}
	if ahead {
		var prs []struct {
			Draft bool `json:"draft"`
		}
		if err = c.readCloud(ctx, "pulls?state=open&base=main&head=Zzq123746:upstream%2F"+official.TagName, &prs); err != nil {
			return data, err
		}
		if len(prs) > 0 && prs[0].Draft {
			data.Phase = "conflict"
		} else if data.Phase == "detected" && !publishedAt.IsZero() && time.Since(publishedAt) > 90*time.Minute {
			data.Phase = "delayed"
		}
	}
	return data, nil
}
