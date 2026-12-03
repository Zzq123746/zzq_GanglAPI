//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelMonitorSharedPoolDoesNotChangeProbeCredentials(t *testing.T) {
	repo := &duplicateChannelMonitorRepoStub{}
	svc := NewChannelMonitorService(repo, &duplicateChannelMonitorEncryptor{})
	m, err := svc.Create(context.Background(), ChannelMonitorCreateParams{
		Name: "shared pool", Provider: MonitorProviderOpenAI, APIMode: MonitorAPIModeResponses,
		Endpoint: "https://1.1.1.1", APIKey: "pool-A-key", PrimaryModel: "gpt-6-astra",
		GroupName: "pool-A", Enabled: true, IntervalSeconds: 60, ShareWithSubscriptionGroups: true,
	})
	require.NoError(t, err)
	require.True(t, m.ShareWithSubscriptionGroups)
	require.Equal(t, "NEW:pool-A-key", repo.created[0].APIKey)
	require.Equal(t, "pool-A", m.GroupName)
	name := "renamed"
	require.NoError(t, applyMonitorUpdate(m, ChannelMonitorUpdateParams{Name: &name}))
	require.True(t, m.ShareWithSubscriptionGroups, "unrelated updates must preserve the sharing choice")
	shared := false
	require.NoError(t, applyMonitorUpdate(m, ChannelMonitorUpdateParams{ShareWithSubscriptionGroups: &shared}))
	require.False(t, m.ShareWithSubscriptionGroups)
	require.Equal(t, "pool-A-key", m.APIKey)
	require.Equal(t, "pool-A", m.GroupName)
}
