package laravelwebpush

import "errors"

var (
	// ErrNotConfigured reports missing credentials for laravel-notification-channels/webpush WebPushServiceProvider.
	ErrNotConfigured = errors.New("laravelwebpush: VAPID credentials are not configured")
	// ErrNoApplicationContext reports a missing application service for laravel-notification-channels/webpush WebPushChannel.
	ErrNoApplicationContext = errors.New("laravelwebpush: delivery requires a Laravel application with Web Push installed")
	// ErrInvalidConfig reports invalid settings for laravel-notification-channels/webpush WebPushServiceProvider.
	ErrInvalidConfig = errors.New("laravelwebpush: invalid configuration")
	// ErrInvalidTableName reports an invalid identifier for laravel-notification-channels/webpush PushSubscription.
	ErrInvalidTableName = errors.New("laravelwebpush: invalid subscription table name")
	// ErrSubscriptionNotFound reports a missing row for laravel-notification-channels/webpush PushSubscription::findByEndpoint.
	ErrSubscriptionNotFound = errors.New("laravelwebpush: subscription not found")
)
