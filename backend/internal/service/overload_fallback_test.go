package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/stretchr/testify/require"
)

func TestProtectedProbeModel(t *testing.T) {
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	require.Equal(t, "gpt-6-sol", protectedProbeModel(a, "gpt-6-sol"))
	require.Equal(t, openai.DefaultTestModel, protectedProbeModel(a, ""))
	require.Empty(t, protectedProbeModel(a, "gpt-image-2"))
	a.Credentials = map[string]any{"model_mapping": map[string]any{"chat": "gpt-6-sol", "image": "gpt-image-2"}}
	require.Empty(t, protectedProbeModel(a, "image"))
	require.Empty(t, protectedProbeModel(a, "unmapped"))
	require.Equal(t, "chat", protectedProbeModel(a, ""))
}

func TestOverloadProtectedSelection(t *testing.T) {
	ctx := context.Background()
	groupID := int64(77)
	for _, mode := range []string{"legacy", "batch", "advanced", "weighted"} {
		t.Run(mode, func(t *testing.T) {
			t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
			protected := Account{ID: 117, GroupIDs: []int64{groupID}, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
				Status: StatusActive, Schedulable: true, Concurrency: 1, OverloadProbeState: "protected"}
			normal := protected
			normal.ID, normal.OverloadProbeState, normal.Priority = 64, "", 100
			accounts := []Account{protected, normal}
			cfg := newSchedulerTestSubscriptionPriorityConfig()
			cfg.Gateway.Scheduling.LoadBatchEnabled = mode != "legacy"
			cache := &schedulerTestGatewayCache{}
			var attempts []int64
			svc := &OpenAIGatewayService{
				accountRepo: schedulerTestOpenAIAccountRepo{accounts: accounts}, cache: cache, cfg: cfg,
				concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{acquiredIDs: &attempts}),
			}
			resetOpenAIAdvancedSchedulerSettingCacheForTest()
			switch mode {
			case "advanced":
				svc.rateLimitService = newOpenAIAdvancedSchedulerRateLimitService("true")
			case "weighted":
				svc.rateLimitService = newOpenAIAdvancedSchedulerRateLimitService("true", "true")
			}
			pick := func(session string, excluded map[int64]struct{}, want int64) {
				t.Helper()
				attempts = nil
				got, _, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", session, "gpt-6-sol", excluded, OpenAIUpstreamTransportAny, false)
				if want == 0 {
					require.ErrorIs(t, err, ErrNoAvailableAccounts)
					require.Empty(t, attempts)
					return
				}
				require.NoError(t, err)
				require.Equal(t, want, got.Account.ID)
				require.Equal(t, []int64{want}, attempts)
				got.ReleaseFunc()
			}
			require.NoError(t, svc.setStickySessionAccountID(ctx, &groupID, "sticky", protected.ID, time.Hour))
			pick("sticky", nil, normal.ID)
			pick("", nil, normal.ID)
			accounts[1].OverloadProbeState = "pending"
			pick("", nil, normal.ID)
			pick("", map[int64]struct{}{normal.ID: {}}, protected.ID)
			accounts[1].Credentials = map[string]any{"model_mapping": map[string]any{"other": "other"}}
			pick("", nil, protected.ID)
			pick("", map[int64]struct{}{protected.ID: {}}, 0)
			accounts[1].OverloadProbeState = "paused"
			pick("", nil, protected.ID)
			accounts[0].Schedulable = false
			pick("", nil, 0)
		})
	}
}

func TestOverloadProtectedFallbackPreservesUnsupportedModelBinding(t *testing.T) {
	ctx := context.Background()
	groupID := int64(77)
	owner := stickyTestAccount(1, 1, groupID, stickyModelCreds("big-model"))
	fallback := stickyTestAccount(2, 9, groupID, stickyModelCreds("small-model"))
	fallback.Type = AccountTypeOAuth
	fallback.OverloadProbeState = "protected"
	cache := &stubGatewayCache{sessionBindings: map[string]int64{"openai:s": owner.ID}}
	svc := &OpenAIGatewayService{
		accountRepo: stubOpenAIAccountRepo{accounts: []Account{owner, fallback}},
		cache:       cache,
		cfg:         newSchedulerTestSubscriptionPriorityConfig(),
	}

	// Only the second pass has a candidate for this model. It must leave
	// the session bound to the healthy owner for subsequent requests.
	got, err := svc.SelectAccountForModelWithExclusions(ctx, &groupID, "s", "small-model", nil)
	require.NoError(t, err)
	require.Equal(t, fallback.ID, got.ID)
	require.Equal(t, owner.ID, cache.sessionBindings["openai:s"])
}

func TestOverloadProtectedOwnerAndDirectSelection(t *testing.T) {
	ctx := context.Background()
	groupID := int64(77)
	for _, advanced := range []string{"false", "true"} {
		t.Run("advanced="+advanced, func(t *testing.T) {
			t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
			owner := Account{ID: 117, GroupIDs: []int64{groupID}, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
				Status: StatusActive, Schedulable: true, Concurrency: 1, OverloadProbeState: "protected",
				Extra: map[string]any{"openai_oauth_responses_websockets_v2_enabled": true}}
			normal := owner
			normal.ID, normal.OverloadProbeState, normal.Priority = 64, "", 100
			svc := &OpenAIGatewayService{
				accountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{owner, normal}},
				cache:       &schedulerTestGatewayCache{}, cfg: newSchedulerTestOpenAIWSV2Config(),
				rateLimitService:   newOpenAIAdvancedSchedulerRateLimitService(advanced),
				concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{}),
			}
			require.NoError(t, svc.getOpenAIWSStateStore().BindResponseAccount(ctx, groupID, "resp_owner", owner.ID, time.Hour))
			got, decision, err := svc.SelectAccountWithScheduler(ctx, &groupID, "resp_owner", "", "gpt-6-sol", nil, OpenAIUpstreamTransportAny, false)
			require.NoError(t, err)
			require.True(t, decision.StickyPreviousHit)
			require.Equal(t, owner.ID, got.Account.ID)
			got.ReleaseFunc()

			for _, want := range []int64{normal.ID, owner.ID} {
				var excluded map[int64]struct{}
				if want == owner.ID {
					excluded = map[int64]struct{}{normal.ID: {}}
				}
				a, err := svc.SelectAccountForModelWithExclusions(ctx, &groupID, "", "gpt-6-sol", excluded)
				require.NoError(t, err)
				require.Equal(t, want, a.ID)
				selection, err := svc.SelectAccountWithLoadAwareness(ctx, &groupID, "", "gpt-6-sol", excluded)
				require.NoError(t, err)
				require.Equal(t, want, selection.Account.ID)
				selection.ReleaseFunc()
			}
		})
	}
}
