package laravelwebpush_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"testing"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	"github.com/bowerbird-si/laravel-go-webpush/laravelwebpush"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/notification"
)

type cookbookUser struct {
	route laravelwebpush.Route
}

func (u cookbookUser) WebPushRoute() laravelwebpush.Route { return u.route }

type cookbookOrderReady struct {
	OrderID int
}

func (n cookbookOrderReady) Messages(context.Context, any) (notification.Messages, error) {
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

type cookbookSystemUpdate struct{}

func (cookbookSystemUpdate) Messages(context.Context, any) (notification.Messages, error) {
	msg, err := laravelwebpush.FromDeclarativeMessage(
		webpush.NewDeclarativeMessage().
			Title("System update").
			Navigate("https://example.com/updates/9").
			Body("Version 2 is live").
			Action("Open", "open_update", "https://example.com/updates/9").
			Mutable(true).
			Silent(false),
	)
	if err != nil {
		return notification.Messages{}, err
	}
	return notification.Messages{
		Channels: []any{msg},
	}, nil
}

func syntheticCookbookSub(t *testing.T, endpoint string) webpush.Subscription {
	t.Helper()
	browser, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	sub, err := webpush.NewSubscription(
		endpoint,
		base64.RawURLEncoding.EncodeToString(browser.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(auth),
		webpush.EncodingAES128GCM,
	)
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func TestCookbookRecipes(t *testing.T) {
	t.Run("classic-notification-events-and-pruning", func(t *testing.T) {
		fake := laravelwebpush.NewFake(http.StatusCreated, http.StatusGone)
		store := &laravelwebpush.MemoryStore{}

		subOK := syntheticCookbookSub(t, "https://push.example.com/cookbook/ok")
		subGone := syntheticCookbookSub(t, "https://push.example.com/cookbook/gone")
		if _, err := store.UpdateSubscription(t.Context(), "users", "42", subOK); err != nil {
			t.Fatal(err)
		}
		if _, err := store.UpdateSubscription(t.Context(), "users", "42", subGone); err != nil {
			t.Fatal(err)
		}

		var sentCount, expiredCount int
		app := laraveltest.New(t, laravel.Options{
			Config: laraveltest.Config(),
			Env:    config.NewEnv(map[string]string{"APP_ENV": "testing"}),
			Packages: []laravel.Package{
				laravelwebpush.New(func(cfg *laravelwebpush.Config) {
					cfg.Sender = fake
					cfg.Store = store
					cfg.RegisterMigrations = false
				}),
			},
			Listeners: []laravel.Listener{
				laravel.Listen(func(_ context.Context, _ laravelwebpush.NotificationSent) error {
					sentCount++
					return nil
				}),
				laravel.Listen(func(_ context.Context, e laravelwebpush.NotificationFailed) error {
					if e.Report.IsSubscriptionExpired() {
						expiredCount++
					}
					return nil
				}),
			},
		})

		records, err := store.SubscriptionsFor(app.Context(), "users", "42")
		if err != nil {
			t.Fatal(err)
		}
		user := cookbookUser{route: laravelwebpush.FromRecords(records...)}
		if err := notification.Send(app.Context(), cookbookOrderReady{OrderID: 42}, any(user)); err != nil {
			t.Fatal(err)
		}

		if sentCount != 1 || expiredCount != 1 {
			t.Fatalf("events: sent=%d expired=%d, want 1 and 1", sentCount, expiredCount)
		}
		remaining, err := store.SubscriptionsFor(app.Context(), "users", "42")
		if err != nil {
			t.Fatal(err)
		}
		if len(remaining) != 1 || remaining[0].Endpoint != subOK.Endpoint {
			t.Fatalf("expected only active subscription to remain, got %d", len(remaining))
		}
	})

	t.Run("declarative-message-and-validation", func(t *testing.T) {
		fake := laravelwebpush.NewFake(http.StatusCreated)
		app := laraveltest.New(t, laravel.Options{
			Config: laraveltest.Config(),
			Env:    config.NewEnv(map[string]string{"APP_ENV": "testing"}),
			Packages: []laravel.Package{
				laravelwebpush.New(func(cfg *laravelwebpush.Config) {
					cfg.Sender = fake
					cfg.RegisterMigrations = false
				}),
			},
		})

		sub := syntheticCookbookSub(t, "https://push.example.com/cookbook/decl")
		user := cookbookUser{route: laravelwebpush.OneSubscription(sub)}
		if err := notification.Send(app.Context(), cookbookSystemUpdate{}, any(user)); err != nil {
			t.Fatal(err)
		}
		deliveries := fake.Deliveries()
		if len(deliveries) != 1 || deliveries[0].Message.Options.ContentType != "application/json" {
			t.Fatalf("unexpected declarative delivery: %d", len(deliveries))
		}

		if _, err := laravelwebpush.FromDeclarativeMessage(webpush.NewDeclarativeMessage()); !errors.Is(err, webpush.ErrTitleRequired) || !errors.Is(err, webpush.ErrMessageValidationFailed) {
			t.Fatalf("expected ErrTitleRequired, got %v", err)
		}
	})
}
