# ADR 0001: Go standard library cryptography for RFC 8291 and RFC 8292

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

`laravel-go-webpush` implements Web Push payload encryption (RFC 8291 `aes128gcm` and legacy `aesgcm`) and VAPID application server authentication (RFC 8292 ES256 JWT). Go 1.27 includes all required primitives in its standard library:

- `crypto/ecdh` (`ecdh.P256()`) for validated P-256 ECDH key agreement and point/scalar validation
- `crypto/hkdf` (`hkdf.Key` with `crypto/sha256`) for RFC 5869 HKDF-SHA-256 key and nonce derivation
- `crypto/aes` and `crypto/cipher` (`cipher.NewGCM`) for AEAD_AES_128_GCM
- `crypto/ecdsa`, `crypto/elliptic`, `crypto/sha256`, `crypto/x509`, and `encoding/pem` for P-256 VAPID key generation, PKCS#8/SEC1 PEM loading, and IEEE P1363 ES256 JWS signing/verification

## Decision

Implement the entire root `webpush` package — including RFC 8291 encryption, legacy `aesgcm` encryption, RFC 8292 VAPID JWT signing/verification, HTTP delivery, SSRF guards, and message builders — using **only the Go standard library**, with zero third-party dependencies.

## Consequences

- Zero supply-chain risk for cryptographic operations and zero transitive dependencies in the core `webpush` package (verified by `stdlib_test.go`).
- Full control over deterministic encryption, clock injection, strict key/curve validation, key-pair consistency checks, buffer zeroing, and secret redaction.
- Direct verification against published RFC 8291 Appendix A and RFC 8292 Section 4.1 test vectors as well as shared PHP parity fixtures from `minishlink/web-push` v11.0.1 and `laravel-notification-channels/webpush` 13.0.1.
