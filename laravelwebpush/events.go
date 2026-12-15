package laravelwebpush

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
)

// NotificationSent is the laravel-notification-channels/webpush event for a successful delivery.
type NotificationSent struct {
	// Report is the delivery report on the PHP NotificationSent event.
	Report webpush.MessageSentReport
	// Subscription is the recipient on the PHP NotificationSent event.
	Subscription webpush.Subscription
	// Message is the message associated with the PHP NotificationSent event.
	Message webpush.PayloadMessage
}

// String shows delivery status for laravel-notification-channels/webpush NotificationSent.
func (e NotificationSent) String() string {
	return fmt.Sprintf("NotificationSent{StatusCode:%d}", e.Report.StatusCode)
}

// GoString redacts laravel-notification-channels/webpush NotificationSent in Go syntax.
func (e NotificationSent) GoString() string { return e.String() }

// Format redacts laravel-notification-channels/webpush NotificationSent across formatting verbs.
func (e NotificationSent) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, e.String()) }

// LogValue shows delivery status for laravel-notification-channels/webpush NotificationSent.
func (e NotificationSent) LogValue() slog.Value { return slog.StringValue(e.String()) }

// MarshalText redacts the message and subscription of the PHP NotificationSent event.
func (e NotificationSent) MarshalText() ([]byte, error) { return []byte(e.String()), nil }

// MarshalJSON emits only delivery status from the PHP NotificationSent event.
func (e NotificationSent) MarshalJSON() ([]byte, error) { return json.Marshal(e.String()) }

// NotificationFailed is the laravel-notification-channels/webpush event for a failed delivery.
type NotificationFailed struct {
	// Report is the delivery report on the PHP NotificationFailed event.
	Report webpush.MessageSentReport
	// Subscription is the recipient on the PHP NotificationFailed event.
	Subscription webpush.Subscription
	// Message is the message associated with the PHP NotificationFailed event.
	Message webpush.PayloadMessage
}

// String shows delivery status for laravel-notification-channels/webpush NotificationFailed.
func (e NotificationFailed) String() string {
	return fmt.Sprintf("NotificationFailed{StatusCode:%d Expired:%t}", e.Report.StatusCode, e.Report.IsSubscriptionExpired())
}

// GoString redacts laravel-notification-channels/webpush NotificationFailed in Go syntax.
func (e NotificationFailed) GoString() string { return e.String() }

// Format redacts laravel-notification-channels/webpush NotificationFailed across formatting verbs.
func (e NotificationFailed) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, e.String()) }

// LogValue shows delivery status for laravel-notification-channels/webpush NotificationFailed.
func (e NotificationFailed) LogValue() slog.Value { return slog.StringValue(e.String()) }

// MarshalText redacts the message and subscription of the PHP NotificationFailed event.
func (e NotificationFailed) MarshalText() ([]byte, error) { return []byte(e.String()), nil }

// MarshalJSON emits only delivery status from the PHP NotificationFailed event.
func (e NotificationFailed) MarshalJSON() ([]byte, error) { return json.Marshal(e.String()) }
