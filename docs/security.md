# Security

Review the trust boundaries, SSRF and redirect controls, cryptographic primitives, and secret-redaction guarantees enforced by `laravel-go-webpush`, along with the duties that remain with your application.

Report security vulnerabilities privately through GitHub private vulnerability reporting as described in [SECURITY.md](../SECURITY.md). The full maintainer threat model is in [design/threat-model.md](../design/threat-model.md).

## Cryptographic primitives

The root `webpush` package implements RFC 8291 (`aes128gcm`), legacy `aesgcm`, and RFC 8292 VAPID ES256 signing exclusively on the Go standard library (`crypto/ecdh`, `crypto/aes`, `crypto/cipher`, `crypto/hkdf`, `crypto/ecdsa`, `crypto/sha256`, `crypto/rand`, `crypto/x509`, `encoding/pem`) with zero external cryptographic dependencies:

- **Per-message randomness:** `Encrypt` generates a fresh P-256 ephemeral ECDH key pair and 16-byte random salt from `crypto/rand` on every call.
- **Key validation:** Client `p256dh` public keys are validated through `ecdh.P256().NewPublicKey` (uncompressed 65-byte SEC1 points on P-256). Auth secrets must decode to 16 bytes. VAPID private scalars must be 32-byte valid P-256 scalars, and supplied VAPID public keys are checked in constant time against the derived public key (`ErrKeyMismatch`).
- **PEM loading:** `ValidateVAPID` accepts a single PKCS#8 (`PRIVATE KEY`) or SEC1 (`EC PRIVATE KEY`) P-256 PEM block with no extra blocks, headers, or trailing non-whitespace bytes, or trailing DER bytes inside the block, and clears raw key buffers with `clear()` after parsing.
- **VAPID JWT expiry:** Claims default to `now + 12h`, are clamped to at most `now + 12h` (within RFC 8292's 24-hour maximum), and reject expired timestamps (`exp <= now`). Signatures use fixed 64-byte IEEE P1363 `(R || S)` encoding. Verification caps JWTs at 4,096 bytes and validates the contact URI whenever the JWT includes a subject.

## Endpoint SSRF and transport hardening

Browser clients supply push subscription endpoints, so every endpoint is untrusted input:

- **URL validation (`ValidateEndpoint`):** Requires `https://`, caps length at 1,024 bytes, and rejects userinfo, fragments, backslashes, spaces, control characters, IPv6 zone IDs, `localhost`/`*.localhost`, and non-public IP literals.
- **DNS-pinning dialer:** The default `http.Transport` resolves DNS at dial time, rejects loopback, private (RFC 1918 / RFC 4193), link-local unicast and multicast (including cloud metadata `169.254.169.254`), CGNAT (`100.64.0.0/10`), unspecified, multicast, documentation, benchmark, NAT64, and broadcast addresses (after unmapping IPv4-in-IPv6), and dials the validated IP literal directly so DNS rebinding cannot bypass the check.
  It rejects the entire DNS answer if any address is blocked. It can try multiple IPs when every address passes.
- **IPv6 special-purpose ranges:** The blocklist includes discard-only and dummy prefixes, IETF protocol assignments, documentation, 6to4, SRv6 SIDs, NAT64, and deprecated site-local addresses. [IANA IPv6 Special-Purpose Address Registry](https://www.iana.org/assignments/iana-ipv6-special-registry/iana-ipv6-special-registry.xhtml)
- **No proxies by default:** The SSRF-hardened transport does not honor ambient `HTTP_PROXY`/`HTTPS_PROXY` variables, preventing proxy bypass of dial-time IP checks.
- **Redirects disabled:** `CheckRedirect` returns `http.ErrUseLastResponse`. Any `3xx` response fails with `ErrRedirectBlocked` so VAPID `Authorization` headers are never sent to another host.
- **Bounded responses and TLS floor:** Minimum TLS 1.2 is enforced, response bodies are bounded by `io.LimitReader(resp.Body, maxResponseBytes+1)` (default 64 KiB), and explicit connect, TLS handshake, response header, and total timeouts apply.

## Payload size

For push services with a strict 4,096-byte body limit, keep `aes128gcm` plaintext and its configured padding target at or below **3,993 bytes**. The wire body also includes an 86-byte content-coding header, a 16-byte authentication tag, and a one-byte record delimiter (`4096 - 86 - 16 - 1`). The 4,078-byte library limit comes from PHP compatibility and can exceed this wire limit.

## Secret redaction

`VAPIDKeyPair`, `VAPIDConfig`, `ValidatedVAPID`, `Client`, `Subscription`, `MessageSentReport`, `laravelwebpush.Config`, `laravelwebpush.Service`, `laravelwebpush.Route`, `laravelwebpush.PushSubscription`, `NotificationSent`, `NotificationFailed`, `laravelwebpush.MemoryStore`, and `laravelwebpush.Fake` implement `String`, `GoString`, `Format`, and `LogValue` without exposing private keys, JWTs, `p256dh` keys, `auth` secrets, PEM file paths, or endpoint paths/queries.

## Subscription ownership and expiry

The application authorizes subscription writes. A successful `UpdateSubscription` for a different owner transfers that endpoint, even if the browser keys stay the same. Treat possession of an endpoint and submitted keys as capability data supplied by the caller. If your application requires proof of browser control before transfer, verify a challenge before authorizing the write.

Use `FromRecords` to bind a route to stored subscriptions. Delivery checks those rows again before handing them to the sender. A logout deletion, ownership transfer, or credential change invalidates a queued route entry. A change after delivery has started can leave a request in flight. If it returns 404 or 410, the default report handler deletes only a row that still matches the attempted delivery. Ad-hoc routes skip automatic deletion unless you configure `AllowUnboundEndpointDelete: true` or install your own report handler.

## Application responsibilities

1. **Protect VAPID private keys.** Store `VAPID_PRIVATE_KEY` or `VAPID_PEM_FILE` in a secret manager or mode-`0600` file. Keep `.env` out of version control and rotate keys if exposed.
2. **Authorize subscription writes.** Require an authenticated session for update or delete operations. Use the authenticated user's owner type and ID, and delete or revoke the subscription at logout when delivery must stop.
3. **Protect queued jobs.** Laravel's queue representation and `Route.MarshalQueueJSON` contain delivery credentials and owner metadata. Keep queue storage private and exclude raw job payloads from logs. When supplying on-demand destinations via `notification.Routes`, use `route.ForNotification()`. Use `MarshalQueueJSON` and `UnmarshalQueueJSON` for application-managed queue serialization. Drain or discard jobs created with the earlier pre-release route format before enabling stale-route protection, because that format has no stored record identity.
4. **Restrict network egress.** Deployments with globally numbered internal services or site-specific translation prefixes need network-level egress rules that block those destinations.
5. **Trust delivery hooks.** Custom `Sender` implementations receive browser credentials and payload bytes. They are responsible for their transport policy and for reporting delivery results accurately. Custom `ReportHandler` implementations and event listeners can read the original message and subscription. Keep those fields out of logs.
6. **Keep notification content suitable for lock screens.** Exclude secrets such as passwords and reset tokens. Apply per-user subscription caps and notification rate limits.
