//go:build integration

package service

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

type qualityMockPool struct{ AccountRepository }

func (qualityMockPool) ListByPlatform(context.Context, string) ([]Account, error) {
	return []Account{{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true}}, nil
}

func TestQualityPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pg, err := postgres.Run(ctx, "postgres:16", postgres.WithUsername("postgres"), postgres.WithPassword("postgres"), postgres.BasicWaitStrategies())
	require.NoError(t, err)
	defer func() { _ = pg.Terminate(context.Background()) }()
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	_, err = db.ExecContext(ctx, "CREATE TABLE accounts(id bigint primary key);INSERT INTO accounts VALUES(1),(2),(3),(4),(5)")
	require.NoError(t, err)
	migration, err := os.ReadFile("../../migrations/269_gangl_quality.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(migration))
	require.NoError(t, err)
	s := &QualityService{db: db, tester: &AccountTestService{accountRepo: qualityMockPool{}}}
	old := activeQualityGates.Load()
	defer activeQualityGates.Store(old)
	cfg := defaultQualityConfig()
	cfg.Mode = "auto"
	require.NoError(t, s.Configure(ctx, cfg, 1))
	b := &qualityBatch{s: s, qualitySettings: qualitySettings{Revision: 2, Config: cfg}, states: map[QualityKey]QualityState{}}
	r := QualityResult{QualityKey: QualityKey{1, "gpt-5.4", qualityArt}, Verdict: "graded", Score: 92}
	for i := 1; i <= 11; i++ {
		b.id = fmt.Sprint(i)
		require.NoError(t, b.record(ctx, r, 60, &qualityWork{html: []byte("secret"), video: []byte("video"), poster: []byte("poster")}))
		require.NoError(t, s.Action(ctx, QualityAction{Action: "publish", ID: int64(i)}))
	}
	gallery, err := s.Gallery(ctx)
	require.NoError(t, err)
	require.Len(t, gallery, 1)
	require.Len(t, gallery[0].Works, 10)
	require.EqualValues(t, 11, gallery[0].Works[0].ID)
	_, _, err = s.Media(ctx, 1, "video", false)
	require.Error(t, err)
	_, _, err = s.Media(ctx, 11, "html", false)
	require.Error(t, err)
	_, _, err = s.Media(ctx, 11, "video", false)
	require.NoError(t, err)
	require.NoError(t, s.Action(ctx, QualityAction{Action: "hide", ID: 11}))
	_, _, err = s.Media(ctx, 11, "video", false)
	require.Error(t, err)
	_, err = db.ExecContext(ctx, "UPDATE quality_works SET expires_at=now()-interval '1 minute'")
	require.NoError(t, err)
	_, _, err = s.Media(ctx, 10, "video", true)
	require.Error(t, err)
	s.clean(ctx)
	r.Score = 39
	require.NoError(t, b.record(ctx, r, 60, nil))
	require.Equal(t, 2, qualityRestriction(&Account{ID: 1}, r.Model))
	out, err := s.Dashboard(ctx, 1, 1, 0, "", "")
	require.NoError(t, err)
	require.Zero(t, out.Bytes)
	require.Len(t, out.History, 12)
	require.NoError(t, s.Action(ctx, QualityAction{Action: "release", Accounts: []int64{1}, Model: r.Model}))
	require.Zero(t, qualityRestriction(&Account{ID: 1}, r.Model))
	require.Error(t, b.record(ctx, r, 60, nil), "late result after manual release")

	b.Revision = 3
	b.pool = 5
	b.states, err = s.states(ctx)
	require.NoError(t, err)
	require.NoError(t, b.record(ctx, r, 60, nil))
	require.Equal(t, 2, qualityRestriction(&Account{ID: 1}, r.Model))
	r.Account = 2
	require.NoError(t, b.record(ctx, r, 60, nil))
	require.Zero(t, qualityRestriction(&Account{ID: 2}, r.Model))
	settings, err := s.settings(ctx)
	require.NoError(t, err)
	require.True(t, settings.Breaker)
	require.NoError(t, s.Action(ctx, QualityAction{Action: "resume"}))
	b.Revision++
	require.NoError(t, b.record(ctx, r, 60, nil))
	require.Equal(t, 2, qualityRestriction(&Account{ID: 2}, r.Model))
	r.Score = 92
	for i := 0; i < 2; i++ {
		require.NoError(t, b.record(ctx, r, 60, nil))
	}
	require.Zero(t, qualityRestriction(&Account{ID: 2}, r.Model))
	require.Equal(t, 2, qualityRestriction(&Account{ID: 1}, r.Model))
	require.NoError(t, s.Action(ctx, QualityAction{Action: "run", Accounts: []int64{1}, Kind: qualityArt}))
	out, err = s.Dashboard(ctx, 1, 1, 0, "", "")
	require.NoError(t, err)
	require.EqualValues(t, 1, out.Queue)
	cfg.Mode = "observe"
	require.NoError(t, s.Configure(ctx, cfg, b.Revision))
	require.Zero(t, qualityRestriction(&Account{ID: 1}, r.Model))
}
