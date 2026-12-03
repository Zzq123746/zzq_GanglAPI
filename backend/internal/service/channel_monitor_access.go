package service

import (
	"context"
	"fmt"
	"time"
)

// GetSubscribedMonitorGroups deliberately excludes public/pay-as-you-go groups.
// Read subscriptions on every request so expiry and revocation take effect
// without waiting for gateway credential caches to expire.
func (s *APIKeyService) GetSubscribedMonitorGroups(ctx context.Context, userID int64) ([]Group, error) {
	if s == nil || s.userSubRepo == nil || s.groupRepo == nil || userID <= 0 {
		return nil, fmt.Errorf("channel monitor subscription authorization unavailable")
	}
	subscriptions, err := s.userSubRepo.ListActiveByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list monitor subscriptions: %w", err)
	}
	now := time.Now()
	allowed := make(map[int64]struct{}, len(subscriptions))
	for _, sub := range subscriptions {
		if sub.UserID == userID && sub.GroupID > 0 && sub.DeletedAt == nil &&
			sub.Status == SubscriptionStatusActive && !sub.StartsAt.After(now) && sub.ExpiresAt.After(now) {
			allowed[sub.GroupID] = struct{}{}
		}
	}
	result := make([]Group, 0, len(allowed))
	if len(allowed) == 0 {
		return result, nil
	}
	groups, err := s.groupRepo.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list monitor groups: %w", err)
	}
	for _, group := range groups {
		if _, ok := allowed[group.ID]; ok && group.Status == StatusActive && group.IsSubscriptionType() {
			result = append(result, group)
		}
	}
	return result, nil
}
