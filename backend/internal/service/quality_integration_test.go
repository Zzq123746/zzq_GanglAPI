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
	require.Equal(t, []QualityLimit{{Model: r.Model, Kind: qualityArt, Blocked: true, AllModels: true}}, s.Limits()[1])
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
	err = graders.score(ctx, QualityKey{2, strong, qualityFP}, &graded, []byte("frames"), func(_ context.Context, id int64, _ string, _ qualityInput) (string, error) {
		if id == 2 {
			return "{}", nil
		}
		return `{"Parts":[9,14,13,12,16,9,8,4],"Reason":"姿势自然","Evidence":["第 1–4 帧双脚交替"]}`, nil
	})
	require.NoError(t, err)
	require.NoError(t, b.record(ctx, graded, 180, &qualityWork{html: []byte("html"), video: []byte("video")}))
	out, err = s.Dashboard(ctx, 1, 1, 0, strong, qualityArt)
	require.NoError(t, err)
	require.Len(t, out.History, 1)
	require.Equal(t, int64(4), out.History[0].Judge)
	require.Contains(t, out.History[0].GradeRetry, "初评 #2")
	require.Equal(t, 85, out.History[0].Score)
	require.True(t, out.History[0].HasWork)
	require.Len(t, out.Trend, 1)
	require.Equal(t, 1, out.Trend[0].Graded)
	require.Equal(t, 0, out.Trend[0].Broken)
	states, err = s.states(ctx)
	require.NoError(t, err)
	require.Equal(t, graded.GradeRetry, states[graded.QualityKey].GradeRetry)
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
	for _, file := range []string{"269_gangl_quality.sql", "270_gangl_quality_playback.sql", "271_gangl_quality_rounds.sql", "271_gangl_quality_rounds.sql"} {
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
	_, jobs, err := batch.jobs(ctx)
	require.NoError(t, err)
	require.Len(t, jobs, 10)
	batch.planGallery(jobs)
	require.Len(t, batch.candidates, 8)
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
		score := map[string][]int{a: {74, 87, 64, 98, 100}, b: {90, 90, -1, 99, 100}}[job.key.Model][job.key.Account-1]
		id := save(job, score)
		if i == 0 {
			first = id
			require.Error(t, batch.finishGallery(ctx, jobs))
			require.Error(t, s.Action(ctx, QualityAction{Action: "publish", ID: first}))
		}
		if score == 98 {
			winnerA = id
		}
		if score == 90 && winnerB == 0 {
			winnerB = id
		}
		gallery, e := s.Gallery(ctx)
		require.NoError(t, e)
		require.Empty(t, gallery, "no publication while individual results arrive")
	}
	require.NoError(t, batch.finishGallery(ctx, jobs))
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
	// Late accounts from a full click cannot open a second round.
	batch.id = "late"
	accounts[5].Schedulable = true
	_, late, err := batch.jobs(ctx)
	require.NoError(t, err)
	require.Len(t, late, 2)
	batch.planGallery(late)
	require.Empty(t, batch.candidates)
	for _, j := range late {
		require.Empty(t, batch.queued[j.key])
		save(j, 100)
	}
	require.NoError(t, batch.finishGallery(ctx, late))
	assertWinners()

	// A manual pelican check for a known mismatch is consumed without a
	// generation request, a new result or a stale item left in the queue.
	require.NoError(t, s.Action(ctx, QualityAction{Action: "run", Kind: qualityArt, Model: a, Accounts: []int64{1}}))
	batch.states[QualityKey{1, a, qualityFP}] = QualityState{QualityResult: QualityResult{Verdict: "mismatch"}}
	_, manual, err := batch.jobs(ctx)
	require.NoError(t, err)
	require.Len(t, manual, 1)
	ready, err := batch.eligibleArt(ctx, manual)
	require.NoError(t, err)
	require.Empty(t, ready)
	dash, err := s.Dashboard(ctx, 1, 0, 0, "", "")
	require.NoError(t, err)
	require.Zero(t, dash.Queue)
	require.Zero(t, dash.Requests)
	require.Len(t, dash.History, 12)

	// A scheduled round with no passing works keeps the previous gallery.
	batch.id = "scheduled"
	batch.queued = nil
	batch.states = map[QualityKey]QualityState{}
	scheduled := jobs[:4]
	for i := range scheduled {
		scheduled[i].interval = 180
	}
	batch.planGallery(scheduled)
	require.Len(t, batch.candidates, 4)
	for _, j := range scheduled {
		save(j, 59)
	}
	require.NoError(t, batch.finishGallery(ctx, scheduled))
	assertWinners()
	batch.id = "superseded"
	batch.planGallery(scheduled)
	for _, j := range scheduled {
		save(j, 100)
	}
	require.NoError(t, s.Configure(ctx, cfg, 2))
	require.Error(t, batch.finishGallery(ctx, scheduled))
	assertWinners()
}
