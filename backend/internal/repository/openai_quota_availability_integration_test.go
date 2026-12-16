//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOpenAIQuotaAvailabilityPostgres(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	repo := newAccountRepositoryWithSQL(tx.Client(), tx, nil)
	now := time.Now().UTC().Truncate(time.Second)
	deadline := now.Add(72 * time.Hour)
	stamp := now.Add(-12 * time.Minute)
	exhausted := map[string]any{"codex_5h_used_percent": 0, "codex_7d_used_percent": 100,
		"codex_7d_reset_at": deadline.Format(time.RFC3339), "codex_usage_updated_at": stamp.Format(time.RFC3339)}
	const prefix = "test-codex-availability-"
	create := func(name string, extra map[string]any) *service.Account {
		return mustCreateAccount(t, tx.Client(), &service.Account{Name: prefix + name, Platform: service.PlatformOpenAI, Extra: extra})
	}
	full := create("full", exhausted)
	create("free", nil)
	create("expired", map[string]any{"codex_5h_used_percent": 100, "codex_5h_reset_at": now.Format(time.RFC3339)})
	check := func(limited int) {
		t.Helper()
		counts, err := repo.CountAvailability(ctx, "openai", "", "", prefix, 0, "")
		require.NoError(t, err)
		require.Equal(t, service.AccountAvailabilityCounts{Total: 3, RateLimited: limited, Available: 3 - limited}, counts)
		for key, expected := range map[string]int{"available": 3 - limited, "active": 3 - limited, "rate_limited": limited, "availability_rate_limited": limited} {
			rows, p, err := repo.ListWithFilters(ctx, pagination.PaginationParams{Page: 1, PageSize: 1}, "openai", "", key, prefix, 0, "")
			require.NoError(t, err, key)
			require.EqualValues(t, expected, p.Total, key)
			all, err := repo.ListAllWithFilters(ctx, "openai", "", key, prefix, 0, "")
			require.NoError(t, err)
			require.Len(t, all, expected, key)
			if expected == 1 {
				require.Equal(t, full.ID, rows[0].ID)
			}
		}
	}
	check(1)
	require.NoError(t, repo.SetRateLimited(ctx, full.ID, deadline))
	fresh := map[string]any{"codex_7d_used_percent": 0, "codex_7d_reset_at": now.Add(7 * 24 * time.Hour).Format(time.RFC3339), "codex_usage_updated_at": time.Now().UTC().Format(time.RFC3339Nano)}
	require.NoError(t, repo.UpdateExtra(ctx, full.ID, fresh))
	check(0)
	require.NoError(t, repo.UpdateExtra(ctx, full.ID, exhausted))
	check(0)
	exhausted["codex_credits_snapshot"] = map[string]any{"balance": "42"}
	require.NoError(t, repo.UpdateExtra(ctx, full.ID, exhausted))
	stored, err := repo.GetByID(ctx, full.ID)
	require.NoError(t, err)
	require.Equal(t, exhausted["codex_credits_snapshot"], stored.Extra["codex_credits_snapshot"])
	require.Equal(t, fresh["codex_usage_updated_at"], stored.Extra["codex_usage_updated_at"])
	check(0)
	require.NoError(t, repo.SetRateLimited(ctx, full.ID, now.Add(30*time.Minute)))
	require.NoError(t, repo.UpdateExtra(ctx, full.ID, fresh))
	check(1)
}
