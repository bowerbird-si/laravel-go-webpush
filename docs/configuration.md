# Configuration

Configure VAPID credentials, subscription storage, automatic padding, HTTP timeouts, and custom report handlers through environment variables or `laravelwebpush.New` callbacks.

## Environment variables

`laravelwebpush.New()` reads these environment variables during `Package.Register`, before running any code callbacks passed to `New(...)`:

| Variable | Config field | Default | Notes |
| --- | --- | --- | --- |
| `VAPID_SUBJECT` | `VAPIDSubject` | `APP_URL` | Must be a `mailto:` or `https:` URI (RFC 8292). Falls back to `app.Config().App.URL` when unset. |
| `VAPID_PUBLIC_KEY` | `VAPIDPublicKey` | `""` | Base64URL or standard Base64 encoded 65-byte uncompressed P-256 public key. |
| `VAPID_PRIVATE_KEY` | `VAPIDPrivateKey` | `""` | Base64URL or standard Base64 encoded 32-byte P-256 private scalar. |
| `VAPID_PEM_FILE` | `VAPIDPEMFile` | `""` | Path to a single-block PKCS#8 (`PRIVATE KEY`) or SEC1 (`EC PRIVATE KEY`) P-256 PEM file. Takes precedence over raw keys. |
| `WEBPUSH_DB_TABLE` | `TableName` | `"push_subscriptions"` | Must match `[A-Za-z_][A-Za-z0-9_]{0,63}`; invalid names fail with `laravelwebpush.ErrInvalidTableName`. |
| `WEBPUSH_DB_CONNECTION` | `DatabaseConnection` | app default | Named connection from `app.Config().Database.Connections`. Unknown names fail with `laravelwebpush.ErrInvalidConfig`. |
| `WEBPUSH_AUTOMATIC_PADDING` | `AutomaticPadding` | `true` (`2820`) | Accepts `true` (`2820`), `false` (`0`), or an integer `0..4078`. |
| `WEBPUSH_TIMEOUT` | `Timeout` | `30s` | Total HTTP request timeout (duration string like `15s` or positive whole seconds like `30`). |
| `WEBPUSH_CONNECT_TIMEOUT` | `ConnectTimeout` | `10s` | TCP/TLS connection timeout (duration string or positive whole seconds). |
| `WEBPUSH_MAX_RESPONSE_BYTES` | `MaxResponseBytes` | `65536` | Maximum bytes retained from a push service HTTP response body. |

## Code configuration callbacks

Override any field in code with functional callbacks passed to `laravelwebpush.New`:

```go
pkg := laravelwebpush.New(func(cfg *laravelwebpush.Config) {
	cfg.AutomaticPadding = 0
	cfg.ReuseVAPIDHeaders = true
	cfg.Timeout = 15 * time.Second
	cfg.RegisterMigrations = true
})
```

Additional code-only fields on `laravelwebpush.Config`:

| Field | Default | Purpose |
| --- | --- | --- |
| `ReuseVAPIDHeaders` | `true` | Caches signed VAPID headers per `(origin, encoding, identity)` within a single `Flush` batch. Matches `WebPushServiceProvider`. |
| `Client` | `nil` | Supplies a pre-built `*webpush.Client`. Loopback test clients are rejected outside `APP_ENV=testing`. |
| `Sender` | `nil` | Overrides delivery transport (for example `laravelwebpush.NewFake()`). Test fakes are rejected outside `APP_ENV=testing`. |
| `ReportHandler` | `DefaultReportHandler` | Custom handler invoked for each `webpush.MessageSentReport`. |
| `Store` | configured `SubscriptionStore` when DB is set | Store used to verify queued records and to prune an expired record on HTTP 404 or 410. Custom stores opt in through `SubscriptionVerifier` and `ConditionalSubscriptionDeleter`. |
| `RegisterMigrations` | `true` | Registers `laravelwebpush.Migration(cfg.TableName)` with Laravel's migrator. Set `false` if you manage the table yourself. |

## Production startup checks

When `APP_ENV=production`:

- Missing VAPID credentials fail `Package.Register` with `laravelwebpush.ErrNotConfigured`.
- A mismatched public/private key pair fails with `webpush.ErrKeyMismatch` (wrapped by `ErrInvalidConfig`).
- Installing a `Fake` sender or a `WithLoopbackTesting` client fails with `laravelwebpush.ErrInvalidConfig`.

In every environment, supplying only one of `VAPID_PUBLIC_KEY` or `VAPID_PRIVATE_KEY` without `VAPID_PEM_FILE` fails with `laravelwebpush.ErrInvalidConfig`.

In non-production environments without VAPID credentials, `Package.Register` succeeds so local apps and tests that do not send pushes can boot; calling `Service.Client()` or `Service.Send(...)` returns `laravelwebpush.ErrNotConfigured`.

## Expired subscription cleanup

Routes built with `FromRecords` are checked against the configured store before delivery. The default report handler prunes a 404 or 410 only when the stored record still matches the subscription that was sent. The database and memory stores support both operations.

`OneSubscription` and `Subscriptions` create ad-hoc routes. They skip automatic expiry cleanup by default. To opt in to endpoint-only deletion, configure `DefaultReportHandler{Store: store, AllowUnboundEndpointDelete: true}` or supply a custom `ReportHandler`.

## Core client options

When using the framework-free `webpush` package directly, configure `webpush.NewClient` with functional options:

| Option | Default | Effect |
| --- | --- | --- |
| `WithVAPID(cfg)` | none | Sets default VAPID identity (`Subject`, `PublicKey`/`PrivateKey`, or `PEM`/`PEMFile`). |
| `WithDefaultOptions(opts)` | TTL `2419200`, `application/octet-stream`, batch `1000`, concurrency `100` | Sets default `TTL`, `Urgency`, `Topic`, `ContentType`, `BatchSize`, and `RequestConcurrency`. |
| `WithAutomaticPadding(n)` | `2820` (`MaxCompatibilityPayloadLength`) | Pads payloads up to `n` bytes (`0..4078`). |
| `WithAutomaticPaddingDisabled()` | — | Disables automatic padding (`0`). |
| `WithReuseVAPIDHeaders(bool)` | `false` | Reuses signed VAPID headers across notifications in the same `Flush` / `FlushPooled` call. |
| `WithTimeout(d)` | `30s` | Total HTTP request timeout. |
| `WithConnectTimeout(d)` | `10s` | Dial and TLS handshake timeout. |
| `WithMaxResponseBytes(n)` | `65536` | Caps response bytes read per request; larger responses fail with `webpush.ErrResponseTooLarge`. |
| `WithClock(fn)` | `time.Now` | Injects a clock for VAPID JWT `exp` claims and cache checks. |
| `WithLoopbackTesting(httpClient)` | disabled | Testing-only option accepting numeric `127.0.0.1` and `::1` endpoints. Never use in production. |

## Automatic padding guidance

`minishlink/web-push` and `laravel-notification-channels/webpush` default to `2820` bytes (`MaxCompatibilityPayloadLength`) to reduce payload-size traffic analysis while fitting browser and push service limits. Set `WEBPUSH_AUTOMATIC_PADDING=false` (or `WithAutomaticPaddingDisabled()`) when you want minimal wire frames or need compatibility with push services that reject large padded bodies.
