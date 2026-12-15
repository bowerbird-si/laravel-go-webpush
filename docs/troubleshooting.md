# Troubleshooting

Diagnose sentinel errors, blocked push endpoints, VAPID startup checks, expired subscriptions, and 32-bit build exclusions in `laravel-go-webpush`.

## Common errors and fixes

### `laravelwebpush.ErrNotConfigured` at startup or send time

- **Cause:** Neither `VAPID_PEM_FILE` nor both `VAPID_PUBLIC_KEY` and `VAPID_PRIVATE_KEY` are configured. In `APP_ENV=production`, `Package.Register` fails immediately; in non-production environments, registration succeeds and `Service.Client()` / `Service.Send()` returns `ErrNotConfigured`.
- **Fix:** Generate keys with `webpush:vapid`, set `VAPID_PUBLIC_KEY`, `VAPID_PRIVATE_KEY`, and `VAPID_SUBJECT` (or `VAPID_PEM_FILE`), and restart.

### `webpush.ErrInvalidSubject`

- **Cause:** `VAPID_SUBJECT` (or the `APP_URL` fallback when `VAPID_SUBJECT` is empty) is not a valid `mailto:` or `https:` URI, or contains whitespace or control characters. Local dev apps often set `APP_URL=http://localhost:8000`, which is rejected by RFC 8292 subject rules.
- **Fix:** Set `VAPID_SUBJECT` to your `https://` application origin (for example `VAPID_SUBJECT=https://app.example.com`) or a `mailto:` contact URI.

### `webpush.ErrKeyMismatch`, `ErrInvalidPublicKey`, or `ErrInvalidPrivateKey`

- **Cause:** `VAPID_PUBLIC_KEY` does not match the P-256 public key derived from `VAPID_PRIVATE_KEY`, one of the keys has the wrong decoded byte length (public key must be 65 bytes uncompressed `0x04 || X || Y`; private key must be 32 bytes), or a client `p256dh` key is not a valid uncompressed P-256 point.
- **Fix:** Regenerate a matching pair with `webpush:vapid` or `webpush.GenerateVAPIDKeys()`. When providing a PEM file, ensure it contains a single `PRIVATE KEY` (PKCS#8) or `EC PRIVATE KEY` (SEC1) P-256 block with no extra blocks or comments outside the PEM envelope.

### `webpush.ErrEndpointBlocked` or `webpush.ErrInvalidEndpoint`

- **Cause:** The subscription endpoint is not `https://`, exceeds 1,024 bytes, contains userinfo/fragments/whitespace/control characters, points to `localhost`, or resolves to a private, loopback, link-local, or reserved IP address.
- **Fix:** Use real browser-issued HTTPS push endpoints in production. For local unit tests against `httptest.NewTLSServer`, pass `webpush.WithLoopbackTesting(server.Client())` (which accepts only numeric `127.0.0.1` and `::1` endpoints and is rejected outside `APP_ENV=testing` by `laravelwebpush`).

### `webpush.ErrRedirectBlocked`

- **Cause:** The push endpoint returned a `3xx` redirect status. `Client` sets `http.ErrUseLastResponse` and never follows redirects so VAPID `Authorization` headers cannot leak to another origin.
- **Fix:** Treat the endpoint as invalid or stale; do not wrap `Client` to follow redirects.

### `webpush.ErrPayloadTooLarge`

- **Cause:** The JSON payload exceeds `webpush.MaxPayloadLength` (4,078 bytes) before encryption.
- **Fix:** Shorten notification text or move large data out of `Data(...)` and fetch it when the user opens the notification.

### `webpush.ErrTitleRequired` or `webpush.ErrNavigateRequired`

- **Cause:** `DeclarativeMessage` requires both a non-blank `Title` and a non-blank `Navigate` URL per the W3C Declarative Web Push specification. Both errors match `errors.Is(err, webpush.ErrMessageValidationFailed)`.
- **Fix:** Call `.Title(...)` and `.Navigate(...)` with non-whitespace values before `FromDeclarativeMessage` or `Payload()`.

### `laravelwebpush.ErrInvalidConfig` when using `Fake` or `WithLoopbackTesting`

- **Cause:** `laravelwebpush.Package.Register` blocks `laravelwebpush.NewFake(...)` and loopback test clients whenever `APP_ENV` is not `testing`.
- **Fix:** Set `APP_ENV=testing` in test suites and never wire `NewFake` or `WithLoopbackTesting` into staging or production builds.

### Subscriptions are not deleted on HTTP 404 or 410

- **Cause:** `DefaultReportHandler` only deletes expired subscriptions when a `SubscriptionDeleter` (`Config.Store` or a configured application database) is present, and `NotificationFailed` is always dispatched afterward.
- **Fix:** Configure your database connection (so `Package.Register` wires `SubscriptionStore` automatically) or set `cfg.Store` explicitly in `laravelwebpush.New(...)`.

## Frequently asked questions

**Why does `GOARCH=386` test only the root package?**
The root `webpush` package builds and passes cleanly on 32-bit `GOARCH=386`. The `laravelwebpush` adapter imports `go.laravel.com` v0.3.0, whose `pagination` package overflows 32-bit `int`.

**Why does an empty `webpush.Message` serialize as `[]` instead of `{}`?**
`laravel-notification-channels/webpush` calls `json_encode($message->toArray())`, and PHP encodes an empty associative array as `[]`. `webpush.Message.Payload()` matches PHP byte-for-byte.
