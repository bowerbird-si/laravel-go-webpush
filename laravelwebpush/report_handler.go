package laravelwebpush

import (
	"context"
	"errors"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	"go.laravel.com/event"
)

// SubscriptionDeleter removes an expired laravel-notification-channels/webpush PushSubscription.
type SubscriptionDeleter interface {
	// DeleteByEndpoint prunes a PHP PushSubscription by its endpoint.
	DeleteByEndpoint(ctx context.Context, endpoint string) error
}

// ConditionalSubscriptionDeleter prunes an expired PHP PushSubscription only
// when the stored record still matches the delivery attempt.
type ConditionalSubscriptionDeleter interface {
	// CompareAndDelete prunes an unchanged PHP PushSubscription.
	CompareAndDelete(ctx context.Context, record PushSubscription) (bool, error)
}

// ReportHandler corresponds to laravel-notification-channels/webpush ReportHandlerInterface.
type ReportHandler interface {
	// HandleReport processes the PHP ReportHandlerInterface delivery result.
	HandleReport(ctx context.Context, report webpush.MessageSentReport, sub webpush.Subscription, msg webpush.PayloadMessage) error
}

// DefaultReportHandler dispatches events and prunes expired subscriptions as
// laravel-notification-channels/webpush ReportHandler does.
type DefaultReportHandler struct {
	// Store serves the PHP ReportHandler’s subscription cleanup.
	Store SubscriptionDeleter

	// AllowUnboundEndpointDelete opts ad-hoc routes into the PHP ReportHandler's
	// endpoint-only expiry cleanup.
	AllowUnboundEndpointDelete bool
}

// HandleReport dispatches the laravel-notification-channels/webpush delivery event.
// For expired subscriptions it attempts pruning before dispatching NotificationFailed.
func (h DefaultReportHandler) HandleReport(ctx context.Context, report webpush.MessageSentReport, sub webpush.Subscription, msg webpush.PayloadMessage) error {
	return h.handleReport(ctx, report, sub, msg, PushSubscription{}, true)
}

func (h DefaultReportHandler) handleReport(ctx context.Context, report webpush.MessageSentReport, sub webpush.Subscription, msg webpush.PayloadMessage, prior PushSubscription, allowPrune bool) error {
	if report.IsSuccess() {
		return event.Dispatch(ctx, NotificationSent{report, sub, msg})
	}
	var err error
	if report.IsSubscriptionExpired() && allowPrune {
		if prior.ID > 0 {
			if store, ok := h.Store.(ConditionalSubscriptionDeleter); ok {
				_, err = store.CompareAndDelete(ctx, prior)
			}
		} else if h.AllowUnboundEndpointDelete && h.Store != nil {
			err = h.Store.DeleteByEndpoint(ctx, sub.Endpoint)
		}
	}
	return errors.Join(err, event.Dispatch(ctx, NotificationFailed{report, sub, msg}))
}
