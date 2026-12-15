package laravelwebpush

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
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

// VerifyRecord checks the in-memory PHP PushSubscription against its queued owner, endpoint and revision.
func (s *MemoryStore) VerifyRecord(ctx context.Context, id int64, ownerType, ownerID, endpoint, revision string) (PushSubscription, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return PushSubscription{}, false, err
	}
	record, ok := s.rows[endpoint]
	if !ok || !record.matchesRoute(id, ownerType, ownerID, endpoint, revision) {
		return PushSubscription{}, false, nil
	}
	return record, true, nil
}

// CompareAndDelete prunes an in-memory PHP PushSubscription only if it still matches the attempted delivery.
func (s *MemoryStore) CompareAndDelete(ctx context.Context, prior PushSubscription) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if record, ok := s.rows[prior.Endpoint]; !ok || !record.matchesRecord(prior) {
		return false, nil
	}
	delete(s.rows, prior.Endpoint)
	return true, nil
}

// String summarizes the laravel-notification-channels/webpush PushSubscription test store by count.
func (s *MemoryStore) String() string {
	if s == nil {
		return "MemoryStore{Count:0}"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprintf("MemoryStore{Count:%d}", len(s.rows))
}

// GoString redacts laravel-notification-channels/webpush PushSubscription test data in Go syntax.
func (s *MemoryStore) GoString() string { return s.String() }

// Format redacts laravel-notification-channels/webpush PushSubscription test data across formatting verbs.
func (s *MemoryStore) Format(fm fmt.State, _ rune) { _, _ = io.WriteString(fm, s.String()) }

// LogValue redacts laravel-notification-channels/webpush PushSubscription test data in structured logs.
func (s *MemoryStore) LogValue() slog.Value { return slog.StringValue(s.String()) }

// MarshalText redacts laravel-notification-channels/webpush PushSubscription test data in text.
func (s *MemoryStore) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// MarshalJSON redacts laravel-notification-channels/webpush PushSubscription test data in diagnostic JSON.
func (s *MemoryStore) MarshalJSON() ([]byte, error) { return json.Marshal(s.String()) }
