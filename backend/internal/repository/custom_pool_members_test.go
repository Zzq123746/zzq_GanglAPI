//go:build unit

package repository

import (
	"context"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestScopedPoolMembersSingleQuery(t *testing.T) {
	matcher := sqlmock.QueryMatcherFunc(func(expected, actual string) error {
		for _, forbidden := range []string{"credentials", "extra", "error_message", "usage_logs"} {
			require.NotContains(t, strings.ToLower(actual), forbidden)
		}
		return sqlmock.QueryMatcherRegexp.Match(expected, actual)
	})
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	require.NoError(t, err)
	defer db.Close()
	repo := newAccountRepositoryWithSQL(nil, db, nil)
	ctx := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{
		{Permissions: []string{"accounts.read"}, AccountTypes: []string{"oauth"}, GroupIDs: []int64{3}},
		{Permissions: []string{"accounts.stats.read"}, AccountTypes: []string{"oauth"}, GroupIDs: []int64{5}},
	}}})
	mock.ExpectQuery(`WITH authorized AS .*"deleted_at" IS NULL.*\$1.*\$2.*\$3.*\$4.*array_agg\(id ORDER BY id\).*GROUP BY platform ORDER BY platform`).
		WithArgs("oauth", int64(3), "oauth", int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{"platform", "ids", "available", "limited", "failed", "disabled", "expiring"}).
			AddRow("anthropic", "{9}", 1, 0, 0, 0, 0).
			AddRow("openai", "{3,7,8,10,12,13,14}", 2, 1, 1, 3, 1))
	result, err := repo.ScopedPoolMembers(ctx)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	require.Equal(t, []service.PoolMembers{
		{Platform: "anthropic", AccountIDs: []int64{9}, Available: 1},
		{Platform: "openai", AccountIDs: []int64{3, 7, 8, 10, 12, 13, 14}, Available: 2, Limited: 1, Failed: 1, Disabled: 3, Expiring24h: 1},
	}, result)
}

func TestScopedPoolMembersRequiresBothScopes(t *testing.T) {
	repo := &accountRepository{}
	_, err := repo.ScopedPoolMembers(context.Background())
	require.Error(t, err)
	for _, permission := range []string{"accounts.read", "accounts.stats.read"} {
		ctx := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{
			{Permissions: []string{permission}, AccountTypes: []string{"oauth"}, AllGroups: true},
		}}})
		_, err := repo.ScopedPoolMembers(ctx)
		require.Error(t, err)
	}
}
