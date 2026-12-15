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

1. **Runtime extension checks (`utils.requirements`):** `Utils::checkRequirement*()` checks PHP extensions (`curl`, `mbstring`, `openssl`, `gmp`/`bcmath`). Go compiles cryptography and HTTP directly from the standard library, so no runtime extension probe is needed.
2. **Publishing stub files (`provider.publish_assets`):** PHP publishes `config/webpush.php` and `.stub` migration files with `vendor:publish`. Laravel for Go configures packages through environment variables and `laravelwebpush.New(...)` callbacks, and registers `laravelwebpush.Migration(cfg.TableName)` directly in `Package.Register`.

### Security hardening behaviour

- **HTTPS-only endpoints with SSRF guards:** `Client` requires `https://` endpoints (max 1,024 bytes), rejects userinfo/fragments/control characters and private or loopback IPs, and pins the resolved public IP at dial time. Local tests opt in explicitly with `webpush.WithLoopbackTesting`.
- **Redirects blocked and 2xx-only success:** HTTP redirects are never followed (`http.ErrUseLastResponse`). Any `3xx` response fails with `webpush.ErrRedirectBlocked` and `report.IsSuccess() == false`, preventing VAPID JWTs from being forwarded to another origin.
- **Strict VAPID validation:** `VAPIDSubject` must be a `mailto:` or `https:` URI (RFC 8292), `PublicKey` must match the P-256 key derived from `PrivateKey` (`webpush.ErrKeyMismatch`), and PEM inputs must contain a single block with no trailing data.
- **Non-negative `aesgcm` padding clamp:** When `maxLengthToPad` is smaller than `len(payload)` under `aesgcm`, `PadPayload` clamps padding to `0` bytes rather than writing a wrapped 16-bit prefix.
- **Redacted diagnostics:** `String`, `GoString`, `Format`, `LogValue`, and diagnostic `MarshalJSON` methods omit private keys, JWTs, `p256dh` keys, `auth` secrets, and endpoint paths.
- **Production fail-closed startup:** When `APP_ENV=production`, `laravelwebpush.Package.Register` fails if VAPID credentials are missing or a test fake / loopback client is installed.
