package repository

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestManagedSyncIntervalReservesAnonymousGitHubCapacity(t *testing.T) {
	client := &githubReleaseClient{}

	require.Equal(t, 15*time.Minute, client.ManagedSyncInterval())

	client.updateGitHubToken = "read-only-token"
	require.Equal(t, time.Minute, client.ManagedSyncInterval())
}
