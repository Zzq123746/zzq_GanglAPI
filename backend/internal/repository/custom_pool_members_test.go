//go:build unit

package repository

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// Allow only the named projection needed for the quota deadline. Reading the
// whole extra column or an unrelated field must still fail both scope tests.
func stripScopedQuotaProjection(query string) string {
	query = regexp.MustCompile(`"accounts"\."extra"->'quota_[a-z_]+'`).ReplaceAllString(query, "")
	return regexp.MustCompile(`"accounts"\."extra"->'codex_(usage_updated_at|(5h|7d)_(used_percent|reset_at|reset_after_seconds))'`).ReplaceAllString(query, "")
}

func TestScopedPoolMembersSingleQuery(t *testing.T) {
	matcher := sqlmock.QueryMatcherFunc(func(expected, actual string) error {
		projected := stripScopedQuotaProjection(actual)
		for _, forbidden := range []string{"credentials", "extra", "error_message", "usage_logs"} {
			require.NotContains(t, strings.ToLower(projected), forbidden)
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
	now := time.Now().Add(time.Hour)
	mock.ExpectQuery(`SELECT .*"overload_probe_state".*"deleted_at" IS NULL.*\$1.*\$2.*\$3.*\$4.*ORDER BY "platform", "id"`).
		WithArgs("oauth", int64(3), "oauth", int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "platform", "type", "status", "schedulable", "probe", "auto", "expires", "rate", "overload", "temp", "quota"}).
			AddRow(9, "anthropic", "oauth", "active", true, "", true, nil, nil, nil, nil, "{}").
			AddRow(3, "openai", "oauth", "active", true, "protected", true, &now, nil, nil, nil, "{}").
			AddRow(7, "openai", "oauth", "active", true, "paused", true, nil, &now, nil, nil, "{}").
			AddRow(8, "openai", "oauth", "active", true, "", true, nil, nil, nil, nil,
				`{"codex_7d_used_percent":100,"codex_7d_reset_at":"`+now.Format(time.RFC3339)+`"}`).
			AddRow(10, "openai", "oauth", "error", false, "", true, nil, nil, nil, nil, "{}").
			AddRow(12, "openai", "oauth", "active", false, "paused", true, nil, nil, nil, nil, "{}"))
	result, err := repo.ScopedPoolMembers(ctx)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	require.Len(t, result[0].Supply, 1)
	require.Equal(t, []service.PoolSupply{{ID: 3, Expires: now.Unix()}, {ID: 8, Ready: now.Unix()}}, result[1].Supply)
	result[0].Supply, result[1].Supply = nil, nil
	require.Equal(t, []service.PoolMembers{
		{Platform: "anthropic", AccountIDs: []int64{9}, Available: 1},
		{Platform: "openai", AccountIDs: []int64{3, 7, 8, 10, 12}, Available: 1, Paused503: 1, Limited: 1, Failed: 1, Disabled: 1, Expiring24h: 1},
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
