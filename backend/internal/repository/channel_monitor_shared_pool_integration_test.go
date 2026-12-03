//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorSharedPoolPersistsAndDefaultsToPrivate(t *testing.T) {
	ctx := context.Background()
	repo := NewChannelMonitorRepository(integrationEntClient, integrationDB)
	m := &service.ChannelMonitor{Name: "shared-pool-regression", Provider: "openai", APIMode: "responses",
		Endpoint: "https://example.test", APIKey: "encrypted", PrimaryModel: "gpt-6-astra", GroupName: "source-pool",
		Enabled: true, IntervalSeconds: 60, CreatedBy: 1}
	require.NoError(t, repo.Create(ctx, m))
	t.Cleanup(func() { _ = repo.Delete(ctx, m.ID) })
	loaded, err := repo.GetByID(ctx, m.ID)
	require.NoError(t, err)
	require.False(t, loaded.ShareWithSubscriptionGroups)
	require.False(t, loaded.PublicOnHomepage)
	loaded.ShareWithSubscriptionGroups = true
	loaded.PublicOnHomepage = true
	require.NoError(t, repo.Update(ctx, loaded))
	loaded, err = repo.GetByID(ctx, m.ID)
	require.NoError(t, err)
	require.True(t, loaded.ShareWithSubscriptionGroups)
	require.True(t, loaded.PublicOnHomepage)
	views, err := service.NewChannelMonitorService(repo, nil).ListUserView(ctx)
	require.NoError(t, err)
	found := false
	for _, view := range views {
		if view.ID == m.ID {
			require.True(t, view.ShareWithSubscriptionGroups)
			require.True(t, view.PublicOnHomepage)
			found = true
		}
	}
	require.True(t, found)
	detail, err := service.NewChannelMonitorService(repo, nil).GetUserDetail(ctx, m.ID)
	require.NoError(t, err)
	require.True(t, detail.ShareWithSubscriptionGroups)
	loaded.ShareWithSubscriptionGroups = false
	loaded.PublicOnHomepage = false
	require.NoError(t, repo.Update(ctx, loaded))
	loaded, err = repo.GetByID(ctx, m.ID)
	require.NoError(t, err)
	require.False(t, loaded.ShareWithSubscriptionGroups)
	// Default applies even to older clients that omit the new field entirely.
	legacy, err := integrationEntClient.ChannelMonitor.Create().SetName("legacy-private-monitor").SetProvider("openai").
		SetEndpoint("https://example.test").SetAPIKeyEncrypted("encrypted").SetPrimaryModel("gpt-6-astra").
		SetIntervalSeconds(60).SetCreatedBy(1).Save(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = repo.Delete(ctx, legacy.ID) })
	require.False(t, legacy.ShareWithSubscriptionGroups)
	require.False(t, legacy.PublicOnHomepage)
}

func TestSubscribedMonitorGroupsWithRealSubscriptionRecords(t *testing.T) {
	ctx := context.Background()
	client := testEntTx(t).Client()
	user := mustCreateUser(t, client, &service.User{Username: "shared-monitor-subscriber"})
	group := mustCreateGroup(t, client, &service.Group{Name: "openai_subscribe_50", Platform: service.PlatformOpenAI, SubscriptionType: service.SubscriptionTypeSubscription})
	other := mustCreateGroup(t, client, &service.Group{Name: "openai_subscribe_100", Platform: service.PlatformOpenAI, SubscriptionType: service.SubscriptionTypeSubscription})
	sub := mustCreateSubscription(t, client, &service.UserSubscription{UserID: user.ID, GroupID: group.ID, StartsAt: time.Now().Add(-time.Hour), ExpiresAt: time.Now().Add(30 * 24 * time.Hour)})
	svc := service.NewAPIKeyService(nil, nil, NewGroupRepository(client, integrationDB), NewUserSubscriptionRepository(client), nil, nil, &config.Config{})
	groups, err := svc.GetSubscribedMonitorGroups(ctx, user.ID)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, group.ID, groups[0].ID)
	require.NotEqual(t, other.ID, groups[0].ID)
	require.Equal(t, group.Name, groups[0].Name)
	require.NoError(t, client.UserSubscription.UpdateOneID(sub.ID).SetExpiresAt(time.Now().Add(-time.Minute)).Exec(ctx))
	groups, err = svc.GetSubscribedMonitorGroups(ctx, user.ID)
	require.NoError(t, err)
	require.Empty(t, groups)
}
