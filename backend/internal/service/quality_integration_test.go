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

type qualitySwitchRepo struct {
	SettingRepository
	values map[string]string
}

func (r *qualitySwitchRepo) GetMultiple(context.Context, []string) (map[string]string, error) {
	return r.values, nil
}
func (r *qualitySwitchRepo) Set(_ context.Context, key, value string) error {
	r.values[key] = value
	return nil
}

type qualityMockPool struct {
	AccountRepository
	size int
}

func (p qualityMockPool) ListByPlatform(context.Context, string) ([]Account, error) {
	accounts := make([]Account, p.size)
	for i := range accounts {
		accounts[i] = Account{ID: int64(i + 1), Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true}
	}
	return accounts, nil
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
	site := NewSettingService(&qualitySwitchRepo{values: map[string]string{}}, nil)
	invalidations := 0
	site.SetOnUpdateCallback(func() { invalidations++ })
	s := &QualityService{db: db, site: site, tester: &AccountTestService{accountRepo: qualityMockPool{size: 2}}}
	old := activeQualityGates.Load()
	defer activeQualityGates.Store(old)
	cfg := defaultQualityConfig()
	cfg.Mode = "auto"
	require.NoError(t, s.Configure(ctx, cfg, 1))
	b := &qualityBatch{s: s, qualitySettings: qualitySettings{Revision: 2, Config: cfg}, states: map[QualityKey]QualityState{}}
	r := QualityResult{QualityKey: QualityKey{1, "gpt-5.4", qualityArt}, Verdict: "graded", Score: 92}
	for i := 1; i <= 11; i++ {
		if i == 11 {
			playback, e := os.ReadFile("../../migrations/270_gangl_quality_playback.sql")
			require.NoError(t, e)
			_, e = db.ExecContext(ctx, string(playback))
			require.NoError(t, e)
		}
		r.Version = "old"
		if i == 9 {
			r.Version = qualityArtVersion(cfg.Prompt, "")
		}
		b.id = fmt.Sprint(i)
		require.NoError(t, b.record(ctx, r, 60, &qualityWork{html: []byte("secret"), video: []byte("video"), poster: []byte("poster")}))
		require.NoError(t, s.Action(ctx, QualityAction{Action: "publish", ID: int64(i)}))
	}
	repairs := 0
	render := func(_ context.Context, w *qualityWork) ([]byte, error) {
		repairs++
		require.Equal(t, "secret", string(w.html))
		w.video, w.poster = []byte("moving"), []byte("new poster")
		return nil, nil
	}
	require.ErrorIs(t, s.repairPublished(ctx, render), ErrQualityGalleryDisabled)
	require.Zero(t, repairs)
	// Existing published works must stay private until an administrator opts in.
	checkPrivate := func() {
		t.Helper()
		_, e := s.Gallery(ctx)
		require.ErrorIs(t, e, ErrQualityGalleryDisabled)
		for _, kind := range []string{"video", "poster"} {
			_, _, e = s.Media(ctx, 11, kind, false)
			require.ErrorIs(t, e, ErrQualityGalleryDisabled)
			_, _, e = s.Media(ctx, 11, kind, true)
			require.NoError(t, e)
		}
	}
	checkPrivate()
	require.NoError(t, s.SetGalleryEnabled(ctx, true))
	require.NoError(t, s.SetGalleryEnabled(ctx, false))
	checkPrivate()
	require.NoError(t, s.SetGalleryEnabled(ctx, true))
	require.Equal(t, 3, invalidations)
	dashboard, e := s.Dashboard(ctx, 1, 0, 0, "", "")
	require.NoError(t, e)
	require.True(t, dashboard.GalleryEnabled)
	require.Equal(t, b.Revision, dashboard.Revision)
	require.Equal(t, cfg, dashboard.Config)
	gallery, err := s.Gallery(ctx)
	require.NoError(t, err)
	require.Len(t, gallery, 1)
	require.Len(t, gallery[0].Works, 10)
	require.EqualValues(t, 11, gallery[0].Works[0].ID)
	require.True(t, gallery[0].Works[0].NativePlayback)
	require.False(t, gallery[0].Works[1].NativePlayback)
	require.NoError(t, s.repairPublished(ctx, render))
	require.NoError(t, s.repairPublished(ctx, render))
	require.Equal(t, 8, repairs, "skip the 11th oldest, r106 and new clips, and never repeat a successful repair")
	updated, err := s.Gallery(ctx)
	require.NoError(t, err)
	require.True(t, updated[0].Works[1].NativePlayback)
	require.Equal(t, gallery[0].Works[1].Created, updated[0].Works[1].Created)
	for id, want := range map[int64]string{9: "video", 10: "moving", 11: "video"} {
		data, _, e := s.Media(ctx, id, "video", false)
		require.NoError(t, e)
		require.Equal(t, want, string(data))
	}
	settingsAfterRepair, err := s.settings(ctx)
	require.NoError(t, err)
	require.Zero(t, settingsAfterRepair.Requests)
	_, _, err = s.Media(ctx, 1, "video", false)
	require.Error(t, err)
	_, _, err = s.Media(ctx, 11, "html", false)
	require.Error(t, err)
	_, _, err = s.Media(ctx, 11, "video", false)
	require.NoError(t, err)
	require.NoError(t, s.Action(ctx, QualityAction{Action: "hide", ID: 11}))
	require.NoError(t, s.repairClip(ctx, 1, func(ctx context.Context, w *qualityWork) ([]byte, error) {
		require.NoError(t, s.Action(ctx, QualityAction{Action: "hide", ID: 1}))
		return render(ctx, w)
	}))
	original, _, err := s.Media(ctx, 1, "video", true)
	require.NoError(t, err)
	require.Equal(t, "video", string(original))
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
	require.Equal(t, []QualityLimit{{Model: r.Model, Kind: qualityArt, Blocked: true}}, s.Limits()[1])
	out, err := s.Dashboard(ctx, 1, 1, 0, "", "")
	require.NoError(t, err)
	require.Zero(t, out.Bytes)
	require.Len(t, out.History, 12)
	require.NoError(t, s.Action(ctx, QualityAction{Action: "release", Accounts: []int64{1}, Model: r.Model}))
	require.Zero(t, qualityRestriction(&Account{ID: 1}, r.Model))
	require.Empty(t, s.Limits())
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
	// Due automatic jobs, rechecks and both manual kinds must stay unbilled
	// and queued while there are fewer than three healthy accounts.
	require.NoError(t, s.Action(ctx, QualityAction{Action: "run", Accounts: []int64{1}, Kind: qualityFP}))
	require.NoError(t, s.tick(ctx))
	out, err = s.Dashboard(ctx, 1, 1, 0, "", "")
	require.NoError(t, err)
	require.Zero(t, out.Requests)
	require.EqualValues(t, 2, out.Queue)
	require.Contains(t, out.Activity, "已暂停")
	require.Equal(t, 2, qualityRestriction(&Account{ID: 1}, r.Model))
	cfg.Mode = "observe"
	cfg.Fingerprint, cfg.Pelican = 0, 0
	require.NoError(t, s.Configure(ctx, cfg, b.Revision))
	require.Zero(t, qualityRestriction(&Account{ID: 1}, r.Model))

	// With three healthy accounts the queued job resumes. Only one account
	// has passed Dubias and it cannot grade its own work.
	t.Chdir("../..")
	s.slots = NewConcurrencyService(nil)
	b.Revision++
	b.Config = cfg
	fp := QualityResult{QualityKey: QualityKey{1, "gpt-5.4", qualityFP}, Verdict: "match", Expected: "gpt-5.4", Prediction: "gpt-5.4", Valid: 3, Confidence: 97}
	require.NoError(t, b.record(ctx, fp, 180, nil))
	require.NoError(t, s.Action(ctx, QualityAction{Action: "run", Accounts: []int64{1}, Kind: qualityArt}))
	require.NoError(t, s.tick(ctx))
	out, err = s.Dashboard(ctx, 1, 1, 0, "", "")
	require.NoError(t, err)
	require.Equal(t, qualityPoolPause(2).Error(), out.Activity)
	require.EqualValues(t, 1, out.Queue)
	require.Zero(t, out.Requests)
	require.Equal(t, "match", out.History[0].Verdict)
	s.tester.accountRepo = qualityMockPool{size: 3}
	require.NoError(t, s.tick(ctx))
	out, err = s.Dashboard(ctx, 1, 1, 0, "", "")
	require.NoError(t, err)
	require.Zero(t, out.Requests)
	require.Zero(t, out.Queue)
	require.NotEmpty(t, out.History)
	require.Equal(t, "waiting", out.History[0].Verdict)
	require.Zero(t, out.History[0].Judge)
	require.Contains(t, out.History[0].Reason, "Dubias")

	// Adding a permitted upgrade corrects the active false positive but
	// must not rewrite evidence or clear other reasons for suspension.
	cfg.Mode = "auto"
	cfg.Breaker = 0
	weak, strong := "gpt-6.2-sol", "gpt-6.3-astra"
	cfg.Models = []QualityModel{{Model: weak}, {Model: strong}}
	require.NoError(t, s.Configure(ctx, cfg, b.Revision))
	b.Revision++
	b.Config = cfg
	k := QualityKey{1, weak, qualityFP}
	require.NoError(t, b.record(ctx, QualityResult{QualityKey: k, Expected: weak, Prediction: strong, Verdict: "mismatch", Confidence: 91, Valid: 3}, 180, nil))
	low := QualityKey{2, weak, qualityArt}
	require.NoError(t, b.record(ctx, QualityResult{QualityKey: low, Verdict: "graded", Score: 24}, 180, nil))
	require.Equal(t, 2, qualityRestriction(&Account{ID: 1}, weak))
	cfg.FingerprintOrder = []string{strong, weak}
	require.NoError(t, s.Configure(ctx, cfg, b.Revision))
	b.Revision++
	require.Zero(t, qualityRestriction(&Account{ID: 1}, weak))
	require.Equal(t, 2, qualityRestriction(&Account{ID: 2}, weak))
	states, err := s.states(ctx)
	require.NoError(t, err)
	require.True(t, states[k].Upgraded)
	require.Equal(t, "match", states[k].Verdict)
	out, err = s.Dashboard(ctx, 1, 1, 0, weak, qualityFP)
	require.NoError(t, err)
	require.Len(t, out.History, 1)
	require.Equal(t, "mismatch", out.History[0].Verdict)
	cfg.FingerprintOrder = nil
	require.NoError(t, s.Configure(ctx, cfg, b.Revision))
	states, err = s.states(ctx)
	require.NoError(t, err)
	require.False(t, states[k].Upgraded)
	require.Equal(t, "uncertain", states[k].Verdict)
	require.False(t, states[k].Next.After(time.Now()))

	// A restriction in the current batch must cancel subsequent probes,
	// including queued work, without rewriting the result that triggered it.
	cfg.Scope = "account"
	b.Revision++
	require.NoError(t, s.Configure(ctx, cfg, b.Revision))
	b.Revision++
	b.Config, b.states = cfg, states
	b.accounts, err = s.tester.accountRepo.ListByPlatform(ctx, PlatformOpenAI)
	require.NoError(t, err)
	require.NoError(t, cfg.checkPool(ctx, b.accounts))
	batchCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	b.cancel = stop
	result := QualityResult{QualityKey: QualityKey{3, strong, qualityFP}, Verdict: "mismatch"}
	require.ErrorIs(t, b.record(batchCtx, result, 180, nil), qualityPoolPause(2))
	require.ErrorIs(t, context.Cause(batchCtx), qualityPoolPause(2))
	require.Equal(t, 2, qualityRestriction(&Account{ID: 3}, weak))
	require.Equal(t, []QualityLimit{{Model: strong, Kind: qualityFP, Blocked: true, Wide: true}}, s.Limits()[3])
	require.Equal(t, []int64{3}, QualityPausedAccountIDs())
	var counts AccountAvailabilityCounts
	counts.Count(&Account{ID: 3, Status: StatusActive, Schedulable: true})
	counts.Count(&Account{ID: 2, Status: StatusActive, Schedulable: true})
	require.Equal(t, 1, counts.Unschedulable)
	require.Equal(t, 1, counts.Available)
	require.NoError(t, ctx.Err())
}
