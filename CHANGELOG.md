# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.4.0] - 2026-12-28

Requires `go.laravel.com` v0.7.0 (was v0.5.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.7.0 (was v0.5.0).

### Migration from 0.3

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-webpush v0.3.0
    go.laravel.com v0.5.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.7.0 github.com/bowerbird-si/laravel-go-webpush@v0.4.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-webpush v0.4.0
    go.laravel.com v0.7.0
)
```

No package API changes are needed.

## [0.3.0] - 2026-12-22

Requires `go.laravel.com` v0.5.0 (was v0.4.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.5.0 (was v0.4.0).
- Updated `notification.Notification` examples and tests for Laravel for Go v0.5.0's `Messages(ctx context.Context, notifiable)` signature.
- Upgraded package kit scaffolding to `kit-v0.3.31`.

### Migration from 0.2

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-webpush v0.2.0
    go.laravel.com v0.4.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.5.0 github.com/bowerbird-si/laravel-go-webpush@v0.3.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-webpush v0.3.0
    go.laravel.com v0.5.0
)
```

Update your `notification.Notification` implementations to accept `context.Context` as the first parameter:

```go
// Before (go.laravel.com v0.4.0)
func (n MyNotification) Messages(notifiable any) (notification.Messages, error)

// After (go.laravel.com v0.5.0)
func (n MyNotification) Messages(ctx context.Context, notifiable any) (notification.Messages, error)
```

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-webpush v0.1.0
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-webpush@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-webpush v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

## [0.1.0] - 2026-12-15

### Added

- Standard-library Web Push client for RFC 8030 delivery, RFC 8291 payload encryption, RFC 8292 VAPID, and legacy `aesgcm`.
- Laravel for Go channel, polymorphic subscription stores and migration, VAPID provisioning command, delivery events, and test fake.
- PHP conformance coverage using shared fixtures, with documented differences for queue isolation, reports, and storage.
- Security checks for endpoints and DNS, redirect blocking, bounded responses, credential-safe diagnostics, and browser key validation.
- Store-backed route verification before delivery and conditional expiry cleanup that preserves subscriptions transferred or refreshed in flight.
