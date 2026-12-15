# Security

Review the trust boundaries, SSRF and redirect controls, cryptographic primitives, and secret-redaction guarantees enforced by `laravel-go-webpush`, along with the duties that remain with your application.

Report security vulnerabilities privately through GitHub private vulnerability reporting as described in [SECURITY.md](../SECURITY.md). The full maintainer threat model is in [design/threat-model.md](../design/threat-model.md).

## Cryptographic primitives

The root `webpush` package implements RFC 8291 (`aes128gcm`), legacy `aesgcm`, and RFC 8292 VAPID ES256 signing exclusively on the Go standard library (`crypto/ecdh`, `crypto/aes`, `crypto/cipher`, `crypto/hkdf`, `crypto/ecdsa`, `crypto/sha256`, `crypto/rand`, `crypto/x509`, `encoding/pem`) with zero external cryptographic dependencies:

- **Per-message randomness:** `Encrypt` generates a fresh P-256 ephemeral ECDH key pair and 16-byte random salt from `crypto/rand` on every call.
- **Key validation:** Client `p256dh` public keys are validated through `ecdh.P256().NewPublicKey` (uncompressed 65-byte SEC1 points on P-256). Auth secrets must decode to 16 bytes. VAPID private scalars must be 32-byte valid P-256 scalars, and supplied VAPID public keys are checked in constant time against the derived public key (`ErrKeyMismatch`).
- **PEM loading:** `ValidateVAPID` accepts a single PKCS#8 (`PRIVATE KEY`) or SEC1 (`EC PRIVATE KEY`) P-256 PEM block with no extra blocks, headers, or trailing non-whitespace bytes, and clears raw key buffers with `clear()` after parsing.
- **VAPID JWT expiry:** Claims default to `now + 12h`, are clamped to at most `now + 12h` (within RFC 8292's 24-hour maximum), and reject expired timestamps (`exp <= now`). Signatures use fixed 64-byte IEEE P1363 `(R || S)` encoding.

## Endpoint SSRF and transport hardening

Browser clients supply push subscription endpoints, so every endpoint is untrusted input:

- **URL validation (`ValidateEndpoint`):** Requires `https://`, caps length at 1,024 bytes, and rejects userinfo, fragments, backslashes, spaces, control characters, IPv6 zone IDs, `localhost`/`*.localhost`, and non-public IP literals.
- **DNS-pinning dialer:** The default `http.Transport` resolves DNS at dial time, rejects loopback, private (RFC 1918 / RFC 4193), link-local unicast and multicast (including cloud metadata `169.254.169.254`), CGNAT (`100.64.0.0/10`), unspecified, multicast, documentation, benchmark, NAT64, and broadcast addresses (after unmapping IPv4-in-IPv6), and dials the validated IP literal directly so DNS rebinding cannot bypass the check.
- **No proxies by default:** The SSRF-hardened transport does not honor ambient `HTTP_PROXY`/`HTTPS_PROXY` variables, preventing proxy bypass of dial-time IP checks.
- **Redirects disabled:** `CheckRedirect` returns `http.ErrUseLastResponse`. Any `3xx` response fails with `ErrRedirectBlocked` so VAPID `Authorization` headers are never sent to another host.
- **Bounded responses and TLS floor:** Minimum TLS 1.2 is enforced, response bodies are bounded by `io.LimitReader(resp.Body, maxResponseBytes+1)` (default 64 KiB), and explicit connect, TLS handshake, response header, and total timeouts apply.

## Secret redaction

`VAPIDKeyPair`, `VAPIDConfig`, `ValidatedVAPID`, `Client`, `Subscription`, `MessageSentReport`, `laravelwebpush.Config`, `laravelwebpush.Service`, `laravelwebpush.Route`, `laravelwebpush.PushSubscription`, `NotificationSent`, and `NotificationFailed` implement `String`, `GoString`, `Format`, and `LogValue` without exposing private keys, JWTs, `p256dh` keys, `auth` secrets, PEM file paths, or endpoint paths/queries.

## Application responsibilities

The package enforces protocol and transport boundaries, while your application remains responsible for:

1. **Protecting VAPID private keys:** Store `VAPID_PRIVATE_KEY` or `VAPID_PEM_FILE` in a secret manager or mode-`0600` file, never commit `.env`, and rotate keys if exposed.
2. **Authenticating subscription writes:** Require an authenticated user session before calling `UpdateSubscription` or `DeleteSubscription`, and validate endpoints with `webpush.ValidateEndpoint` before storing them.
3. **Securing queued jobs:** `laravelwebpush.Route.MarshalJSON` preserves subscription credentials so Laravel queues can deliver notifications asynchronously. Protect queue storage and never log raw serialized job payloads.
4. **Keeping push payloads non-sensitive:** Avoid placing passwords, reset tokens, or private personal data in notification payloads; browsers display them on lock screens.
5. **Rate limiting:** Enforce per-user subscription caps and notification rate limits in your application.
