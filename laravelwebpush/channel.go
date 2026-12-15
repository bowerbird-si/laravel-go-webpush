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
var Channel = notification.NewChannel[any, Route, ChannelMessage](ChannelName, routeFor, sendNotification)

func routeFor(notifiable any) Route {
	if n, ok := notifiable.(Notifiable); ok {
		return n.WebPushRoute()
	}
	return Route{}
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
