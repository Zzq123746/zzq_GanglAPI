//go:build integration

package repository

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type protectedTestUpstream struct {
	service.HTTPUpstream
	respond func(*http.Request, int64) *http.Response
}

func (u protectedTestUpstream) DoWithTLS(r *http.Request, _ string, id int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.respond(r, id), nil
}

func TestOverloadProtectedRecheck(t *testing.T) {
	ctx := context.Background()
	repo := NewAccountRepository(integrationEntClient, integrationDB, nil)
	probe := service.NewOverloadProbeService(integrationDB, repo, nil)
	old, err := probe.Settings(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, probe.Configure(ctx, old)) })
	require.NoError(t, probe.Configure(ctx, service.OverloadProbeSettings{Enabled: true, RecoveryCron: "*/30 * * * *", RecoverySuccesses: 3}))
	insert := func(query string) int64 {
		var id int64
		require.NoError(t, integrationDB.QueryRow(query+" RETURNING id").Scan(&id))
		return id
	}
	exec := func(query string, args ...any) {
		_, err := integrationDB.Exec(query, args...)
		require.NoError(t, err)
	}
	first := insert("INSERT INTO groups(name, platform) VALUES ('recheck-first','openai')")
	second := insert("INSERT INTO groups(name, platform) VALUES ('recheck-second','openai')")
	t.Cleanup(func() { exec("DELETE FROM groups WHERE id IN ($1,$2)", first, second) })
	source := insert(`INSERT INTO accounts(name,platform,type,credentials) VALUES ('target','openai','oauth','{"access_token":"test"}')`)
	peer := insert("INSERT INTO accounts(name,platform,type) VALUES ('peer','openai','oauth')")
	t.Cleanup(func() { exec("DELETE FROM accounts WHERE id IN ($1,$2)", source, peer) })
	exec("INSERT INTO account_groups(account_id,group_id) VALUES ($1,$2),($1,$3),($4,$2)", source, first, second, peer)
	state := func(want string) {
		a, err := repo.GetByID(ctx, source)
		require.NoError(t, err)
		require.Equal(t, want, a.OverloadProbeState)
	}
	const overloaded = `{"error":{"code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later."}}`
	a, err := repo.GetByID(ctx, source)
	require.NoError(t, err)
	for range 2 {
		probe.ObserveAttempt(ctx, a, "gpt-6-sol", time.Now(), nil, &service.UpstreamFailoverError{StatusCode: 503, ResponseBody: []byte(overloaded)})
	}
	state("protected")
	calls := 0
	status, body := 503, overloaded
	var during func()
	upstream := protectedTestUpstream{respond: func(req *http.Request, id int64) *http.Response {
		calls++
		require.Equal(t, source, id)
		b, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.Contains(t, string(b), "gpt-6-sol")
		if during != nil {
			during()
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
	}}
	tester := service.NewAccountTestService(repo, nil, nil, nil, nil, upstream, nil, nil)
	run := func() { require.NoError(t, probe.RecheckProtected(ctx, tester)) }
	due := func() { exec("UPDATE accounts SET overload_recheck_at=NULL WHERE id=$1", source) }
	run()
	require.Zero(t, calls, "one group still lacks coverage")
	exec("INSERT INTO account_groups(account_id,group_id) VALUES ($1,$2)", peer, second)
	due()
	during = func() {
		run() // another replica must not start a duplicate test
		exec("UPDATE accounts SET schedulable=false WHERE id=$1", peer)
	}
	run()
	require.Equal(t, 1, calls)
	state("protected")
	during = nil
	exec("UPDATE accounts SET schedulable=true WHERE id=$1", peer)
	status, body = 503, "maintenance"
	due()
	run()
	require.Equal(t, 2, calls)
	state("protected")
	status, body = 200, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output_text\":\"ok\"}}\n\n"
	due()
	run()
	require.Equal(t, 3, calls)
	state("")
	// A new protection window whose recheck confirms overload follows the
	// regular pause and streak-based recovery path.
	exec("UPDATE accounts SET schedulable=false WHERE id=$1", peer)
	for range 2 {
		probe.ObserveAttempt(ctx, a, "gpt-6-sol", time.Now(), nil, &service.UpstreamFailoverError{StatusCode: 503, ResponseBody: []byte(overloaded)})
	}
	state("protected")
	exec("UPDATE accounts SET schedulable=true WHERE id=$1", peer)
	status, body = 503, overloaded
	run()
	require.Equal(t, 4, calls)
	state("paused")
	plans, err := NewScheduledTestPlanRepository(integrationDB).ListByAccountID(ctx, source)
	require.NoError(t, err)
	require.Len(t, plans, 1)
	require.True(t, plans[0].OverloadManaged)
	require.Equal(t, "gpt-6-sol", plans[0].ModelID)
	require.NotNil(t, plans[0].NextRunAt)
}
