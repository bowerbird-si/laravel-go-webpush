# Getting started

Install `laravel-go-webpush`, generate a VAPID P-256 key pair, encrypt a payload with the Go standard library, and register the `"webpush"` channel in a Laravel for Go application.

## Prerequisites

- Go 1.27 or newer
- For Laravel integration: `go.laravel.com` v0.5.0 (not required if you only import the root `webpush` package)

## Install

```shellscript
go get github.com/bowerbird-si/laravel-go-webpush
```

## Standalone Go quick start

The root `webpush` package has zero third-party dependencies. It generates VAPID keys, builds service-worker or declarative notification JSON, encrypts payloads with RFC 8291 (`aes128gcm`), and delivers over an SSRF-guarded HTTPS client:

```go
package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"github.com/bowerbird-si/laravel-go-webpush"
)

func main() {
	keys, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		panic(err)
	}
	fmt.Println("VAPID public key ready:", keys.PublicKey != "")

	browser, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)

	sub, err := webpush.NewSubscription(
		"https://app.example.com/subscription",
		base64.RawURLEncoding.EncodeToString(browser.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(auth),
		webpush.EncodingAES128GCM,
	)
	if err != nil {
		panic(err)
	}

	payload, err := webpush.NewMessage().
		Title("Update").
		Body("Your report is ready").
		Payload()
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
}
```

## Register in Laravel for Go

Add `laravelwebpush.New()` to `laravel.Options.Packages`:

```go
app, err := laravel.New(laravel.Options{
	Packages: []laravel.Package{
		laravelwebpush.New(),
	},
})
```

Generate VAPID keys once during setup or deployment, before the first `APP_ENV=production` boot. The default command writes them to a mode-`0600` `.env` file:

```shellscript
APP_ENV=local go run . webpush:vapid
```

Use `-show` to load the keys into a separate secret store. **The `-show` flag prints the secret private key to stdout.** Run it outside shared terminals and captured build logs.

```shellscript
APP_ENV=local go run . webpush:vapid -show
```

Set `VAPID_SUBJECT` in `.env` (or leave it empty to fall back to `APP_URL`):

```shellscript
VAPID_SUBJECT=https://app.example.com
VAPID_PUBLIC_KEY=...
VAPID_PRIVATE_KEY=...
```

Run your application's `migrate` command to create the `push_subscriptions` table (1,024-character unique endpoint column, polymorphic `subscribable_type` and `subscribable_id`, keys, content encoding, and timestamps).

## Send a notification

Implement `laravelwebpush.Notifiable` on your recipient model and send a `laravelwebpush.ChannelMessage` via `notification.Send` or `notification.Queue`:

```go
type User struct {
	route laravelwebpush.Route
}

func (u User) WebPushRoute() laravelwebpush.Route { return u.route }

type ReportReady struct{}

func (ReportReady) Messages(context.Context, any) (notification.Messages, error) {
	msg, err := laravelwebpush.FromMessage(
		webpush.NewMessage().
			Title("Report ready").
			Body("Download your monthly summary").
			Icon("/icons/report.png"),
	)
	if err != nil {
		return notification.Messages{}, err
	}
	return notification.Messages{
		Channels: []any{msg},
	}, nil
}

// Inside a request or job context carrying the Laravel application:
err := notification.Send(ctx, ReportReady{}, any(user))
```

## Next

- Configure environment variables, PEM files, padding, and timeouts in [Configuration](configuration.md).
- Copy tested recipes for storage, declarative messages, events, queues, and tests in [Cookbook](cookbook.md).
- Review security controls and application duties in [Security](security.md).
