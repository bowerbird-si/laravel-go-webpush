package laravelwebpush

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	"go.laravel.com/db"
)

// PushSubscription is the stored laravel-notification-channels/webpush PushSubscription model.
type PushSubscription struct {
	ID               int64
	SubscribableType string
	SubscribableID   string
	Endpoint         string
	PublicKey        string
	AuthToken        string
	ContentEncoding  webpush.ContentEncoding
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// ToSubscription converts the record as laravel-notification-channels/webpush WebPushChannel does.
func (s PushSubscription) ToSubscription() webpush.Subscription {
	return channelSubscription(webpush.Subscription{
		Endpoint: s.Endpoint, PublicKey: s.PublicKey, AuthToken: s.AuthToken,
		ContentEncoding: s.ContentEncoding,
	})
}

// String redacts the credentials and owner of a laravel-notification-channels/webpush PushSubscription.
func (s PushSubscription) String() string { return fmt.Sprintf("PushSubscription{ID:%d}", s.ID) }

// GoString redacts laravel-notification-channels/webpush PushSubscription credentials in Go syntax.
func (s PushSubscription) GoString() string { return s.String() }

// Format redacts laravel-notification-channels/webpush PushSubscription credentials across formatting verbs.
func (s PushSubscription) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, s.String()) }

// LogValue shows only the laravel-notification-channels/webpush PushSubscription record ID.
func (s PushSubscription) LogValue() slog.Value { return slog.StringValue(s.String()) }

// SubscriptionStore implements laravel-notification-channels/webpush HasPushSubscriptions over Laravel's database.
type SubscriptionStore struct {
	table      string
	connection string
}

// NewSubscriptionStore opens a laravel-notification-channels/webpush PushSubscription repository
// on the database supplied by each operation's context.
func NewSubscriptionStore(tableName string) (*SubscriptionStore, error) {
	if !tableIdentifier.MatchString(tableName) {
		return nil, ErrInvalidTableName
	}
	return &SubscriptionStore{table: tableName}, nil
}

func (s *SubscriptionStore) scope(ctx context.Context) context.Context {
	if s.connection == "" {
		return ctx
	}
	// Within preserves an enclosing transaction on the named connection.
	selected := db.Connection(ctx, s.connection)
	return db.From(selected).Within(ctx).Context(ctx)
}

type subscriptionRow struct {
	ID               int64
	SubscribableType string
	SubscribableID   string
	Endpoint         string
	PublicKey        *string
	AuthToken        *string
	ContentEncoding  *string
	CreatedAt        *time.Time
	UpdatedAt        *time.Time
}

func (r subscriptionRow) record() PushSubscription {
	s := PushSubscription{ID: r.ID, SubscribableType: r.SubscribableType, SubscribableID: r.SubscribableID, Endpoint: r.Endpoint}
	if r.PublicKey != nil {
		s.PublicKey = *r.PublicKey
	}
	if r.AuthToken != nil {
		s.AuthToken = *r.AuthToken
	}
	if r.ContentEncoding != nil {
		s.ContentEncoding = webpush.ContentEncoding(*r.ContentEncoding)
	}
	if r.CreatedAt != nil {
		s.CreatedAt = *r.CreatedAt
	}
	if r.UpdatedAt != nil {
		s.UpdatedAt = *r.UpdatedAt
	}
	return s
}

func (s *SubscriptionStore) owned(ownerType, ownerID string) *db.Query {
	return db.Table(s.table).WhereEq("subscribable_type", ownerType).WhereEq("subscribable_id", ownerID)
}

// SubscriptionsFor implements laravel-notification-channels/webpush HasPushSubscriptions::pushSubscriptions.
func (s *SubscriptionStore) SubscriptionsFor(ctx context.Context, ownerType, ownerID string) ([]PushSubscription, error) {
	rows, err := s.owned(ownerType, ownerID).OrderBy("id").Get[subscriptionRow](s.scope(ctx))
	if err != nil {
		return nil, storeError(err)
	}
	records := make([]PushSubscription, len(rows))
	for i, row := range rows {
		records[i] = row.record()
	}
	return records, nil
}

// FindByEndpoint implements laravel-notification-channels/webpush PushSubscription::findByEndpoint.
func (s *SubscriptionStore) FindByEndpoint(ctx context.Context, endpoint string) (*PushSubscription, error) {
	row, err := db.Table(s.table).WhereEq("endpoint", endpoint).First[subscriptionRow](s.scope(ctx))
	if err != nil {
		return nil, storeError(err)
	}
	record := row.record()
	return &record, nil
}

// UpdateSubscription implements laravel-notification-channels/webpush HasPushSubscriptions::updatePushSubscription.
func (s *SubscriptionStore) UpdateSubscription(ctx context.Context, ownerType, ownerID string, sub webpush.Subscription) (PushSubscription, error) {
	if err := validateStoredSubscription(sub); err != nil {
		return PushSubscription{}, err
	}
	ctx = s.scope(ctx)
	// A concurrent insert can win the unique endpoint constraint before an
	// initially absent row is locked. Retry from a fresh transaction.
	for attempt := 0; ; attempt++ {
		record, err := db.TransactionValueWithAttempts(ctx, 3, func(tx context.Context) (PushSubscription, error) {
			return s.update(tx, ownerType, ownerID, sub)
		})
		if attempt == 2 || !db.IsUniqueViolation(err) || ctx.Err() != nil {
			return record, storeError(err)
		}
	}
}

func (s *SubscriptionStore) update(ctx context.Context, ownerType, ownerID string, sub webpush.Subscription) (PushSubscription, error) {
	table := db.Table(s.table)
	row, err := table.WhereEq("endpoint", sub.Endpoint).LockForUpdate().First[subscriptionRow](ctx)
	if err != nil && !db.IsNotFound(err) {
		return PushSubscription{}, err
	}
	now := time.Now().UTC().Truncate(db.From(ctx).TimePrecision())
	values := db.Values{
		"public_key": nullableString(sub.PublicKey), "auth_token": nullableString(sub.AuthToken),
		"content_encoding": nullableString(string(sub.ContentEncoding)), "updated_at": now,
	}
	if row.ID != 0 {
		prior := table.WhereEq("id", row.ID)
		if owns(ownerType, ownerID, row.record()) {
			if _, err := prior.Update(ctx, values); err != nil {
				return PushSubscription{}, err
			}
			return subscriptionRecord(row.ID, ownerType, ownerID, sub, row.record().CreatedAt, now), nil
		}
		if _, err := prior.Delete(ctx); err != nil {
			return PushSubscription{}, err
		}
	}
	values["subscribable_type"], values["subscribable_id"] = ownerType, ownerID
	values["endpoint"], values["created_at"] = sub.Endpoint, now
	id, err := table.InsertGetID(ctx, values)
	if err != nil {
		return PushSubscription{}, err
	}
	return subscriptionRecord(id, ownerType, ownerID, sub, now, now), nil
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func subscriptionRecord(id int64, ownerType, ownerID string, sub webpush.Subscription, created, updated time.Time) PushSubscription {
	return PushSubscription{
		ID: id, SubscribableType: ownerType, SubscribableID: ownerID, Endpoint: sub.Endpoint,
		PublicKey: sub.PublicKey, AuthToken: sub.AuthToken, ContentEncoding: sub.ContentEncoding,
		CreatedAt: created, UpdatedAt: updated,
	}
}

func validateStoredSubscription(sub webpush.Subscription) error {
	if _, err := webpush.ValidateEndpoint(sub.Endpoint); err != nil {
		return err
	}
	if sub.ContentEncoding != "" && !sub.ContentEncoding.IsValid() {
		return webpush.ErrUnsupportedContentEncoding
	}
	return nil
}

func owns(ownerType, ownerID string, record PushSubscription) bool {
	return record.SubscribableType == ownerType && record.SubscribableID == ownerID
}

func storeError(err error) error {
	switch {
	case err == nil:
		return nil
	case db.IsNotFound(err):
		return ErrSubscriptionNotFound
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		// Driver errors may quote endpoint values and credentials.
		return errors.New("laravelwebpush: subscription database operation failed")
	}
}

// OwnsSubscription implements laravel-notification-channels/webpush HasPushSubscriptions::ownsPushSubscription.
func (*SubscriptionStore) OwnsSubscription(ownerType, ownerID string, record PushSubscription) bool {
	return owns(ownerType, ownerID, record)
}

// DeleteSubscription implements laravel-notification-channels/webpush HasPushSubscriptions::deletePushSubscription.
func (s *SubscriptionStore) DeleteSubscription(ctx context.Context, ownerType, ownerID, endpoint string) error {
	_, err := s.owned(ownerType, ownerID).WhereEq("endpoint", endpoint).Delete(s.scope(ctx))
	return storeError(err)
}

// DeleteByEndpoint removes a laravel-notification-channels/webpush PushSubscription by its unique endpoint.
func (s *SubscriptionStore) DeleteByEndpoint(ctx context.Context, endpoint string) error {
	_, err := db.Table(s.table).WhereEq("endpoint", endpoint).Delete(s.scope(ctx))
	return storeError(err)
}
