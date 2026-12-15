package laravelwebpush

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/notification"
)

func sqliteApp(t *testing.T, configure func(*Config)) context.Context {
	t.Helper()
	cfg := laraveltest.Config()
	cfg.Database.Connection = config.Connection{URL: "sqlite::memory:"}
	app := laraveltest.New(t, laravel.Options{
		Config: cfg, Env: config.NewEnv(nil), Drivers: []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{New(configure)},
	})
	return app.Context()
}

func TestStoreByteExactComparisons(t *testing.T) {
	for _, test := range []struct {
		collation, wrongOwner, wrongType, alternateEndpoint string
	}{
		{"NOCASE", "usera", "User", sampleEndpoint + "/case"},
		{"RTRIM", "userA ", "user ", sampleEndpoint + "/Case "},
	} {
		t.Run(test.collation, func(t *testing.T) {
			ctx := sqliteApp(t, func(cfg *Config) { cfg.TableName = "legacy_push" })
			store := From(ctx).Store()
			conn := db.From(ctx)
			_, err := conn.Exec(ctx, fmt.Sprintf(`CREATE TABLE legacy_push (
				id INTEGER PRIMARY KEY AUTOINCREMENT, subscribable_type TEXT COLLATE %[1]s,
				subscribable_id TEXT COLLATE %[1]s, endpoint TEXT COLLATE %[1]s UNIQUE,
				public_key TEXT, auth_token TEXT, content_encoding TEXT, created_at DATETIME, updated_at DATETIME
			)`, test.collation))
			if err != nil {
				t.Fatal(err)
			}
			sub := webpush.Subscription{Endpoint: sampleEndpoint + "/Case"}
			record, err := store.UpdateSubscription(ctx, "user", "userA", sub)
			if err != nil {
				t.Fatal(err)
			}
			for _, owner := range [][2]string{{"user", test.wrongOwner}, {test.wrongType, "userA"}} {
				rows, err := store.SubscriptionsFor(ctx, owner[0], owner[1])
				if err != nil || len(rows) != 0 {
					t.Fatalf("mismatched owner can see a collating row: %v", err)
				}
				if err := store.DeleteSubscription(ctx, owner[0], owner[1], sub.Endpoint); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := store.FindByEndpoint(ctx, test.alternateEndpoint); !errors.Is(err, ErrSubscriptionNotFound) {
				t.Fatalf("matched a byte-distinct endpoint: %v", err)
			}
			if err := store.DeleteSubscription(ctx, "user", "userA", test.alternateEndpoint); err != nil {
				t.Fatal(err)
			}
			if err := store.DeleteByEndpoint(ctx, test.alternateEndpoint); err != nil {
				t.Fatal(err)
			}
			if test.collation == "NOCASE" {
				// A legacy unique collation may reject the new endpoint, but
				// it must never let that update overwrite the existing row.
				alias := webpush.Subscription{Endpoint: test.alternateEndpoint}
				if _, err := store.UpdateSubscription(ctx, "user", "userB", alias); err == nil {
					t.Fatal("a case-folded duplicate endpoint was accepted")
				}
			}
			found, err := store.FindByEndpoint(ctx, sub.Endpoint)
			if err != nil || found.ID != record.ID || found.SubscribableID != "userA" {
				t.Fatalf("the original subscription changed: %v", err)
			}
			transferred, err := store.UpdateSubscription(ctx, "user", test.wrongOwner, sub)
			if err != nil || transferred.ID == record.ID || transferred.SubscribableID != test.wrongOwner {
				t.Fatalf("byte-distinct owner did not receive a new row: %v", err)
			}
		})
	}
}

func TestStoreValidatesBrowserKeys(t *testing.T) {
	ctx := sqliteApp(t, func(*Config) {})
	if err := Migration(DefaultTableName).Run(ctx); err != nil {
		t.Fatal(err)
	}
	for name, store := range map[string]lifecycleStore{"memory": &MemoryStore{}, "sqlite": From(ctx).Store()} {
		t.Run(name, func(t *testing.T) {
			keyed, _ := browserFor(t, sampleEndpoint)
			for _, test := range []struct {
				public, auth string
				want         error
			}{
				{"invalid", keyed.AuthToken, webpush.ErrInvalidPublicKey},
				{"", keyed.AuthToken, webpush.ErrInvalidPublicKey},
				{keyed.PublicKey, "", webpush.ErrInvalidAuthToken},
				{keyed.PublicKey, "invalid", webpush.ErrInvalidAuthToken},
			} {
				bad := webpush.Subscription{Endpoint: sampleEndpoint, PublicKey: test.public, AuthToken: test.auth}
				if _, err := store.UpdateSubscription(ctx, "user", "A", bad); !errors.Is(err, test.want) {
					t.Fatalf("malformed registration error = %v, want %v", err, test.want)
				}
			}
		})
	}
}

func TestQueuedRecordReverification(t *testing.T) {
	for _, change := range []string{"unchanged", "transfer", "logout", "rotate"} {
		t.Run(change, func(t *testing.T) {
			fake := &Fake{}
			store := &MemoryStore{}
			ctx := appFor(t, New(func(cfg *Config) { cfg.Store, cfg.Sender = store, fake })).Context()
			sub, _ := browserFor(t, sampleEndpoint)
			record, err := store.UpdateSubscription(ctx, "user", "A", sub)
			if err != nil {
				t.Fatal(err)
			}
			var job notification.QueuedMessage
			notifier, err := notification.New(notification.Options{
				Channels: []notification.Channel{Channel},
				Queue: func(_ context.Context, message notification.QueuedMessage) error {
					job = message
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			// Exercise the real queue codec, including the on-demand route adapter.
			to := notification.Routes{ChannelName: FromRecords(record).ForNotification()}
			if err := notifier.Queue(ctx, notificationMessage{}, any(to)); err != nil {
				t.Fatal(err)
			}
			want := 0
			switch change {
			case "unchanged":
				want = 1
			case "transfer":
				_, err = store.UpdateSubscription(ctx, "user", "B", sub)
			case "logout":
				err = store.DeleteSubscription(ctx, "user", "A", sub.Endpoint)
			case "rotate":
				rotated, _ := browserFor(t, sub.Endpoint)
				_, err = store.UpdateSubscription(ctx, "user", "A", rotated)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := notifier.Deliver(ctx, job.Channel, job.Data); err != nil {
				t.Fatal(err)
			}
			if len(fake.Deliveries()) != want {
				t.Fatalf("got %d deliveries, want %d", len(fake.Deliveries()), want)
			}
		})
	}
}

type expirySender func(context.Context, []webpush.Subscription) ([]webpush.MessageSentReport, error)

func (s expirySender) Send(ctx context.Context, subs []webpush.Subscription, _ []byte, _ webpush.SendOptions) ([]webpush.MessageSentReport, error) {
	return s(ctx, subs)
}

func TestConditionalExpiryCleanup(t *testing.T) {
	for _, backend := range []string{"memory", "sqlite"} {
		for _, scenario := range []string{"transfer", "rotate", "unchanged", "unbound", "opt-in"} {
			t.Run(backend+"/"+scenario, func(t *testing.T) {
				sub, _ := browserFor(t, sampleEndpoint)
				rotated, _ := browserFor(t, sub.Endpoint)
				var store lifecycleStore
				sender := expirySender(func(ctx context.Context, subs []webpush.Subscription) ([]webpush.MessageSentReport, error) {
					if len(subs) != 1 || subs[0] != channelSubscription(sub) {
						t.Fatal("sender did not receive the original credentials")
					}
					status := http.StatusGone
					var err error
					switch scenario {
					case "transfer":
						_, err = store.UpdateSubscription(ctx, "user", "B", sub)
					case "rotate":
						_, err = store.UpdateSubscription(ctx, "user", "A", rotated)
						status = http.StatusNotFound
					}
					return []webpush.MessageSentReport{{Endpoint: sub.Endpoint, StatusCode: status}}, err
				})
				var ctx context.Context
				switch backend {
				case "memory":
					store = &MemoryStore{}
					ctx = appFor(t, New(func(cfg *Config) {
						cfg.Store, cfg.Sender = store, sender
					})).Context()
				case "sqlite":
					ctx = sqliteApp(t, func(cfg *Config) { cfg.Sender = sender })
					store = From(ctx).Store()
					if err := Migration(DefaultTableName).Run(ctx); err != nil {
						t.Fatal(err)
					}
				}
				record, err := store.UpdateSubscription(ctx, "user", "A", sub)
				if err != nil {
					t.Fatal(err)
				}
				svc := From(ctx)
				route := FromRecords(record)
				if scenario == "unbound" || scenario == "opt-in" {
					route = OneSubscription(sub)
				}
				if scenario == "opt-in" {
					svc.handler = DefaultReportHandler{Store: store, AllowUnboundEndpointDelete: true}
				}
				reports, err := svc.Send(ctx, route, ChannelMessage{})
				if err != nil || len(reports) != 1 || !reports[0].IsSubscriptionExpired() {
					t.Fatalf("expected expired delivery report: %v, %v", reports, err)
				}
				remaining, err := store.FindByEndpoint(ctx, sub.Endpoint)
				switch scenario {
				case "unchanged", "opt-in":
					if !errors.Is(err, ErrSubscriptionNotFound) {
						t.Fatalf("expired row was not deleted: %v", err)
					}
				default:
					if err != nil {
						t.Fatalf("cleanup deleted a live subscription: %v", err)
					}
					if (scenario == "transfer" && remaining.SubscribableID != "B") ||
						(scenario == "rotate" && remaining.PublicKey != rotated.PublicKey) ||
						(scenario == "unbound" && remaining.ID != record.ID) {
						t.Fatal("unexpected subscription after cleanup")
					}
				}
			})
		}
	}
}

type unsafeValidator struct{ ChannelMessage }

func (unsafeValidator) Validate() error { return errors.New("validation error with a payload marker") }

func TestCustomValidationErrorsAreRedacted(t *testing.T) {
	fake := &Fake{}
	ctx := appFor(t, New(func(cfg *Config) { cfg.Sender = fake })).Context()
	route := OneSubscription(webpush.Subscription{Endpoint: sampleEndpoint})
	if _, err := From(ctx).Send(ctx, route, unsafeValidator{}); err != webpush.ErrMessageValidationFailed || len(fake.Deliveries()) != 0 {
		t.Fatal("custom validator error was not safely rejected")
	}
}
