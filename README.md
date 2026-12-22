# laravel-go-webpush

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-webpush/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-webpush/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-webpush) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://oss.bowerbird.si/go-webpush/) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%2077%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE) [![Discord](https://img.shields.io/badge/community-Discord-5865F2?style=flat&logo=discord)](https://bowerbird.si/community)
<!-- /kit:badges -->

Go port of [`laravel-notification-channels/webpush`](https://github.com/laravel-notification-channels/webpush) and [`minishlink/web-push`](https://github.com/web-push-libs/web-push-php): Web Push notifications (RFC 8030, RFC 8291, RFC 8292) for Go and Laravel for Go.

It aims to produce the same output as the PHP package on Laravel for Go, and is tested against fixtures
that PHP itself generates.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-webpush
```

```go
package webpush_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"github.com/bowerbird-si/laravel-go-webpush"
)

// Example generates a signing identity and encrypts a message for a synthetic browser.
func Example() {
	keys, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		panic(err)
	}
	// In an application, store the signing private key securely and publish the public key.
	fmt.Println("VAPID public key ready:", keys.PublicKey != "")

	browser, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	sub, err := webpush.NewSubscription("https://app.example.com/subscription",
		base64.RawURLEncoding.EncodeToString(browser.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(auth), webpush.EncodingAES128GCM)
	if err != nil {
		panic(err)
	}
	message := webpush.NewMessage().Title("Update").Body("Your report is ready")
	payload, err := message.Payload()
	if err != nil {
		panic(err)
	}
	padded, err := webpush.PadPayload(payload, 0, sub.ContentEncoding)
	if err != nil {
		panic(err)
	}
	sealed, err := webpush.Encrypt(padded, sub.PublicKey, sub.AuthToken, sub.ContentEncoding)
	if err != nil {
		panic(err)
	}
	fmt.Println("Encrypted body ready:", len(sealed.Body) > len(payload))
	// Output:
	// VAPID public key ready: true
	// Encrypted body ready: true
}
```

CI runs this example from [example_test.go](example_test.go).

## PHP parity

<!-- kit:parity -->
Follows [laravel-notification-channels/webpush](https://github.com/laravel-notification-channels/webpush) 13.0.1 (commit `53d950ca03b1`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 33 | 31 | 2 | 0 | 77 | 2026-12-15 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-webpush/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- `utils.requirements` uses Go's standard library for cryptography and HTTP. PHP runtime extension checks are unnecessary.
- `provider.publish_assets` registers configuration and migrations directly in `Package.Register` in place of `vendor:publish`.
- `SendOne` keeps existing pending notifications queued (use `Flush` separately), and a non-nil payload without valid browser keys fails closed (pass `nil` for an empty push).
- `MessageSentReport` exposes delivery status and a bounded `ResponseBody` without raw PSR-7 getters, and diagnostic JSON redacts endpoint paths and request payloads.
- Go uses typed constructor/send options and typed `SubscriptionStore` records instead of PHP helper wrappers, Eloquent models, and Guzzle `client_options`. Empty per-message `Urgency`, `Topic`, and `ContentType` inherit client defaults. Go registers a fresh 1,024-character migration; set `RegisterMigrations = false` when reusing an existing PHP table.
- Store-backed routes built with `FromRecords` re-verify owner and revision before delivery and perform atomic compare-and-delete on HTTP 404 or 410. Ad-hoc routes require opt-in for endpoint-only cleanup.

Go also validates HTTPS endpoints, VAPID credentials, and legacy padding, and blocks redirects.

See [Migrating from PHP](docs/migrating-from-php.md) and [Security](docs/security.md) for details.

## Installation and configuration

See the [guide](https://github.com/bowerbird-si/laravel-go-webpush/blob/main/docs/index.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-webpush` | `go.laravel.com` v0.5.0 | v0.5.0 | v0.5.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
50 tests · 77 PHP fixtures · 7 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-webpush`](https://github.com/bowerbird-si/laravel-rust-webpush): the Rust version of this package.
- [`laravel-go-fcm`](https://github.com/bowerbird-si/laravel-go-fcm): firebase Cloud Messaging push notifications for Go and Laravel for Go.
- [`laravel-go-apn`](https://github.com/bowerbird-si/laravel-go-apn): apple Push Notification service HTTP/2 client and channel for Laravel for Go.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Based on [laravel-notification-channels/webpush](https://github.com/laravel-notification-channels/webpush) and [minishlink/web-push](https://github.com/web-push-libs/web-push-php). Their licence notices are in [NOTICE](NOTICE).

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
