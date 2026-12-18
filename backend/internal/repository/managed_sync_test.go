package repository

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestManagedSyncProbeAge(t *testing.T) {
	now := time.Now().UTC()
	old := now.Add(-4 * time.Hour)
	stale := cloudRun{ID: 30, Status: "completed", Conclusion: "success", Created: old}
	failed := stale
	failed.Conclusion = "failure"
	for _, tc := range []struct {
		name      string
		probe     cloudRun
		ahead     bool
		published time.Time
		want      string
	}{
		{"already published", stale, false, old, "ready"},
		{"no recent probe and current", cloudRun{}, false, old, "ready"},
		{"just released", stale, true, now, "detected"},
		{"waiting for first check", cloudRun{}, true, now, "detected"},
		{"missed release", stale, true, old, "delayed"},
		{"no probe for pending release", cloudRun{}, true, old, "delayed"},
		{"old check failed", failed, false, old, "failed"},
		{"pending check failed", failed, true, old, "failed"},
		{"running", cloudRun{ID: 31, Status: "in_progress", Created: now}, true, old, "syncing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, syncProbePhase(tc.probe, tc.ahead, tc.published))
		})
	}
}

func TestManagedSyncFromCloud(t *testing.T) {
	for _, tc := range []struct {
		phase, published, job, result string
		stale, draft                  bool
	}{
		{"ready", "0.2.30-r17", "", "success", false, false},
		{"detected", "0.2.29", "", "success", false, false},
		{"conflict", "0.2.29", "", "success", false, true},
		{"ready", "0.2.30-r75", "", "success", true, false},
		{"delayed", "0.2.29-r74", "", "success", true, false},
		{"failed", "0.2.30", "", "failure", false, false},
		{"testing", "0.2.29", "verify", "", false, false},
		{"building", "0.2.30", "publish", "", false, false},
		{"merging", "0.2.29", "merge-upstream", "", false, false},
	} {
		t.Run(tc.phase+"/"+tc.published, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				stamp := time.Now()
				if tc.stale {
					stamp = stamp.Add(-time.Hour)
				}
				switch r.URL.Path {
				case "/repos/Wei-Shaw/sub2api/releases/latest":
					_, _ = w.Write([]byte(`{"tag_name":"v0.2.30"}`))
				case "/repos/Zzq123746/zzq_GanglAPI/actions/runs":
					runs := []cloudRun{{ID: 1, Branch: "main", Path: ".github/workflows/gangl-upstream.yml", Created: stamp, Status: "completed", Conclusion: "success"}}
					if tc.job != "" || tc.result == "failure" {
						status := "in_progress"
						if tc.result == "failure" {
							status = "completed"
						}
						runs = append(runs, cloudRun{ID: 2, Branch: "main", Path: ".github/workflows/gangl-release.yml", Created: stamp, Status: status, Conclusion: tc.result})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"workflow_runs": runs})
				case "/repos/Zzq123746/zzq_GanglAPI/actions/runs/2/jobs":
					_ = json.NewEncoder(w).Encode(map[string]any{"jobs": []map[string]string{{"name": tc.job, "status": "in_progress"}}})
				case "/repos/Zzq123746/zzq_GanglAPI/pulls":
					_ = json.NewEncoder(w).Encode([]map[string]bool{{"draft": tc.draft}})
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			c := githubReleaseClient{httpClient: &http.Client{Transport: &testTransport{srv.URL}}}
			data, err := c.FetchManagedSync(context.Background(), tc.published)
			require.NoError(t, err)
			require.Equal(t, tc.phase, data.Phase)
			require.Equal(t, "v0.2.30", data.OfficialVersion)
			require.NotEmpty(t, data.CloudAt)
		})
	}
}
