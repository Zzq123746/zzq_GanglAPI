//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestScopedPoolHistorySingleQuery(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := newAccountRepositoryWithSQL(nil, db, nil)
	principal := &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{
		{Permissions: []string{"accounts.read"}, AccountTypes: []string{"oauth"}, GroupIDs: []int64{3}},
		{Permissions: []string{"accounts.stats.read"}, AccountTypes: []string{"oauth"}, GroupIDs: []int64{5}},
	}}}
	ctx := adminaccess.WithPrincipal(context.Background(), principal)
	mock.ExpectQuery(`WITH authorized AS .*"deleted_at" IS NULL.*\$5.*\$6.*\$7.*\$8.*date_bin.*\$4::timestamptz.*JOIN usage_logs`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "oauth", int64(3), "oauth", int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{"platform", "ids", "days", "hours"}).
			AddRow("anthropic", "{9}", "[]", "[]").
			AddRow("openai", "{3,7}", `[{"date":"2026-03-02","requests":3,"tokens":41}]`, `[{"at":1772409600,"requests":3,"tokens":41}]`))
	result, err := repo.ScopedPoolHistory(ctx)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	today, err := time.Parse(time.DateOnly, result.Today)
	require.NoError(t, err)
	require.Equal(t, today.AddDate(0, 0, -89).Format(time.DateOnly), result.Start)
	require.NotEmpty(t, result.Timezone)
	require.Positive(t, result.CurrentHour)
	require.Equal(t, []service.PoolHistoryPlatform{
		{Platform: "anthropic", Accounts: 1, AccountIDs: []int64{9}, Days: []service.PoolHistoryDay{}, Hours: []service.PoolHistoryHour{}},
		{Platform: "openai", Accounts: 2, AccountIDs: []int64{3, 7},
			Days:  []service.PoolHistoryDay{{Date: "2026-03-02", Requests: 3, Tokens: 41}},
			Hours: []service.PoolHistoryHour{{At: 1772409600, Requests: 3, Tokens: 41}},
		},
	}, result.Platforms)
}

func TestScopedPoolHistoryHourBoundary(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	first := time.Date(2026, time.November, 1, 5, 27, 59, 999, time.UTC).In(zone)
	second := first.Add(time.Hour)
	require.Equal(t, "01:00 -0400", poolHistoryHour(first).Format("15:04 -0700"))
	require.Equal(t, "01:00 -0500", poolHistoryHour(second).Format("15:04 -0700"))
	require.Equal(t, time.Hour, poolHistoryHour(second).Sub(poolHistoryHour(first)))
	india, err := time.LoadLocation("Asia/Kolkata")
	require.NoError(t, err)
	require.Equal(t, "10:00:00 +0530", poolHistoryHour(first.In(india)).Format("15:04:05 -0700"))
}
