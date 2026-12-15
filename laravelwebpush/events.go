package laravelwebpush

import (
	"fmt"
	"io"
	"log/slog"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
)

// NotificationSent is the laravel-notification-channels/webpush event for a successful delivery.
type NotificationSent struct {
	Report       webpush.MessageSentReport
	Subscription webpush.Subscription
	Message      webpush.PayloadMessage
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

// NotificationFailed is the laravel-notification-channels/webpush event for a failed delivery.
type NotificationFailed struct {
	Report       webpush.MessageSentReport
	Subscription webpush.Subscription
	Message      webpush.PayloadMessage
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
