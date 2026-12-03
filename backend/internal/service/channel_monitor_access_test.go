//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type monitorSubscriptionRepoStub struct {
	UserSubscriptionRepository
	rows []UserSubscription
	err  error
}

func (r *monitorSubscriptionRepoStub) ListActiveByUserID(context.Context, int64) ([]UserSubscription, error) {
	return r.rows, r.err
}

type monitorGroupRepoStub struct {
	GroupRepository
	rows []Group
	err  error
}

func (r *monitorGroupRepoStub) ListActive(context.Context) ([]Group, error) { return r.rows, r.err }

func TestSubscribedMonitorGroupsRejectUnsubscribedAndInvalidGrants(t *testing.T) {
	now := time.Now()
	active := func(id int64) UserSubscription {
		return UserSubscription{UserID: 42, GroupID: id, Status: SubscriptionStatusActive, StartsAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)}
	}
	rows := []UserSubscription{active(1), active(2), active(3), active(4), active(5), active(6), active(7), active(8), active(9)}
	rows[1].ExpiresAt = now.Add(-time.Second)
	rows[2].Status = SubscriptionStatusRevoked
	rows[3].StartsAt = now.Add(time.Hour)
	rows[4].DeletedAt = &now
	rows[5].UserID = 99
	groups := []Group{}
	for id := int64(1); id <= 10; id++ {
		groups = append(groups, Group{ID: id, Name: "group", Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeSubscription})
	}
	groups[6].Status = StatusDisabled
	groups[7].SubscriptionType = SubscriptionTypeStandard
	subs := &monitorSubscriptionRepoStub{rows: rows}
	svc := &APIKeyService{userSubRepo: subs, groupRepo: &monitorGroupRepoStub{rows: groups}}
	got, err := svc.GetSubscribedMonitorGroups(context.Background(), 42)
	require.NoError(t, err)
	require.Equal(t, []Group{groups[0], groups[8]}, got)
	// Revocation takes effect on the next request without a cached grant.
	subs.rows = nil
	got, err = svc.GetSubscribedMonitorGroups(context.Background(), 42)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Empty(t, got)
}

func TestSubscribedMonitorGroupsFailClosed(t *testing.T) {
	failure := errors.New("database unavailable")
	svc := &APIKeyService{userSubRepo: &monitorSubscriptionRepoStub{err: failure}, groupRepo: &monitorGroupRepoStub{}}
	got, err := svc.GetSubscribedMonitorGroups(context.Background(), 42)
	require.ErrorIs(t, err, failure)
	require.Nil(t, got)
	svc.userSubRepo = &monitorSubscriptionRepoStub{rows: []UserSubscription{{UserID: 42, GroupID: 1, Status: SubscriptionStatusActive, ExpiresAt: time.Now().Add(time.Hour)}}}
	svc.groupRepo = &monitorGroupRepoStub{err: failure}
	got, err = svc.GetSubscribedMonitorGroups(context.Background(), 42)
	require.ErrorIs(t, err, failure)
	require.Nil(t, got)
	_, err = (&APIKeyService{}).GetSubscribedMonitorGroups(context.Background(), 42)
	require.Error(t, err)
}
