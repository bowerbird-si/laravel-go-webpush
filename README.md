# laravel-go-webpush

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-webpush/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-webpush/actions/workflows/ci.yml) [![status: pre-release](https://img.shields.io/badge/status-pre--release-orange?style=flat)](#status-and-licence) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://github.com/bowerbird-si/laravel-go-webpush/blob/main/docs/index.md) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%2077%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE)
<!-- /kit:badges -->

Go port of [`laravel-notification-channels/webpush`](https://github.com/laravel-notification-channels/webpush) and [`minishlink/web-push`](https://github.com/web-push-libs/web-push-php): Web Push notifications (RFC 8030, RFC 8291, RFC 8292) for Go and Laravel for Go.

It aims to produce the same output as the PHP package on Laravel for Go, and is tested against fixtures
that PHP itself generates.

**Status:** in development, not released yet.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-webpush
```

```go
package webpush_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-webpush"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	fmt.Println(webpush.Version != "")
	// Output: true
}
```

The same code is in [`example_test.go`](example_test.go); CI compiles it, and runs it when it has an `// Output:` line.

## PHP parity

<!-- kit:parity -->
Follows [laravel-notification-channels/webpush](https://github.com/laravel-notification-channels/webpush) 13.0.1 (commit `53d950ca03b1`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 33 | 31 | 2 | 0 | 77 | 2026-12-15 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-webpush/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- **Runtime extension checks (`utils.requirements`):** Go compiles cryptography and HTTP directly from the standard library (`crypto/ecdh`, `crypto/aes`, `crypto/cipher`, `crypto/hkdf`, `crypto/ecdsa`, `net/http`), so PHP extension probes (`curl`, `mbstring`, `openssl`, `gmp`/`bcmath`) do not apply.
- **Asset publishing (`provider.publish_assets`):** Laravel for Go registers configuration and `laravelwebpush.Migration` directly in `Package.Register` rather than publishing PHP stub files via `vendor:publish`.
- **HTTPS-only endpoints and SSRF guards:** `Client` requires `https://` endpoints (up to 1,024 bytes), rejects private/loopback/metadata IPs with a DNS-pinning dialer, blocks HTTP redirects (`ErrRedirectBlocked`, 2xx-only success), enforces `mailto:`/`https:` VAPID subjects and public/private key agreement, clamps `aesgcm` padding to non-negative lengths, and redacts credentials in logs and errors.

See [Migrating from PHP](docs/migrating-from-php.md) and [Security](docs/security.md) for details.

## Installation and configuration

See the [guide](https://github.com/bowerbird-si/laravel-go-webpush/blob/main/docs/index.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-webpush` | `go.laravel.com` v0.3.0 | v0.3.0 | v0.3.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
37 tests · 77 PHP fixtures · 5 fuzz targets (counted by `kit readme`)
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
