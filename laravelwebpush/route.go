package laravelwebpush

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
)

// Route is the comparable destination returned by laravel-notification-channels/webpush
// HasPushSubscriptions::routeNotificationForWebPush. Its zero value skips delivery.
// MarshalQueueJSON preserves private delivery data for a queue.
type Route struct {
	encoded string
	count   int
}

// Use a different type because Subscription's JSON is redacted for diagnostics.
type subscriptionWire struct {
	Endpoint        string                  `json:"endpoint"`
	PublicKey       string                  `json:"publicKey"`
	AuthToken       string                  `json:"authToken"`
	ContentEncoding webpush.ContentEncoding `json:"contentEncoding"`
	RecordID        int64                   `json:"recordId,omitempty"`
	OwnerType       string                  `json:"ownerType,omitempty"`
	OwnerID         string                  `json:"ownerId,omitempty"`
	Revision        string                  `json:"revision,omitempty"`
}

// OneSubscription builds a laravel-notification-channels/webpush route for one subscription.
func OneSubscription(sub webpush.Subscription) Route { return Subscriptions(sub) }

// Subscriptions builds a laravel-notification-channels/webpush route in delivery order.
func Subscriptions(subs ...webpush.Subscription) Route {
	wire := make([]subscriptionWire, len(subs))
	for i, sub := range subs {
		wire[i] = subscriptionWire{
			Endpoint: sub.Endpoint, PublicKey: sub.PublicKey,
			AuthToken: sub.AuthToken, ContentEncoding: sub.ContentEncoding,
		}
	}
	return newRoute(wire)
}

// FromRecords builds a laravel-notification-channels/webpush route from stored
// PushSubscription records. Records without a positive database ID are skipped
// so unbound records cannot silently bypass store ownership verification.
func FromRecords(records ...PushSubscription) Route {
	wire := make([]subscriptionWire, 0, len(records))
	for _, record := range records {
		if record.ID <= 0 {
			continue
		}
		sub := record.ToSubscription()
		wire = append(wire, subscriptionWire{
			Endpoint: sub.Endpoint, PublicKey: sub.PublicKey,
			AuthToken: sub.AuthToken, ContentEncoding: sub.ContentEncoding,
			RecordID: record.ID, OwnerType: record.SubscribableType,
			OwnerID: record.SubscribableID, Revision: record.revision(),
		})
	}
	return newRoute(wire)
}

func newRoute(wire []subscriptionWire) Route {
	if len(wire) == 0 {
		return Route{}
	}
	data, _ := json.Marshal(wire)
	return Route{encoded: string(data), count: len(wire)}
}

func (w subscriptionWire) subscription() webpush.Subscription {
	return webpush.Subscription{
		Endpoint: w.Endpoint, PublicKey: w.PublicKey,
		AuthToken: w.AuthToken, ContentEncoding: w.ContentEncoding,
	}
}

// IsZero reports whether laravel-notification-channels/webpush WebPushChannel should skip delivery.
func (r Route) IsZero() bool { return r.count == 0 }

// Subscriptions returns a copy of the laravel-notification-channels/webpush destinations.
func (r Route) Subscriptions() []webpush.Subscription {
	wire := r.entries()
	if len(wire) == 0 {
		return nil
	}
	subs := make([]webpush.Subscription, len(wire))
	for i, entry := range wire {
		subs[i] = entry.subscription()
	}
	return subs
}

func (r Route) entries() []subscriptionWire {
	if r.IsZero() {
		return nil
	}
	var wire []subscriptionWire
	_ = json.Unmarshal([]byte(r.encoded), &wire) // Routes always hold canonical JSON.
	return wire
}

// MarshalJSON emits the PHP WebPushChannel destination count for diagnostics.
func (r Route) MarshalJSON() ([]byte, error) { return json.Marshal(r.String()) }

// MarshalQueueJSON preserves the private PHP WebPushChannel destinations for queued delivery.
func (r Route) MarshalQueueJSON() ([]byte, error) {
	if r.IsZero() {
		return []byte("[]"), nil
	}
	return []byte(r.encoded), nil
}

// UnmarshalQueueJSON restores the private PHP WebPushChannel destinations for queued delivery.
func (r *Route) UnmarshalQueueJSON(data []byte) error {
	var wire []subscriptionWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return webpush.ErrInvalidEndpoint
	}
	for _, sub := range wire {
		if sub.RecordID < 0 || (sub.RecordID > 0) != (sub.Revision != "") ||
			(sub.RecordID == 0 && (sub.OwnerType != "" || sub.OwnerID != "")) {
			return ErrInvalidConfig
		}
		// Delivery validates endpoints, encoding, and keys per subscription so a
		// historical malformed record cannot prevent the rest of the route from being sent.
	}
	*r = newRoute(wire)
	return nil
}

// String shows only the count of laravel-notification-channels/webpush route destinations.
func (r Route) String() string { return fmt.Sprintf("webpush(%d subscriptions)", r.count) }

// GoString redacts laravel-notification-channels/webpush route credentials in Go syntax.
func (r Route) GoString() string { return r.String() }

// Format redacts laravel-notification-channels/webpush route credentials across formatting verbs.
func (r Route) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, r.String()) }

// LogValue reports only the laravel-notification-channels/webpush route count.
func (r Route) LogValue() slog.Value { return slog.StringValue(r.String()) }

// Notifiable supplies the route equivalent to laravel-notification-channels/webpush routeNotificationForWebPush.
type Notifiable interface {
	// WebPushRoute provides the PHP routeNotificationForWebPush() destinations.
	WebPushRoute() Route
}
