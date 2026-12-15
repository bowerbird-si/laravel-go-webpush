# Threat Model: `laravel-go-webpush`

`laravel-go-webpush` delivers Web Push notifications (RFC 8030, RFC 8291, RFC 8292) for Go and Laravel for Go. It handles VAPID P-256 signing keys, browser push subscription endpoints and encryption keys, untrusted HTTP responses from third-party push services, and application-supplied notification payloads.

## Trust boundaries

1. **VAPID private key and configuration** — provided via environment variables (`VAPID_PRIVATE_KEY`, `VAPID_PUBLIC_KEY`, `VAPID_PEM_FILE`, `VAPID_SUBJECT`) or Go code. Grants push-sending authority for the application server's VAPID identity.
2. **Push subscriptions (untrusted client input)** — browser clients supply `endpoint`, `p256dh` public key, `auth` secret, and `contentEncoding`. A malicious client can submit internal/metadata URLs (SSRF), non-HTTPS endpoints, invalid or small-subgroup curve points, oversized endpoints, or malformed Base64.
3. **Push service HTTP endpoints and responses** — remote push services (FCM, Mozilla autopush, Apple Web Push, WNS) are untrusted network peers. Responses may redirect, return unbounded bodies, echo authorization headers, or report expired subscriptions (HTTP 404/410).
4. **Notification payloads and headers** — application-supplied payloads, TTL, urgency, topic, and content type values must respect RFC 8030 / RFC 8291 limits and prevent HTTP header injection.

## Assets

| Asset | Permitted exposure |
| --- | --- |
| VAPID P-256 private key (raw scalar or PEM) | In-process ES256 signing only (`*ecdsa.PrivateKey` / `*ecdh.PrivateKey`). Never logged, never printed by `%v`/`%+v`/`%#v`, never marshaled to JSON/text, never echoed in errors. |
| Signed VAPID JWT (`Authorization` header) | Sent only to the matching push endpoint origin over HTTPS (or an explicit loopback test transport). Never logged, never forwarded on HTTP redirects, and stripped from errors and redacted reports. |
| Subscription `endpoint`, `p256dh`, and `auth` | Treated as bearer capabilities and secrets. `Subscription`, `Route`, `MessageSentReport`, and errors redact the full endpoint path/query (showing at most origin or a count/placeholder) and omit `p256dh` and `auth` in `String`, `GoString`, `Format`, and `LogValue`. |
| Ephemeral ECDH private key and derived CEK/nonce | Generated per message via `crypto/rand`, used once for AES-128-GCM, and never reused across messages or serialized. |

## Threats and mitigations

| Threat | Mitigation in package | Application responsibility |
| --- | --- | --- |
| **SSRF via browser-supplied push endpoints** | `ValidateEndpoint` requires `https://` with non-empty host, rejects userinfo, fragments, backslashes, spaces, control characters, IPv6 zone IDs, `localhost`/`*.localhost`, and non-public IP literals, and caps length at `MaxEndpointLength` (1024 bytes). The default `http.Transport` uses a safe `DialContext` that resolves DNS at dial time, rejects loopback, RFC 1918/4193 private, link-local (including cloud metadata `169.254.169.254`), CGNAT (`100.64.0.0/10`), unspecified, multicast, documentation, NAT64, benchmark, and broadcast addresses (after unmapping IPv4-mapped IPv6), and dials the validated IP literal directly to prevent DNS rebinding. | Validate and authenticate users before storing subscriptions; never pass `WithAllowLoopbackForTesting` in production; consider an endpoint host allowlist if your app only targets specific browsers. |
| **VAPID JWT leakage via HTTP redirects** | `Client` sets `CheckRedirect` to `http.ErrUseLastResponse`. Any `3xx` response is never followed and is treated as a failed delivery (`IsSuccess() == false`) so signed VAPID JWTs are never sent to another origin or internal host. | Do not wrap `Client` with an `http.Client` that follows redirects. |
| **Weak, mismatched, or malformed cryptographic keys** | Uses Go standard library `crypto/ecdh` (`ecdh.P256()`), `crypto/ecdsa`, `crypto/hkdf`, `crypto/aes`, `crypto/cipher`, and `crypto/rand`. `VAPIDConfig.Validate` verifies 32-byte private scalars on P-256, 65-byte uncompressed public keys on P-256, and that the public key matches the private key. PEM loading requires a single `PRIVATE KEY` (PKCS#8) or `EC PRIVATE KEY` (SEC1) block with no trailing data. Client `p256dh` keys are validated via `ecdh.P256().NewPublicKey` (rejecting off-curve, compressed, or identity points) and `auth` secrets must be 16 bytes (RFC 8291). | Store VAPID private keys in a secret manager or mode-0600 file; generate once with `webpush:vapid` and rotate if exposed. |
| **VAPID claim abuse or clock skew** | `aud` is derived strictly from the validated endpoint origin (`scheme://host[:port]`, omitting default `:443`). `sub` must be a valid `mailto:` or `https:` URI (RFC 8292 §2.1) with no control characters or whitespace. `exp` defaults to `now + 12h`, is clamped to at most `now + 12h` (within RFC 8292's 24h ceiling), and expired timestamps (`exp <= now`) are rejected. Cached VAPID headers are keyed by SHA-256 of `(audience, encoding, subject, publicKey, privateKey)` and never reused past expiry. | Keep system clocks synchronized via NTP. |
| **Payload size exhaustion and padding bugs** | `PadPayload` enforces `len(payload) <= MaxPayloadLength` (4078 octets) and `0 <= maxLengthToPad <= MaxPayloadLength`, clamping padding cleanly to 0 when `len(payload) >= maxLengthToPad` so `aesgcm` cannot underflow the 16-bit padding prefix. | Keep notification payloads concise and avoid putting secrets in push payloads. |
| **HTTP header injection** | `Topic` is validated against RFC 8030 §5.4 (1..32 ASCII URL-safe Base64 chars `[A-Za-z0-9_-]`), `Urgency` against the four RFC 8030 §5.3 tokens, `TTL` as non-negative integer seconds, and `ContentType` rejects CR/LF and control characters. | Validate any application-controlled message fields before passing to builders. |
| **Memory exhaustion from push service responses** | `Client` caps response reads with `io.LimitReader(resp.Body, maxResponseBytes+1)` (default 64 KiB) and sets explicit connect, TLS handshake, response header, and total request timeouts. | Keep `MaxResponseBytes` bounded and use reasonable batch sizes and concurrency. |
| **Secret leakage in logs, errors, and JSON** | `VAPIDConfig`, `VAPIDKeyPair`, `Client`, `Subscription`, `MessageSentReport`, `laravelwebpush.Config`, `laravelwebpush.Route`, and `laravelwebpush.Service` implement value-receiver `String`, `GoString`, `Format`, and `LogValue` without exposing private keys, JWTs, `auth` tokens, `p256dh` keys, or full endpoint URLs. Sensitive buffers are cleared with `clear()` after PEM/file parsing. | Never log raw `MarshalJSON` output of `Route` or `Subscription`; never print `VAPID_PRIVATE_KEY` to shared logs. |
| **Stale subscription retention / cross-user hijacking** | `DefaultReportHandler` deletes expired subscriptions on HTTP 404/410. `SubscriptionStore.UpdateSubscription` enforces unique `endpoint` ownership: if another user already owns the endpoint, the prior record is deleted before binding to the new user (matching `laravel-notification-channels/webpush`). | Authenticate the user updating a subscription and remove subscriptions on logout. |
| **Production misconfiguration** | In `config.Production`, `laravelwebpush.Package.Register` fails closed when VAPID credentials are missing or a test fake is configured. | Configure `VAPID_SUBJECT`, `VAPID_PUBLIC_KEY`, and `VAPID_PRIVATE_KEY` (or `VAPID_PEM_FILE`) in production. |

## Fuzzing

Native Go fuzz targets with committed synthetic seed corpora cover every untrusted input parser:

- `FuzzValidateEndpoint` — exercises `ValidateEndpoint`, origin extraction, SSRF IP/host checks, and error redaction.
- `FuzzDecryptAndEncrypt` — exercises RFC 8291 (`aes128gcm`) and legacy `aesgcm` padding, encryption, decryption, and key/auth decoding.
- `FuzzVAPIDParseAndSign` — exercises `ValidateVAPID`, PEM parsing (PKCS#8/SEC1), subject validation, JWT signing/verification, and redaction.
- `FuzzSubscriptionAndHeaders` — exercises `SubscriptionFromJSON`, `ParseContentEncoding`, `ValidateTopic`, `ValidateUrgency`, and `Message` / `DeclarativeMessage` validation.
- `FuzzRouteUnmarshal` (`laravelwebpush`) — exercises `laravelwebpush.Route` JSON unmarshaling and redaction.
