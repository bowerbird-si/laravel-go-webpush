package laravelwebpush

import (
	"context"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	"go.laravel.com/notification"
)

// ChannelName identifies laravel-notification-channels/webpush WebPushChannel.
const ChannelName = "webpush"

// Channel implements laravel-notification-channels/webpush WebPushChannel.
// Empty routes skip delivery. Delivery failures are handled through reports
// and events. Local setup, validation, or report-handler failures return errors.
var Channel = notification.NewChannel[any, queuedRoute, ChannelMessage](ChannelName, routeFor, sendQueuedNotification)

// ForNotification adapts a PHP WebPushChannel route for on-demand delivery through
// notification.Routes. The returned value contains private data when serialized for a queue.
func (r Route) ForNotification() queuedRoute { return queuedRoute{r} }

type queuedRoute struct{ Route }

// MarshalJSON serializes the private PHP WebPushChannel destinations for the Laravel queue.
func (r queuedRoute) MarshalJSON() ([]byte, error) { return r.MarshalQueueJSON() }

// UnmarshalJSON restores the PHP WebPushChannel destinations from a Laravel queue job.
func (r *queuedRoute) UnmarshalJSON(data []byte) error { return r.UnmarshalQueueJSON(data) }

func sendQueuedNotification(ctx context.Context, route queuedRoute, msg ChannelMessage) error {
	return sendNotification(ctx, route.Route, msg)
}

func routeFor(notifiable any) queuedRoute {
	if n, ok := notifiable.(Notifiable); ok {
		return n.WebPushRoute().ForNotification()
	}
	return queuedRoute{}
}

func sendNotification(ctx context.Context, route Route, msg ChannelMessage) error {
	if route.IsZero() {
		return nil
	}
	svc, ok := TryFrom(ctx)
	if !ok {
		return ErrNoApplicationContext
	}
	_, err := svc.Send(ctx, route, msg)
	return err
}

func channelSubscription(sub webpush.Subscription) webpush.Subscription {
	if sub.ContentEncoding == "" {
		sub.ContentEncoding = webpush.EncodingAES128GCM
	}
	return sub
}
