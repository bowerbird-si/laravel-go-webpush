# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.1.0] - 2026-12-15

### Added

- Standard-library Web Push client for RFC 8030 delivery, RFC 8291 payload encryption, RFC 8292 VAPID, and legacy `aesgcm`.
- Laravel for Go channel, polymorphic subscription stores and migration, VAPID provisioning command, delivery events, and test fake.
- PHP conformance coverage using shared fixtures, with documented differences for queue isolation, reports, and storage.
- Security checks for endpoints and DNS, redirect blocking, bounded responses, credential-safe diagnostics, and browser key validation.
- Store-backed route verification before delivery and conditional expiry cleanup that preserves subscriptions transferred or refreshed in flight.
