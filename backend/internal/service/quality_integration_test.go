//go:build integration

package service

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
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

func (p qualityMockPool) GetByIDs(ctx context.Context, ids []int64) ([]*Account, error) {
	all, _ := p.ListByPlatform(ctx, PlatformOpenAI)
	var result []*Account
	for _, id := range ids {
		if id > 0 && id <= int64(len(all)) {
			result = append(result, &all[id-1])
		}
	}
	return result, nil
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
	rounds, err := os.ReadFile("../../migrations/271_gangl_quality_rounds.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(rounds))
	require.NoError(t, err)
	for _, file := range []string{"270_gangl_quality_playback.sql", "272_gangl_quality_cycles.sql"} {
		raw, e := os.ReadFile("../../migrations/" + file)
		require.NoError(t, e)
		_, e = db.ExecContext(ctx, string(raw))
		require.NoError(t, e)
	}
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
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	state := cfg.transition(QualityState{}, QualityResult{QualityKey: QualityKey{1, r.Model, qualityFP}, Expected: r.Model, Prediction: r.Model, Verdict: "match", Valid: 3, Confidence: 97, Created: time.Now()}, 180)
	require.NoError(t, putQualityState(ctx, tx, state))
	require.NoError(t, tx.Commit())
	for i := 1; i <= 11; i++ {
		r.Version = "old"
		if i == 9 {
			r.Version = qualityArtVersion(cfg.Prompt, "")
		}
		b.id = fmt.Sprint(i)
		require.NoError(t, b.record(ctx, r, 60, &qualityWork{html: []byte("secret"), video: []byte("video"), poster: []byte("poster")}))
		require.NoError(t, s.Action(ctx, QualityAction{Action: "publish", ID: int64(i)}))
		if i < 11 {
			_, err = db.ExecContext(ctx, "UPDATE quality_works SET native_playback=false WHERE id=$1", i)
			require.NoError(t, err)
		}
	}
	repairs := 0
	render := func(_ context.Context, w *qualityWork) error {
		repairs++
		require.Equal(t, "secret", string(w.html))
		w.video, w.poster = []byte("moving"), []byte("new poster")
		return nil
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
	require.NoError(t, s.repairClip(ctx, 1, func(ctx context.Context, w *qualityWork) error {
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
	require.Zero(t, qualityRestriction(&Account{ID: 1}, r.Model))
	require.Empty(t, s.Limits()[1])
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
	r.Kind, r.Verdict = qualityFP, "mismatch"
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
	protected, e := s.Dashboard(ctx, 1, 2, 0, r.Model, qualityFP)
	require.NoError(t, e)
	require.Contains(t, protected.History[0].Reason, "批量保护，未停调")
	require.NoError(t, s.Action(ctx, QualityAction{Action: "resume"}))
	b.Revision++
	require.NoError(t, b.record(ctx, r, 60, nil))
	require.Equal(t, 2, qualityRestriction(&Account{ID: 2}, r.Model))
	r.Verdict = "match"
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
	require.NoError(t, s.tick(ctx, qualityArt))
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
	b.states, err = s.states(ctx)
	require.NoError(t, err)
	fp := QualityResult{QualityKey: QualityKey{1, "gpt-5.4", qualityFP}, Verdict: "match", Expected: "gpt-5.4", Prediction: "gpt-5.4", Valid: 3, Confidence: 97}
	require.NoError(t, b.record(ctx, fp, 180, nil))
	require.NoError(t, s.Action(ctx, QualityAction{Action: "run", Accounts: []int64{1}, Kind: qualityArt}))
	require.NoError(t, s.tick(ctx, qualityArt))
	out, err = s.Dashboard(ctx, 1, 1, 0, "", "")
	require.NoError(t, err)
	require.Equal(t, qualityPoolPause(2).Error(), out.Activity)
	require.EqualValues(t, 1, out.Queue)
	require.Zero(t, out.Requests)
	require.Equal(t, "match", out.History[0].Verdict)
	s.tester.accountRepo = qualityMockPool{size: 3}
	require.NoError(t, s.tick(ctx, qualityArt))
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
	require.Zero(t, qualityRestriction(&Account{ID: 2}, weak), "pelican grades cannot hold a model")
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

	b.Revision++
	b.Config, b.states = cfg, states
	check := QualityResult{QualityKey: QualityKey{1, strong, qualityFP}, Expected: strong, Prediction: strong, Valid: 3, Confidence: 69.1,
		Threshold: 90, Comparison: "same", Verdict: "uncertain", Reason: "置信度低于门槛，维持原调度"}
	require.NoError(t, b.record(ctx, check, 180, nil))
	deadline := b.states[check.QualityKey].Next
	cfg.Confidence = 60
	require.NoError(t, s.Configure(ctx, cfg, b.Revision))
	b.Revision++
	b.Config = cfg
	b.states, err = s.states(ctx)
	require.NoError(t, err)
	current := b.states[check.QualityKey]
	require.Equal(t, "match", current.Verdict)
	require.Equal(t, 60, current.Threshold)
	require.True(t, current.Next.Equal(deadline))
	out, err = s.Dashboard(ctx, 1, 1, 0, strong, qualityFP)
	require.NoError(t, err)
	require.Equal(t, "uncertain", out.History[0].Verdict)
	require.Equal(t, 90, out.History[0].Threshold)

	// Two model holds close the effective switch. The manual setting
	// stays on, so the scheduler can still run both recovery probes.
	a := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true}
	require.True(t, a.IsSchedulableForModel(weak))
	require.NoError(t, b.record(ctx, QualityResult{QualityKey: QualityKey{2, weak, qualityFP}, Verdict: "mismatch", Valid: 3, Confidence: 99}, 180, nil))
	require.True(t, a.IsSchedulableForModel(strong))
	require.False(t, a.IsSchedulableForModel(weak))
	check.Account, check.Verdict, check.Prediction = a.ID, "mismatch", weak
	check.Comparison, check.Threshold = "weaker", cfg.Confidence
	require.NoError(t, b.record(ctx, check, 180, nil))
	require.False(t, a.IsSchedulable())
	require.False(t, a.IsSchedulableForModel("gpt-5.4"))
	require.True(t, qualityAvailable(ctx, a, strong, cfg))
	require.Contains(t, QualityPausedAccountIDs(), a.ID)
	require.True(t, s.Limits()[a.ID][0].AllModels)
	check.Verdict, check.Prediction, check.Comparison = "match", strong, "same"
	require.NoError(t, b.record(ctx, check, 180, nil))
	require.True(t, a.QualityPaused())
	require.NoError(t, b.record(ctx, check, 180, nil))
	require.False(t, a.QualityPaused())
	require.True(t, a.IsSchedulableForModel(strong))
	require.False(t, a.IsSchedulableForModel(weak))
	require.False(t, s.Limits()[a.ID][0].AllModels)
	a.Schedulable = false
	require.False(t, a.IsSchedulable())

	// A restriction in the current batch must cancel subsequent probes,
	// including queued work, without rewriting the result that triggered it.
	cfg.Scope = "account"
	require.NoError(t, s.Configure(ctx, cfg, b.Revision))
	b.Revision++
	b.Config = cfg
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
	// Both attempts belong to one work. Only the accepted grade enters
	// the trend, and both the current state and history retain the reason.
	graded := QualityResult{QualityKey: QualityKey{1, strong, qualityArt}, Verdict: "error"}
	graders := qualityGraders{{account: 2, models: []string{strong}}, {account: 4, models: []string{strong}}}
	err = graders.score(ctx, QualityKey{2, strong, qualityFP}, &graded, qualityTestSheets, func(_ context.Context, id int64, _ string, _ qualityInput) (string, error) {
		if id == 2 {
			return "{}", nil
		}
		return qualitySampleGrade, nil
	})
	require.NoError(t, err)
	require.NoError(t, b.record(ctx, graded, 180, &qualityWork{html: []byte("html"), video: []byte("video")}))
	out, err = s.Dashboard(ctx, 1, 1, 0, strong, qualityArt)
	require.NoError(t, err)
	require.Len(t, out.History, 1)
	require.Equal(t, int64(4), out.History[0].Judge)
	require.Contains(t, out.History[0].GradeRetry, "初评 #2")
	require.Equal(t, 85, out.History[0].Score)
	require.Len(t, out.History[0].Checks, 8)
	require.Equal(t, graded.Checks, out.History[0].Checks)
	require.True(t, out.History[0].HasWork)
	require.Len(t, out.Trend, 1)
	require.Equal(t, 1, out.Trend[0].Graded)
	require.Equal(t, 0, out.Trend[0].Broken)
	states, err = s.states(ctx)
	require.NoError(t, err)
	require.Equal(t, graded.GradeRetry, states[graded.QualityKey].GradeRetry)

	// Frequent checks must leave a new work and the live scheduling state alone.
	_, err = db.ExecContext(ctx, `INSERT INTO quality_cycles (id,slot,revision,origin,roster) VALUES ('old-round','old-round',1,'scheduled','[]');
    INSERT INTO quality_results(batch,account_id,model,kind,created_at,data) VALUES
    ('expired',1,'test','fingerprint',now()-interval '73 hours','{"Verdict":"match"}'),
    ('fresh',1,'test','fingerprint',now()-interval '71 hours','{"Verdict":"match"}'),
    ('expired',1,'test','pelican',now()-interval '73 hours','{"Score":88}'),
    ('old-round',1,'test','pelican',now()-interval '73 hours','{"Score":92}')`)
	require.NoError(t, err)
	out, err = s.Dashboard(ctx, 30, 1, 0, "test", "")
	require.NoError(t, err)
	require.Len(t, out.History, 1)
	s.clean(ctx)
	var n int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM quality_results WHERE model='test' AND (batch='expired' OR data='{}')`).Scan(&n))
	require.Equal(t, 1, n)
	_, err = db.ExecContext(ctx, "UPDATE quality_cycles SET closed_at=now() WHERE id='old-round'")
	require.NoError(t, err)
	s.clean(ctx)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM quality_results WHERE model='test'").Scan(&n))
	require.Equal(t, 1, n)
	out, err = s.Dashboard(ctx, 3, 1, 0, strong, qualityArt)
	require.NoError(t, err)
	require.True(t, out.History[0].HasWork)
	require.Equal(t, 2, qualityRestriction(&Account{ID: 3}, weak))
	require.NoError(t, ctx.Err())
}

func TestQualityPostgresGalleryRounds(t *testing.T) {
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
	_, err = db.ExecContext(ctx, "CREATE TABLE accounts(id bigint primary key);INSERT INTO accounts SELECT generate_series(1,6)")
	require.NoError(t, err)
	for _, file := range []string{"269_gangl_quality.sql", "270_gangl_quality_playback.sql", "271_gangl_quality_rounds.sql", "272_gangl_quality_cycles.sql", "272_gangl_quality_cycles.sql"} {
		migration, e := os.ReadFile("../../migrations/" + file)
		require.NoError(t, e)
		_, e = db.ExecContext(ctx, string(migration))
		require.NoError(t, e)
	}
	old := activeQualityGates.Load()
	defer activeQualityGates.Store(old)
	site := NewSettingService(&qualitySwitchRepo{values: map[string]string{}}, nil)
	repo := qualityMockPool{size: 6}
	s := &QualityService{db: db, site: site, tester: &AccountTestService{accountRepo: repo}}
	require.NoError(t, s.SetGalleryEnabled(ctx, true))
	cfg := defaultQualityConfig()
	const a, b = "gpt-6.3-astra", "gpt-6.2-sol"
	cfg.Mode = "observe"
	cfg.Models = []QualityModel{{Model: a, Public: true}, {Model: b, Public: true}}
	cfg.Fingerprint, cfg.Pelican = 0, 0
	require.NoError(t, s.Configure(ctx, cfg, 1))
	require.NoError(t, s.Action(ctx, QualityAction{Action: "run", All: true, Kind: qualityArt, Accounts: []int64{1, 2, 3, 4, 6}}))
	require.NoError(t, s.Action(ctx, QualityAction{Action: "run", Kind: qualityArt, Accounts: []int64{5}}))
	accounts, err := repo.ListByPlatform(ctx, PlatformOpenAI)
	require.NoError(t, err)
	accounts[5].Schedulable = false
	batch := &qualityBatch{s: s, id: "all", accounts: accounts, qualitySettings: qualitySettings{Config: cfg, Revision: 2}, states: map[QualityKey]QualityState{}}
	mark := func(id int64, model, verdict string) {
		t.Helper()
		require.NoError(t, batch.record(ctx, QualityResult{QualityKey: QualityKey{id, model, qualityFP}, Expected: model, Prediction: model, Verdict: verdict, Valid: 3, Confidence: 99}, 180, nil))
	}
	batch.id = "probes"
	for id := int64(1); id <= 6; id++ {
		mark(id, a, "match")
		mark(id, b, "match")
	}
	batch.id = "full"
	fpJobs, err := batch.jobs(ctx)
	require.NoError(t, err)
	cycle, err := batch.nextCycle(ctx)
	require.NoError(t, err)
	require.Equal(t, "all", cycle.Origin)
	jobs, waiting, err := batch.cycleJobs(ctx, cycle, fpJobs)
	require.NoError(t, err)
	require.False(t, waiting)
	require.Len(t, jobs, 10)
	require.Len(t, batch.candidates, 10)
	s.originals = map[string][]byte{"excellent": []byte("ref A"), "average": []byte("ref B"), "broken": []byte("ref C")}
	for _, grade := range qualityGrades {
		_, err = db.ExecContext(ctx, "INSERT INTO quality_templates(grade,title,video,sheet) SELECT $1,'extra','v','extra' FROM generate_series(1,3)", grade)
		require.NoError(t, err)
	}
	require.NoError(t, batch.loadReferences(ctx))
	saved := batch.refs
	require.Len(t, saved, 6)
	for i, grade := range qualityGrades {
		var original, custom int
		for _, ref := range saved {
			if ref.Grade != grade {
				continue
			}
			if ref.ID == -int64(i+1) {
				original++
			}
			if ref.ID > 0 {
				custom++
			}
		}
		require.Equal(t, 1, original)
		require.Equal(t, 1, custom)
	}
	_, err = db.ExecContext(ctx, "DELETE FROM quality_templates")
	require.NoError(t, err)
	batch.refs = nil
	require.NoError(t, batch.loadReferences(ctx))
	require.Equal(t, saved, batch.refs)
	var first, winnerA, winnerB int64
	save := func(job qualityJob, score int) int64 {
		t.Helper()
		result := QualityResult{QualityKey: job.key, Verdict: "graded", Score: score}
		w := &qualityWork{html: []byte("html"), video: []byte("video"), poster: []byte("poster")}
		if score < 0 {
			result.Verdict = "error"
		}
		if score == 99 {
			w.video = nil
		}
		require.NoError(t, batch.record(ctx, result, 180, w))
		var id int64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT id FROM quality_results WHERE batch=$1 AND account_id=$2 AND model=$3", batch.id, job.key.Account, job.key.Model).Scan(&id))
		return id
	}
	for i, job := range jobs {
		if job.key.Account == 6 {
			require.NoError(t, batch.record(ctx, QualityResult{QualityKey: job.key, Verdict: "skipped"}, 180, nil))
			continue
		}
		if job.key.Account == 2 && job.key.Model == a {
			// Rank the capped score, even if the original subtotal was 100.
			result := QualityResult{QualityKey: job.key}
			raw := strings.Replace(qualityGradeFixture(qualityCheckMaxima[:]), "centered", "off_center", 2)
			require.NoError(t, qualityParseGrade(raw, &result))
			require.Equal(t, 89, result.Score)
			require.NoError(t, batch.record(ctx, result, 180, &qualityWork{html: []byte("html"), video: []byte("video"), poster: []byte("poster")}))
			continue
		}
		if job.key.Model == b && job.key.Account == 3 {
			result := QualityResult{QualityKey: job.key}
			raw := qualityChainFixture(qualityCheckMaxima[:], "missing", "unclear", "missing", "unclear")
			require.NoError(t, qualityParseGrade(raw, &result))
			require.Equal(t, 79, result.Score)
			require.NoError(t, batch.record(ctx, result, 180, &qualityWork{html: []byte("html"), video: []byte("video"), poster: []byte("poster")}))
			continue
		}
		score := map[string][]int{a: {74, 100, -1, 90, 100}, b: {90, 90, 100, 99, 100}}[job.key.Model][job.key.Account-1]
		id := save(job, score)
		if i == 0 {
			first = id
			require.Error(t, batch.finishGallery(ctx, cycle))
			require.Error(t, s.Action(ctx, QualityAction{Action: "publish", ID: first}))
		}
		if score == 90 && job.key.Model == a {
			winnerA = id
		}
		if score == 90 && job.key.Model == b && winnerB == 0 {
			winnerB = id
		}
		gallery, e := s.Gallery(ctx)
		require.NoError(t, e)
		require.Empty(t, gallery, "no publication while individual results arrive")
	}
	require.NoError(t, batch.finishGallery(ctx, cycle))
	assertWinners := func() {
		t.Helper()
		gallery, e := s.Gallery(ctx)
		require.NoError(t, e)
		require.Len(t, gallery, 2)
		require.Len(t, gallery[0].Works, 1)
		require.Len(t, gallery[1].Works, 1)
		require.Equal(t, winnerA, gallery[0].Works[0].ID)
		require.Equal(t, winnerB, gallery[1].Works[0].ID)
	}
	assertWinners()
	require.Error(t, s.Action(ctx, QualityAction{Action: "publish", ID: first}))
	_, _, err = s.Media(ctx, first, "video", false)
	require.Error(t, err)
	_, _, err = s.Media(ctx, winnerA, "video", false)
	require.NoError(t, err)
	// A simultaneous spot check is a separate, private cycle.
	batch.id = "spot"
	fpJobs, err = batch.jobs(ctx)
	require.NoError(t, err)
	cycle, err = batch.nextCycle(ctx)
	require.NoError(t, err)
	require.Equal(t, "spot", cycle.Origin)
	spot, _, err := batch.cycleJobs(ctx, cycle, fpJobs)
	require.NoError(t, err)
	require.Len(t, spot, 2)
	require.Empty(t, batch.candidates)
	for _, j := range spot {
		save(j, 100)
	}
	require.NoError(t, batch.finishGallery(ctx, cycle))
	assertWinners()
	batch.id = "later-probe"
	mark(4, a, "uncertain")
	g, e := s.Gallery(ctx)
	require.NoError(t, e)
	require.Len(t, g, 1)
	_, _, err = s.Media(ctx, winnerA, "poster", false)
	require.Error(t, err)
	_, _, err = s.Media(ctx, winnerA, "video", false)
	require.Error(t, err)
	mark(4, a, "match")
	assertWinners()
	mark(1, a, "mismatch")
	require.NoError(t, s.Action(ctx, QualityAction{Action: "run", Kind: qualityArt, Model: a, Accounts: []int64{1}}))
	s.slots = NewConcurrencyService(nil)
	require.NoError(t, s.tick(ctx, qualityArt))
	dash, e := s.Dashboard(ctx, 1, 0, 0, "", "")
	require.NoError(t, e)
	require.Zero(t, dash.Queue)
	require.Zero(t, dash.Requests)
	require.Equal(t, "skipped", dash.History[0].Verdict)
	mark(1, a, "match")
	// Two due times in the same period must publish together, even if
	// the scheduler or process restarts in between. Include a sub-60 winner.
	batch.id = "scheduled"
	batch.Config.Pelican = 180
	batch.queued = nil
	for k := range batch.states {
		if k.Kind == qualityArt {
			delete(batch.states, k)
		}
	}
	accounts[5].Schedulable = true
	cycle, err = batch.nextCycle(ctx)
	require.NoError(t, err)
	require.Equal(t, "scheduled", cycle.Origin)
	jobs, waiting, err = batch.cycleJobs(ctx, cycle, []qualityJob{{key: QualityKey{5, a, qualityFP}}})
	require.NoError(t, err)
	require.False(t, waiting, "later probes do not reopen the fingerprint phase")
	require.Len(t, jobs, 12)
	for _, j := range jobs[:11] {
		save(j, 41)
	}
	dash, e = s.Dashboard(ctx, 1, 0, 0, "", "")
	require.NoError(t, e)
	require.NotNil(t, dash.Cycle)
	require.Equal(t, 11, dash.Cycle.Completed)
	require.Error(t, batch.finishGallery(ctx, cycle))
	assertWinners()
	batch.id = "resume"
	resumed, err := batch.nextCycle(ctx)
	require.NoError(t, err)
	require.Equal(t, cycle.ID, resumed.ID)
	remaining, _, err := batch.cycleJobs(ctx, resumed, nil)
	require.NoError(t, err)
	require.Len(t, remaining, 1)
	top := save(remaining[0], 97)
	require.NoError(t, batch.finishGallery(ctx, resumed))
	g, e = s.Gallery(ctx)
	require.NoError(t, e)
	require.Len(t, g, 2)
	require.Len(t, g[0].Works, 2)
	require.Len(t, g[1].Works, 2)
	require.Equal(t, top, g[1].Works[0].ID)
	require.Zero(t, qualityRestriction(&Account{ID: 1}, a))
	// Once a period is closed a late arrival cannot create a second winner.
	delete(batch.states, QualityKey{2, a, qualityArt})
	batch.id = "late"
	late, err := batch.nextCycle(ctx)
	require.NoError(t, err)
	require.Nil(t, late)
	batch.id = "superseded"
	batch.queued = map[QualityKey]string{}
	require.NoError(t, s.Action(ctx, QualityAction{Action: "run", All: true, Kind: qualityArt, Accounts: []int64{1, 2}}))
	_, err = batch.jobs(ctx)
	require.NoError(t, err)
	cycle, err = batch.nextCycle(ctx)
	require.NoError(t, err)
	jobs, _, err = batch.cycleJobs(ctx, cycle, nil)
	require.NoError(t, err)
	for _, j := range jobs {
		save(j, 100)
	}
	require.NoError(t, s.Configure(ctx, cfg, 2))
	require.Error(t, batch.finishGallery(ctx, cycle))
	now, e := s.Gallery(ctx)
	require.NoError(t, e)
	require.Equal(t, g, now)
	// A busy animation lane cannot prevent an overdue fingerprint from
	// finishing. Use an unsupported model so the probe remains offline.
	t.Chdir("../..")
	cfg.Models = []QualityModel{{Model: "offline-grade-only"}}
	require.NoError(t, s.Configure(ctx, cfg, 3))
	require.NoError(t, s.Action(ctx, QualityAction{Action: "run", Kind: qualityFP, Accounts: []int64{1}}))
	release, ok := tryAcquireDBAdvisoryLock(ctx, db, hashAdvisoryLockID("gangl:quality:batch:"+qualityArt))
	require.True(t, ok)
	defer release()
	require.NoError(t, s.tick(ctx, qualityFP))
	probes, e := s.Dashboard(ctx, 1, 1, 0, cfg.Models[0].Model, qualityFP)
	require.NoError(t, e)
	require.Len(t, probes.History, 1)
	require.Equal(t, "unsupported", probes.History[0].Verdict)
	require.False(t, probes.History[0].Started.IsZero())
	require.False(t, probes.History[0].Planned.After(probes.History[0].Started))
	require.Zero(t, probes.Requests)
	// A judge blocked on its first item must not occupy a generation slot.
	batch.id = "pipeline"
	batch.Revision = 4
	batch.candidates = nil
	var tasks []*qualityWorkTask
	for i := range 3 {
		tasks = append(tasks, batch.artTask(qualityJob{key: QualityKey{int64(i + 1), "offline-grade-only", qualityArt}, interval: 180}))
	}
	generated := make(chan struct{})
	pipeCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	require.NoError(t, batch.pipeline(pipeCtx, tasks, []qualityStage{
		{1, func(_ context.Context, w *qualityWorkTask) error {
			if w.result.Account == 3 {
				close(generated)
			}
			return nil
		}},
		{1, func(context.Context, *qualityWorkTask) error { return nil }},
		{1, func(c context.Context, w *qualityWorkTask) error {
			select {
			case <-generated:
				w.result.Verdict, w.result.Score = "graded", 13
				return nil
			case <-c.Done():
				return c.Err()
			}
		}},
	}))
	require.Zero(t, qualityRestriction(&Account{ID: 1}, "offline-grade-only"))
}
