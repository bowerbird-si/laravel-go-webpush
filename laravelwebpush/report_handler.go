package laravelwebpush

import (
	"context"
	"errors"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	"go.laravel.com/event"
)

// SubscriptionDeleter removes an expired laravel-notification-channels/webpush PushSubscription.
type SubscriptionDeleter interface {
	DeleteByEndpoint(ctx context.Context, endpoint string) error
}

// ReportHandler corresponds to laravel-notification-channels/webpush ReportHandlerInterface.
type ReportHandler interface {
	HandleReport(ctx context.Context, report webpush.MessageSentReport, sub webpush.Subscription, msg webpush.PayloadMessage) error
}

// DefaultReportHandler dispatches events and prunes expired subscriptions as
// laravel-notification-channels/webpush ReportHandler does.
type DefaultReportHandler struct {
	Store SubscriptionDeleter
}

// HandleReport dispatches the laravel-notification-channels/webpush delivery event.
// For expired subscriptions it attempts pruning before dispatching NotificationFailed.
func (h DefaultReportHandler) HandleReport(ctx context.Context, report webpush.MessageSentReport, sub webpush.Subscription, msg webpush.PayloadMessage) error {
	if report.IsSuccess() {
		return event.Dispatch(ctx, NotificationSent{report, sub, msg})
	}
	var err error
	if report.IsSubscriptionExpired() && h.Store != nil {
		err = h.Store.DeleteByEndpoint(ctx, sub.Endpoint)
	}
	return errors.Join(err, event.Dispatch(ctx, NotificationFailed{report, sub, msg}))
}
