# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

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
