# Migrating from PHP

Map every class, method, configuration key, command, and event from `laravel-notification-channels/webpush` 13.0.1 and `minishlink/web-push` v11.0.1 to `laravel-go-webpush`, and review deliberate differences.

## Side-by-side example

### PHP (`laravel-notification-channels/webpush`)

```php
use NotificationChannels\WebPush\WebPushChannel;
use NotificationChannels\WebPush\WebPushMessage;

class OrderReady extends Notification
{
    public function via($notifiable): array
    {
        return [WebPushChannel::class];
    }

    public function toWebPush($notifiable, $notification): WebPushMessage
    {
        return (new WebPushMessage)
            ->title('Order ready')
            ->body('Order #42 is ready')
            ->action('View', 'view_order')
            ->options(['TTL' => 300, 'urgency' => 'high']);
    }
}
```

### Go (`laravel-go-webpush`)

```go
type OrderReady struct{}

func (OrderReady) Messages(any) (notification.Messages, error) {
	ttl := 300
	msg, err := laravelwebpush.FromMessage(
		webpush.NewMessage().
			Title("Order ready").
			Body("Order #42 is ready").
			Action("View", "view_order").
			WithOptions(webpush.SendOptions{
				TTL:     &ttl,
				Urgency: webpush.UrgencyHigh,
			}),
	)
	if err != nil {
		return notification.Messages{}, err
	}
	return notification.Messages{
		Channels: []any{msg},
	}, nil
}
```

## API mapping

### Core protocol (`minishlink/web-push` -> `webpush`)

| PHP | Go |
| --- | --- |
| `ContentEncoding::aes128gcm` / `aesgcm` | `webpush.EncodingAES128GCM` / `webpush.EncodingAESGCM` |
| `Subscription::create($array)` | `webpush.SubscriptionFromMap(m)` / `webpush.SubscriptionFromJSON(data)` |
| `new Subscription($endpoint, $key, $token, $encoding)` | `webpush.NewSubscription(endpoint, key, token, encoding)` |
| `Encryption::MAX_PAYLOAD_LENGTH` (4078) | `webpush.MaxPayloadLength` |
| `Encryption::MAX_COMPATIBILITY_PAYLOAD_LENGTH` (2820) | `webpush.MaxCompatibilityPayloadLength` |
| `Encryption::padPayload(...)` | `webpush.PadPayload(payload, maxLengthToPad, encoding)` |
| `Encryption::encrypt(...)` | `webpush.Encrypt(paddedPayload, userPub, userAuth, encoding)` |
| `Encryption::deterministicEncrypt(...)` | `webpush.DeterministicEncrypt(...)` |
| `Encryption::getContentCodingHeader(...)` | `webpush.ContentCodingHeader(salt, localPub, encoding)` |
| `Utils::serializePublicKey` / `unserializePublicKey` | `webpush.SerializePublicKey` / `webpush.UnserializePublicKey` |
| `VAPID::createVapidKeys()` | `webpush.GenerateVAPIDKeys()` |
| `VAPID::validate($vapid)` | `webpush.ValidateVAPID(cfg)` |
| `VAPID::getVapidHeaders(...)` | `webpush.VAPIDHeaders(...)` / `webpush.VAPIDHeadersAt(...)` |
| `new WebPush($auth, $defaultOptions)` | `webpush.NewClient(opts...)` |
| `$webPush->queueNotification(...)` | `client.QueueNotification(...)` / `client.QueueMessage(...)` |
| `$webPush->sendOneNotification(...)` | `client.SendOne(...)` / `client.SendMessage(...)` |
| `$webPush->flush($batchSize)` | `client.Flush(ctx, batchSize)` |
| `$webPush->flushPooled($cb, $batchSize)` | `client.FlushPooled(ctx, batchSize, concurrency, fn)` |
| `$webPush->countPendingNotifications()` | `client.CountPending()` |
| `MessageSentReport::isSuccess()` | `report.IsSuccess()` |
| `MessageSentReport::isSubscriptionExpired()` | `report.IsSubscriptionExpired()` |

### Laravel channel (`laravel-notification-channels/webpush` -> `laravelwebpush`)

| PHP | Go |
| --- | --- |
| `WebPushMessage` | `webpush.Message` + `laravelwebpush.FromMessage` |
| `DeclarativeWebPushMessage` | `webpush.DeclarativeMessage` + `laravelwebpush.FromDeclarativeMessage` |
| `MessageValidationFailed` | `webpush.ErrMessageValidationFailed` (`ErrTitleRequired`, `ErrNavigateRequired`) |
| `WebPushChannel::class` | `laravelwebpush.Channel` (`laravelwebpush.ChannelName = "webpush"`) |
| `HasPushSubscriptions::routeNotificationForWebPush()` | `laravelwebpush.Notifiable` (`WebPushRoute() Route`) |
| `HasPushSubscriptions::updatePushSubscription(...)` | `SubscriptionStore.UpdateSubscription(ctx, type, id, sub)` |
| `HasPushSubscriptions::ownsPushSubscription(...)` | `SubscriptionStore.OwnsSubscription(type, id, record)` |
| `HasPushSubscriptions::deletePushSubscription(...)` | `SubscriptionStore.DeleteSubscription(ctx, type, id, endpoint)` |
| `PushSubscription::findByEndpoint(...)` | `SubscriptionStore.FindByEndpoint(ctx, endpoint)` |
| `ReportHandler` / `ReportHandlerInterface` | `laravelwebpush.DefaultReportHandler` / `laravelwebpush.ReportHandler` |
| `Events\NotificationSent` / `Events\NotificationFailed` | `laravelwebpush.NotificationSent` / `laravelwebpush.NotificationFailed` |
| `php artisan webpush:vapid --show --force` | `webpush:vapid -show -force -env .env` |
| `WebPushServiceProvider` | `laravelwebpush.New(...)` in `laravel.Options.Packages` |

## Deliberate differences from PHP

### Recorded parity divergences

- `utils.requirements` uses the Go standard library for cryptography and HTTP. There are no PHP extensions to install or probe.
- `provider.publish_assets` registers configurations and migrations through `laravelwebpush.New` and `Package.Register`. Configure the app with environment variables or a Go callback.
- `delivery.send_one_queue_isolation` sends only the notification passed to `SendOne`. PHP's `sendOneNotification()` queues and flushes. Call `Flush` separately to send pending Go notifications.
- `delivery.payload_without_keys` returns `ErrInvalidPublicKey` or `ErrInvalidAuthToken` for a payload without usable browser keys. PHP sends an empty push in this case. Pass a nil payload to request an empty push in Go.
- `report.raw_psr7_and_json` uses `IsSuccess()` and `IsSubscriptionExpired()`, a status code, and a bounded `ResponseBody`. PHP's `getRequest()` and `getResponse()` return PSR-7 messages and `getRequestPayload()` exposes the request payload. Go provides no raw PSR-7 getters or payload getter. Its diagnostic JSON retains the `success`, `expired`, `reason`, `endpoint`, and `payload` keys, with only the origin in `endpoint` and an empty `payload`.
- `utils.php_helpers` uses `len` on bytes in place of `Utils::safeStrlen()` and `ecdh.P256().NewPublicKey` with an uncompressed point in place of `serializePublicKeyFromJWK()`. Use `SendOptions` and `VAPIDConfig` in place of the PHP `Notification` wrapper. Configure defaults, padding, and VAPID header reuse when constructing a client. Empty per-message `Urgency` and `Topic` inherit client defaults. To omit these headers, configure the client with empty defaults.
- `storage.eloquent_model_and_upgrade_migration` uses typed `PushSubscription` records in place of the configurable Eloquent `model` class. Resolve the polymorphic owner in app code using `SubscribableType` and `SubscribableID` in place of calling `subscribable()`. Use typed `Config`, `Client`, or `Sender` options in place of the Guzzle `client_options` array. Go registers a fresh 1,024-character migration. Reuse an existing table by following the steps below.
- `channel.stale_routes_and_expiry` checks that a stored record still belongs to the same owner and has the same revision before delivery. Build routes with `FromRecords` to get this check and atomic expiry cleanup. Ad-hoc routes skip expiry deletion by default. Set `DefaultReportHandler.AllowUnboundEndpointDelete` explicitly or supply a custom report handler when your application owns that policy.

### Reusing an existing PHP subscription table

Set `RegisterMigrations = false` and point `WEBPUSH_DB_TABLE` and `WEBPUSH_DB_CONNECTION` at the existing table. Keep the unique index on `endpoint`. If the column still has the legacy 500-character limit, apply a schema migration first. For example, on MySQL or MariaDB:

```sql
ALTER TABLE push_subscriptions
  MODIFY endpoint VARCHAR(1024) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  MODIFY subscribable_type VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL;
```

For a string `subscribable_id` on MySQL or MariaDB, use `utf8mb4_bin` while keeping the existing length and constraints. For PostgreSQL use `ALTER TABLE push_subscriptions ALTER COLUMN endpoint TYPE VARCHAR(1024)`. SQLite ignores lengths declared on `VARCHAR`. If the table has a separate length check, update it as part of rebuilding the table. Preserve the owner index and use the same owner type and ID strings that the PHP application stored.

### Security hardening behaviour

- **HTTPS-only endpoints with SSRF guards:** `Client` requires `https://` endpoints (max 1,024 bytes), rejects userinfo/fragments/control characters and private or loopback IPs, and pins the resolved public IP at dial time. Local tests opt in explicitly with `webpush.WithLoopbackTesting`.
- **Redirects blocked and 2xx-only success:** HTTP redirects are never followed (`http.ErrUseLastResponse`). Any `3xx` response fails with `webpush.ErrRedirectBlocked` and `report.IsSuccess() == false`, preventing VAPID JWTs from being forwarded to another origin.
- **Strict VAPID validation:** `VAPIDSubject` must be a `mailto:` or `https:` URI (RFC 8292), `PublicKey` must match the P-256 key derived from `PrivateKey` (`webpush.ErrKeyMismatch`), and PEM inputs must contain a single block with no trailing data.
- **Non-negative `aesgcm` padding clamp:** When `maxLengthToPad` is smaller than `len(payload)` under `aesgcm`, `PadPayload` clamps padding to `0` bytes rather than writing a wrapped 16-bit prefix.
- **Redacted diagnostics:** `String`, `GoString`, `Format`, `LogValue`, and diagnostic `MarshalJSON` methods omit private keys, JWTs, `p256dh` keys, `auth` secrets, and endpoint paths.
- **Production fail-closed startup:** When `APP_ENV=production`, `laravelwebpush.Package.Register` fails if VAPID credentials are missing or a test fake / loopback client is installed.
