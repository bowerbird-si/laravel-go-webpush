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
// Queue JSON contains subscription credentials and must be kept private.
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
}

// OneSubscription builds a laravel-notification-channels/webpush route for one subscription.
func OneSubscription(sub webpush.Subscription) Route { return Subscriptions(sub) }

// Subscriptions builds a laravel-notification-channels/webpush route in delivery order.
func Subscriptions(subs ...webpush.Subscription) Route {
	if len(subs) == 0 {
		return Route{}
	}
	wire := make([]subscriptionWire, len(subs))
	for i, sub := range subs {
		wire[i] = subscriptionWire(sub)
	}
	data, _ := json.Marshal(wire) // The wire fields are all strings.
	return Route{encoded: string(data), count: len(wire)}
}

// FromRecords builds a laravel-notification-channels/webpush route from stored PushSubscription records.
func FromRecords(records ...PushSubscription) Route {
	subs := make([]webpush.Subscription, len(records))
	for i, record := range records {
		subs[i] = record.ToSubscription()
	}
	return Subscriptions(subs...)
}

// IsZero reports whether laravel-notification-channels/webpush WebPushChannel should skip delivery.
func (r Route) IsZero() bool { return r.count == 0 }

// Subscriptions returns a copy of the laravel-notification-channels/webpush destinations.
func (r Route) Subscriptions() []webpush.Subscription {
	if r.IsZero() {
		return nil
	}
	var wire []subscriptionWire
	_ = json.Unmarshal([]byte(r.encoded), &wire) // Routes always hold canonical JSON.
	subs := make([]webpush.Subscription, len(wire))
	for i, sub := range wire {
		subs[i] = webpush.Subscription(sub)
	}
	return subs
}

// MarshalJSON preserves laravel-notification-channels/webpush delivery credentials for queued jobs.
func (r Route) MarshalJSON() ([]byte, error) {
	if r.IsZero() {
		return []byte("[]"), nil
	}
	return []byte(r.encoded), nil
}

// UnmarshalJSON restores the laravel-notification-channels/webpush destinations for a queued job.
func (r *Route) UnmarshalJSON(data []byte) error {
	var wire []subscriptionWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return webpush.ErrInvalidEndpoint
	}
	subs := make([]webpush.Subscription, len(wire))
	for i, sub := range wire {
		if sub.Endpoint == "" || len(sub.Endpoint) > webpush.MaxEndpointLength {
			return webpush.ErrInvalidEndpoint
		}
		if sub.ContentEncoding != "" && !sub.ContentEncoding.IsValid() {
			return webpush.ErrUnsupportedContentEncoding
		}
		subs[i] = webpush.Subscription(sub)
	}
	*r = Subscriptions(subs...)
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
	WebPushRoute() Route
}
