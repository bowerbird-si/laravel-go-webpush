package laravelwebpush

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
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
	// ID is the primary key of the PHP PushSubscription.
	ID int64
	// SubscribableType is the morph type of the PHP PushSubscription::subscribable() relation.
	SubscribableType string
	// SubscribableID is the owner key of the PHP PushSubscription::subscribable() relation.
	SubscribableID string
	// Endpoint is the delivery URL in the PHP PushSubscription endpoint field.
	Endpoint string
	// PublicKey is the browser P-256 point in the PHP PushSubscription public_key field.
	PublicKey string
	// AuthToken is the browser auth secret in the PHP PushSubscription auth_token field.
	AuthToken string
	// ContentEncoding is the wire encoding in the PHP PushSubscription content_encoding field.
	ContentEncoding webpush.ContentEncoding
	// CreatedAt is the creation time in the PHP PushSubscription created_at field.
	CreatedAt time.Time
	// UpdatedAt is the update time in the PHP PushSubscription updated_at field.
	UpdatedAt time.Time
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

// MarshalText redacts credentials and owner details from a PHP PushSubscription.
func (s PushSubscription) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// MarshalJSON emits only the record ID of a PHP PushSubscription for diagnostics.
func (s PushSubscription) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct{ ID int64 }{s.ID})
}

// SubscriptionVerifier rechecks the PHP PushSubscription that backed a queued route.
// A missing record or changed revision returns false.
type SubscriptionVerifier interface {
	// VerifyRecord checks that the PHP PushSubscription still matches a queued recipient.
	VerifyRecord(ctx context.Context, id int64, ownerType, ownerID, endpoint, revision string) (PushSubscription, bool, error)
}

func (s PushSubscription) revision() string {
	h := sha256.New()
	// Length prefixes preserve byte-exact field boundaries, including for non-UTF-8 values.
	fmt.Fprintf(h, "%d:%d:", s.ID, s.UpdatedAt.UTC().UnixNano())
	for _, field := range []string{s.SubscribableType, s.SubscribableID, s.Endpoint, s.PublicKey, s.AuthToken, string(s.ContentEncoding)} {
		fmt.Fprintf(h, "%d:%s", len(field), field)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s PushSubscription) matchesRoute(id int64, ownerType, ownerID, endpoint, revision string) bool {
	return s.ID == id && owns(ownerType, ownerID, s) && s.Endpoint == endpoint &&
		subtle.ConstantTimeCompare([]byte(s.revision()), []byte(revision)) == 1
}

func (s PushSubscription) matchesRecord(prior PushSubscription) bool {
	return s.ID == prior.ID && owns(prior.SubscribableType, prior.SubscribableID, s) &&
		s.Endpoint == prior.Endpoint && s.PublicKey == prior.PublicKey &&
		subtle.ConstantTimeCompare([]byte(s.AuthToken), []byte(prior.AuthToken)) == 1 &&
		s.ContentEncoding == prior.ContentEncoding && s.UpdatedAt.Equal(prior.UpdatedAt)
}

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
	records := make([]PushSubscription, 0, len(rows))
	for _, row := range rows {
		if record := row.record(); owns(ownerType, ownerID, record) {
			records = append(records, record)
		}
	}
	return records, nil
}

// FindByEndpoint implements laravel-notification-channels/webpush PushSubscription::findByEndpoint.
func (s *SubscriptionStore) FindByEndpoint(ctx context.Context, endpoint string) (*PushSubscription, error) {
	record, err := findExactEndpoint(s.scope(ctx), db.Table(s.table), endpoint)
	if err != nil {
		return nil, storeError(err)
	}
	if record.ID == 0 {
		return nil, ErrSubscriptionNotFound
	}
	return &record, nil
}

func findExactEndpoint(ctx context.Context, table *db.Query, endpoint string) (PushSubscription, error) {
	rows, err := table.WhereEq("endpoint", endpoint).Get[subscriptionRow](ctx)
	if err != nil {
		return PushSubscription{}, err
	}
	for _, row := range rows {
		if row.Endpoint == endpoint {
			return row.record(), nil
		}
	}
	return PushSubscription{}, nil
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
	row, err := findExactEndpoint(ctx, table.LockForUpdate(), sub.Endpoint)
	if err != nil {
		return PushSubscription{}, err
	}
	now := time.Now().UTC().Truncate(db.From(ctx).TimePrecision())
	values := db.Values{
		"public_key": nullableString(sub.PublicKey), "auth_token": nullableString(sub.AuthToken),
		"content_encoding": nullableString(string(sub.ContentEncoding)), "updated_at": now,
	}
	if row.ID != 0 {
		prior := table.WhereEq("id", row.ID)
		if owns(ownerType, ownerID, row) {
			if _, err := prior.Update(ctx, values); err != nil {
				return PushSubscription{}, err
			}
			return s.recordByID(ctx, row.ID)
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
	return s.recordByID(ctx, id)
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
	return webpush.ValidateSubscriptionKeys(sub.PublicKey, sub.AuthToken)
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
	return s.deleteEndpoint(ctx, endpoint, func(record PushSubscription) bool {
		return owns(ownerType, ownerID, record)
	})
}

// DeleteByEndpoint removes a laravel-notification-channels/webpush PushSubscription by its unique endpoint.
func (s *SubscriptionStore) DeleteByEndpoint(ctx context.Context, endpoint string) error {
	return s.deleteEndpoint(ctx, endpoint, func(PushSubscription) bool { return true })
}

func (s *SubscriptionStore) deleteEndpoint(ctx context.Context, endpoint string, matches func(PushSubscription) bool) error {
	err := db.TransactionWithAttempts(s.scope(ctx), 3, func(tx context.Context) error {
		table := db.Table(s.table)
		record, err := findExactEndpoint(tx, table.LockForUpdate(), endpoint)
		if err != nil || record.ID == 0 || !matches(record) {
			return err
		}
		_, err = table.WhereEq("id", record.ID).Delete(tx)
		return err
	})
	return storeError(err)
}

func (s *SubscriptionStore) recordByID(ctx context.Context, id int64) (PushSubscription, error) {
	row, err := db.Table(s.table).WhereEq("id", id).LockForUpdate().First[subscriptionRow](ctx)
	if db.IsNotFound(err) {
		return PushSubscription{}, nil
	}
	return row.record(), err
}

// VerifyRecord checks the PHP PushSubscription against its queued owner, endpoint and revision.
func (s *SubscriptionStore) VerifyRecord(ctx context.Context, id int64, ownerType, ownerID, endpoint, revision string) (PushSubscription, bool, error) {
	// Read from the writer so replica lag cannot revive a deleted or transferred subscription.
	record, err := db.TransactionValueWithAttempts(s.scope(ctx), 3, func(tx context.Context) (PushSubscription, error) {
		return s.recordByID(tx, id)
	})
	if err != nil || record.ID == 0 || !record.matchesRoute(id, ownerType, ownerID, endpoint, revision) {
		return PushSubscription{}, false, storeError(err)
	}
	return record, true, nil
}

// CompareAndDelete prunes a PHP PushSubscription only if it still matches the attempted delivery.
func (s *SubscriptionStore) CompareAndDelete(ctx context.Context, prior PushSubscription) (bool, error) {
	if prior.ID <= 0 {
		return false, nil
	}
	deleted, err := db.TransactionValueWithAttempts(s.scope(ctx), 3, func(tx context.Context) (bool, error) {
		// The row lock serializes changes on MySQL and PostgreSQL. SQLite serializes
		// writers and rejects a conflicting read-to-write upgrade.
		record, err := s.recordByID(tx, prior.ID)
		if err != nil || !record.matchesRecord(prior) {
			return false, err
		}
		count, err := db.Table(s.table).WhereEq("id", prior.ID).Delete(tx)
		return count != 0, err
	})
	return deleted && err == nil, storeError(err)
}
