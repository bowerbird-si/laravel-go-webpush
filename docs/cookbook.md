# Cookbook

Complete, tested end-to-end recipes for sending classic and declarative Web Push notifications, storing subscriptions, handling expired endpoints, queueing deliveries, and writing tests.

Every Go recipe on this page is backed by compiled tests in [`laravelwebpush/cookbook_test.go`](../laravelwebpush/cookbook_test.go).

## Recipe 1: Send a classic notification and listen for delivery events

**Goal:** Send a classic Service Worker notification through the `"webpush"` channel and observe both `NotificationSent` and `NotificationFailed` events while automatically pruning expired (`404`/`410`) subscriptions.

**Setup:** Register `laravelwebpush.New(...)` and event listeners with `laravel.Listen(...)`.

```go
type OrderReady struct {
	OrderID int
}

func (n OrderReady) Messages(context.Context, any) (notification.Messages, error) {
	ttl := 300
	msg, err := laravelwebpush.FromMessage(
		webpush.NewMessage().
			Title("Order ready").
			Body(fmt.Sprintf("Order #%d is ready for pickup", n.OrderID)).
			Icon("/icons/order.png").
			Action("View order", "view_order").
			Tag(fmt.Sprintf("order-%d", n.OrderID)).
			Data(map[string]any{"order_id": n.OrderID}).
			WithOptions(webpush.SendOptions{
				TTL:     &ttl,
				Urgency: webpush.UrgencyHigh,
				Topic:   "orders",
			}),
	)
	if err != nil {
		return notification.Messages{}, err
	}
	return notification.Messages{
		Channels: []any{msg},
	}, nil
}
```

Listen for delivery outcomes:

```go
var sentCount, expiredCount int

app, err := laravel.New(laravel.Options{
	Packages: []laravel.Package{
		laravelwebpush.New(func(cfg *laravelwebpush.Config) {
			cfg.Store = store
		}),
	},
	Listeners: []laravel.Listener{
		laravel.Listen(func(ctx context.Context, e laravelwebpush.NotificationSent) error {
			sentCount++
			return nil
		}),
		laravel.Listen(func(ctx context.Context, e laravelwebpush.NotificationFailed) error {
			if e.Report.IsSubscriptionExpired() {
				expiredCount++
			}
			return nil
		}),
	},
})
```

**How it works and pitfalls:** `DefaultReportHandler` runs for each subscription report returned in the batch. For store-backed routes built with `FromRecords`, HTTP 404 or 410 performs an atomic compare-and-delete against the exact stored record ID, owner, and revision before dispatching `NotificationFailed` so a delayed failure never removes a transferred or refreshed subscription. Ad-hoc routes built without `FromRecords` skip automatic deletion unless `DefaultReportHandler.AllowUnboundEndpointDelete` is set. Remote HTTP failures do not cause `Channel` to return an error, so a single expired device never aborts delivery to the user's other devices.

## Recipe 2: Send a W3C Declarative Web Push message

**Goal:** Send a Declarative Web Push message (`web_push: 8030`, `Content-Type: application/json`) that browsers can display without waking a service worker.

**Setup:** Build a `*webpush.DeclarativeMessage` with required `Title` and `Navigate`, then snapshot it with `laravelwebpush.FromDeclarativeMessage`.

```go
msg, err := laravelwebpush.FromDeclarativeMessage(
	webpush.NewDeclarativeMessage().
		Title("System update").
		Navigate("https://app.example.com/updates/9").
		Body("Version 2 is live").
		Action("Open", "open_update", "https://app.example.com/updates/9").
		Mutable(true).
		Silent(false),
)
if err != nil {
	// Missing or blank title returns webpush.ErrTitleRequired;
	// missing or blank navigate returns webpush.ErrNavigateRequired.
	// Both match errors.Is(err, webpush.ErrMessageValidationFailed).
	return err
}
```

**How it works and pitfalls:** `DeclarativeMessage.Options()` automatically defaults `ContentType` to `"application/json"`. Unlike classic `Message`, setting `Mutable(false)` keeps `"mutable": false` in the top-level JSON object, matching `DeclarativeWebPushMessage::toArray()`.

## Recipe 3: Manage browser subscriptions in the database

**Goal:** Store browser `PushSubscription` JSON payloads for a user, update keys when a browser rotates them, transfer ownership if a browser switches logged-in users, and build a `Route` for delivery.

**Setup:** Run the package migration (`laravelwebpush.Migration(laravelwebpush.DefaultTableName)`) and use `laravelwebpush.From(ctx).Store()`.

```go
func saveBrowserSubscription(ctx context.Context, userID string, rawJSON []byte) error {
	sub, err := webpush.SubscriptionFromJSON(rawJSON)
	if err != nil {
		return err
	}
	if _, err := webpush.ValidateEndpoint(sub.Endpoint); err != nil {
		return err
	}

	store := laravelwebpush.From(ctx).Store()
	_, err = store.UpdateSubscription(ctx, "users", userID, sub)
	return err
}

func routeForUser(ctx context.Context, userID string) (laravelwebpush.Route, error) {
	store := laravelwebpush.From(ctx).Store()
	records, err := store.SubscriptionsFor(ctx, "users", userID)
	if err != nil {
		return laravelwebpush.Route{}, err
	}
	return laravelwebpush.FromRecords(records...), nil
}
```

**How it works and pitfalls:** Always validate browser-supplied endpoints with `webpush.ValidateEndpoint` before storing them so private or non-HTTPS URLs are rejected at registration time as well as at delivery time. `UpdateSubscription` updates keys in place when the same `(subscribable_type, subscribable_id)` already owns the endpoint, and deletes the previous row before inserting when another user previously owned that browser endpoint.

## Recipe 4: Batch delivery with `Flush` and `FlushPooled` in standalone Go

**Goal:** Queue multiple notifications on a standalone `*webpush.Client` with VAPID header reuse enabled and deliver them concurrently in bounded batches.

**Setup:** Construct a `*webpush.Client` with `WithVAPID`, `WithReuseVAPIDHeaders(true)`, and optional `WithDefaultOptions`.

```go
client, err := webpush.NewClient(
	webpush.WithVAPID(webpush.VAPIDConfig{
		Subject:    "https://app.example.com",
		PublicKey:  keys.PublicKey,
		PrivateKey: keys.PrivateKey,
	}),
	webpush.WithReuseVAPIDHeaders(true),
)
if err != nil {
	return err
}

msg := webpush.NewMessage().Title("Maintenance").Body("Scheduled window at 02:00 UTC")
for _, sub := range subscriptions {
	if err := client.QueueMessage(sub, msg, nil); err != nil {
		return err
	}
}

err = client.FlushPooled(ctx, 100, 16, func(report webpush.MessageSentReport) {
	if report.IsSubscriptionExpired() {
		// Remove stale subscription from your store.
	}
})
```

**How it works and pitfalls:** `FlushPooled` invokes the callback serially in completion order, so you do not need extra locking around simple counters inside the callback. Passing `0` for `batchSize` or `concurrency` uses the client defaults (`1000` and `100`). Cached VAPID headers are cleared automatically when `Flush` or `FlushPooled` finishes.

## Recipe 5: Test notifications with `laravelwebpush.Fake` and `MemoryStore`

**Goal:** Assert notification payloads, content types, events, and 404/410 subscription cleanup in unit tests with zero network I/O.

**Setup:** Set `APP_ENV=testing` and inject `laravelwebpush.NewFake(...)` plus `&laravelwebpush.MemoryStore{}`.

```go
fake := laravelwebpush.NewFake(http.StatusCreated, http.StatusGone)
store := &laravelwebpush.MemoryStore{}

app, err := laravel.New(laravel.Options{
	Config: laraveltest.Config(),
	Env:    config.NewEnv(map[string]string{"APP_ENV": "testing"}),
	Packages: []laravel.Package{
		laravelwebpush.New(func(cfg *laravelwebpush.Config) {
			cfg.Sender = fake
			cfg.Store = store
			cfg.RegisterMigrations = false
		}),
	},
})
```

**How it works and pitfalls:** `NewFake(201, 410)` responds with `201 Created` to the first subscription in a batch and `410 Gone` to the second (any remaining subscriptions receive `201 Created`). `Package.Register` refuses to boot with a `Fake` sender outside `APP_ENV=testing`, preventing accidental test doubles in production.
