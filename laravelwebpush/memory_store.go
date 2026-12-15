package laravelwebpush

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
)

// MemoryStore implements laravel-notification-channels/webpush HasPushSubscriptions in memory.
// Its zero value is ready to use and supports concurrent callers.
type MemoryStore struct {
	mu     sync.Mutex
	rows   map[string]PushSubscription
	nextID int64
}

// SubscriptionsFor implements laravel-notification-channels/webpush HasPushSubscriptions::pushSubscriptions.
func (s *MemoryStore) SubscriptionsFor(ctx context.Context, ownerType, ownerID string) ([]PushSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	records := []PushSubscription{}
	for _, record := range s.rows {
		if owns(ownerType, ownerID, record) {
			records = append(records, record)
		}
	}
	slices.SortFunc(records, func(a, b PushSubscription) int { return cmp.Compare(a.ID, b.ID) })
	return records, nil
}

// FindByEndpoint implements laravel-notification-channels/webpush PushSubscription::findByEndpoint.
func (s *MemoryStore) FindByEndpoint(ctx context.Context, endpoint string) (*PushSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	record, ok := s.rows[endpoint]
	if !ok {
		return nil, ErrSubscriptionNotFound
	}
	return &record, nil
}

// UpdateSubscription implements laravel-notification-channels/webpush HasPushSubscriptions::updatePushSubscription.
func (s *MemoryStore) UpdateSubscription(ctx context.Context, ownerType, ownerID string, sub webpush.Subscription) (PushSubscription, error) {
	if err := validateStoredSubscription(sub); err != nil {
		return PushSubscription{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return PushSubscription{}, err
	}
	now := time.Now().UTC()
	record, found := s.rows[sub.Endpoint]
	if found && owns(ownerType, ownerID, record) {
		record = subscriptionRecord(record.ID, ownerType, ownerID, sub, record.CreatedAt, now)
	} else {
		s.nextID++
		record = subscriptionRecord(s.nextID, ownerType, ownerID, sub, now, now)
	}
	if s.rows == nil {
		s.rows = make(map[string]PushSubscription)
	}
	s.rows[sub.Endpoint] = record
	return record, nil
}

// OwnsSubscription implements laravel-notification-channels/webpush HasPushSubscriptions::ownsPushSubscription.
func (*MemoryStore) OwnsSubscription(ownerType, ownerID string, record PushSubscription) bool {
	return owns(ownerType, ownerID, record)
}

// DeleteSubscription implements laravel-notification-channels/webpush HasPushSubscriptions::deletePushSubscription.
func (s *MemoryStore) DeleteSubscription(ctx context.Context, ownerType, ownerID, endpoint string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if record, ok := s.rows[endpoint]; ok && owns(ownerType, ownerID, record) {
		delete(s.rows, endpoint)
	}
	return nil
}

// DeleteByEndpoint removes a laravel-notification-channels/webpush PushSubscription by endpoint.
func (s *MemoryStore) DeleteByEndpoint(ctx context.Context, endpoint string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	delete(s.rows, endpoint)
	return nil
}
