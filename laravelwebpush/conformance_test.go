package laravelwebpush

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/notification"
)

func TestPHPChannel(t *testing.T) {
	data, err := os.ReadFile("../testdata/conformance/channel.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			ID       string
			Expected json.RawMessage
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil || len(fixture.Cases) != 5 {
		t.Fatalf("invalid PHP channel fixture: %v", err)
	}
	seen := map[string]bool{}
	for _, c := range fixture.Cases {
		if seen[c.ID] {
			t.Fatalf("duplicate fixture %q", c.ID)
		}
		seen[c.ID] = true
		t.Run(c.ID, func(t *testing.T) {
			var got any
			switch c.ID {
			case "config-webpush-defaults":
				got = channelDefaults(t)
			case "storage-subscription-lifecycle":
				got = subscriptionLifecycle(t, t.Context(), &MemoryStore{}, webpush.Subscription{Endpoint: sampleEndpoint})
			case "channel-send-no-subscriptions":
				got = channelEmpty(t)
			case "channel-send-mixed-outcomes-and-expiry":
				got = channelOutcomes(t)
			case "channel-send-declarative":
				got = channelDeclarative(t)
			default:
				t.Fatalf("unhandled channel fixture %q", c.ID)
			}
			actual, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var want any
			if err := json.Unmarshal(c.Expected, &want); err != nil {
				t.Fatal(err)
			}
			expected, err := json.Marshal(want)
			if err != nil || !bytes.Equal(actual, expected) {
				t.Fatalf("Go output %s differs from PHP output %s", actual, expected)
			}
		})
	}
}

func channelDefaults(t *testing.T) map[string]any {
	cfg, err := readConfig(config.NewEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	database := cfg.DatabaseConnection
	if database == "" {
		database = "mysql"
	}
	var clientOptions []any = []any{}
	if cfg.Client != nil || cfg.Sender != nil {
		clientOptions = append(clientOptions, "custom")
	}
	nullIfEmpty := func(value string) any {
		if value == "" {
			return nil
		}
		return value
	}
	// The PHP oracle used mysql as the application's default. In Go an empty
	// override delegates this decision to the application's database settings.
	return map[string]any{
		"table_name": cfg.TableName, "database_connection": database, "client_options": clientOptions,
		"automatic_padding":   cfg.AutomaticPadding == webpush.MaxCompatibilityPayloadLength,
		"endpoint_max_length": webpush.MaxEndpointLength,
		"vapid": map[string]any{
			"subject": nullIfEmpty(cfg.VAPIDSubject), "public_key": nullIfEmpty(cfg.VAPIDPublicKey),
			"private_key": nullIfEmpty(cfg.VAPIDPrivateKey), "pem_file": nullIfEmpty(cfg.VAPIDPEMFile),
		},
	}
}

func subscriptionLifecycle(t *testing.T, ctx context.Context, store lifecycleStore, sub webpush.Subscription) map[string]any {
	t.Helper()
	const ownerType = "user"
	ownerA, ownerB := "1", "2"
	list := func(owner string) []PushSubscription {
		t.Helper()
		records, err := store.SubscriptionsFor(ctx, ownerType, owner)
		if err != nil {
			t.Fatal(err)
		}
		return records
	}
	update := func(owner string, subscription webpush.Subscription) PushSubscription {
		t.Helper()
		rec, err := store.UpdateSubscription(ctx, ownerType, owner, subscription)
		if err != nil {
			t.Fatal(err)
		}
		found, err := store.FindByEndpoint(ctx, subscription.Endpoint)
		if err != nil || found.ID != rec.ID || found.Endpoint != rec.Endpoint ||
			found.PublicKey != rec.PublicKey || found.AuthToken != rec.AuthToken ||
			found.ContentEncoding != rec.ContentEncoding || found.CreatedAt.IsZero() || found.UpdatedAt.IsZero() ||
			!found.CreatedAt.Equal(rec.CreatedAt) || !found.UpdatedAt.Equal(rec.UpdatedAt) {
			t.Fatalf("upsert did not persist the expected record: %v", err)
		}
		return rec
	}
	created := update(ownerA, sub)
	sub, _ = browserFor(t, sub.Endpoint)
	sub.ContentEncoding = webpush.EncodingAESGCM
	updated := update(ownerA, sub)
	countAfterUpdate := len(list(ownerA))
	if err := store.DeleteSubscription(ctx, ownerType, ownerB, sub.Endpoint); err != nil {
		t.Fatal(err)
	}
	if len(list(ownerA)) != 1 {
		t.Fatal("another owner deleted the subscription")
	}
	transferred := update(ownerB, sub)
	if transferred.ID == updated.ID {
		t.Fatal("transfer reused the previous owner's record")
	}
	a, b := len(list(ownerA)), len(list(ownerB))
	if err := store.DeleteSubscription(ctx, ownerType, ownerB, sub.Endpoint); err != nil {
		t.Fatal(err)
	}
	ownerID, err := strconv.Atoi(transferred.SubscribableID)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{
		"created_encoding": string(created.ToSubscription().ContentEncoding),
		"owns_true":        store.OwnsSubscription(ownerType, ownerA, created),
		"owns_false":       store.OwnsSubscription(ownerType, ownerB, created),
		"updated_same_id":  created.ID == updated.ID, "updated_encoding": string(updated.ContentEncoding),
		"count_after_update": countAfterUpdate, "user_a_count_after_transfer": a,
		"user_b_count_after_transfer": b, "transferred_owner_id": ownerID, "user_b_id": 2,
		"user_b_count_after_delete": len(list(ownerB)),
	}
}

func collectChannelEvents(events *[]map[string]any) []laravel.Listener {
	return []laravel.Listener{
		laravel.Listen(func(_ context.Context, e NotificationSent) error {
			*events = append(*events, map[string]any{"event": "NotificationSent", "endpoint": e.Subscription.Endpoint, "status": e.Report.StatusCode})
			return nil
		}),
		laravel.Listen(func(_ context.Context, e NotificationFailed) error {
			*events = append(*events, map[string]any{"event": "NotificationFailed", "endpoint": e.Subscription.Endpoint, "status": e.Report.StatusCode, "expired": e.Report.IsSubscriptionExpired()})
			return nil
		}),
	}
}

func channelEmpty(t *testing.T) map[string]any {
	fake := &Fake{}
	events := []map[string]any{}
	app := appFor(t, New(func(cfg *Config) { cfg.Sender = fake }), collectChannelEvents(&events)...)
	if err := notification.Send(app.Context(), notificationMessage{}, any(recipient{})); err != nil {
		t.Fatal(err)
	}
	reports, err := From(app.Context()).Send(app.Context(), Route{}, ChannelMessage{})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"report_count": len(reports), "http_requests": len(fake.Deliveries()), "events": events}
}

func channelOutcomes(t *testing.T) map[string]any {
	fake := NewFake(201, 404, 410, 500)
	store := &MemoryStore{}
	events := []map[string]any{}
	app := appFor(t, New(func(cfg *Config) { cfg.Sender, cfg.Store = fake, store }), collectChannelEvents(&events)...)
	ctx := app.Context()
	var routeRecords []PushSubscription
	for _, path := range []string{"ok", "not-found", "gone", "server-err"} {
		sub, _ := browserFor(t, "https://push.example.com/sub/"+path)
		record, err := store.UpdateSubscription(ctx, "user", "1", sub)
		if err != nil {
			t.Fatal(err)
		}
		routeRecords = append(routeRecords, record)
	}
	msg, err := FromMessage(webpush.NewMessage().Title("Alert"))
	if err != nil {
		t.Fatal(err)
	}
	reports, err := From(ctx).Send(ctx, FromRecords(routeRecords...), msg)
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != len(routeRecords) {
		t.Fatalf("got %d reports, want %d", len(reports), len(routeRecords))
	}
	calls := fake.Deliveries()
	if len(calls) != 1 || len(calls[0].Subscriptions) != len(routeRecords) {
		t.Fatal("did not send every subscription in one batch")
	}
	records, err := store.SubscriptionsFor(ctx, "user", "1")
	if err != nil {
		t.Fatal(err)
	}
	remaining := make([]string, len(records))
	for i, record := range records {
		remaining[i] = record.Endpoint
	}
	return map[string]any{
		"report_count": len(reports), "null_encoding_defaulted_to": string(calls[0].Subscriptions[0].ContentEncoding),
		"events": events, "remaining_endpoints": remaining,
	}
}

func channelDeclarative(t *testing.T) map[string]any {
	fake := &Fake{}
	events := []map[string]any{}
	app := appFor(t, New(func(cfg *Config) { cfg.Sender = fake }), collectChannelEvents(&events)...)
	ctx := app.Context()
	sub, _ := browserFor(t, "https://push.example.com/sub/decl")
	msg, err := FromDeclarativeMessage(webpush.NewDeclarativeMessage().Title("Alert").Navigate("https://example.com/alerts/1"))
	if err != nil {
		t.Fatal(err)
	}
	reports, err := From(ctx).Send(ctx, OneSubscription(sub), msg)
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.Deliveries()
	if len(calls) != 1 || len(calls[0].Subscriptions) != 1 {
		t.Fatal("expected one declarative push")
	}
	client, err := webpush.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	delivery := calls[0]
	req, err := client.PrepareRequest(ctx, delivery.Subscriptions[0], delivery.Message.Body, &delivery.Message.Options, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer req.Body.Close()
	if _, err := io.Copy(io.Discard, req.Body); err != nil {
		t.Fatal(err)
	}
	if _, err := FromDeclarativeMessage(webpush.NewDeclarativeMessage()); !errors.Is(err, webpush.ErrTitleRequired) {
		t.Fatalf("invalid declarative builder error = %v", err)
	}
	return map[string]any{
		"report_count": len(reports), "content_type": req.Header.Get("Content-Type"),
		"content_encoding": req.Header.Get("Content-Encoding"), "events": events,
	}
}

func TestStorageConnectionSelection(t *testing.T) {
	cfg := laraveltest.Config()
	cfg.Database.Default = "default"
	dir := t.TempDir()
	cfg.Database.Connections = map[string]config.Connection{
		"default": {URL: "sqlite:" + filepath.Join(dir, "default.db")},
		"push":    {URL: "sqlite:" + filepath.Join(dir, "push.db")},
	}
	for _, override := range []string{"", "push"} {
		env := config.NewEnv(map[string]string{"WEBPUSH_DB_CONNECTION": override})
		app, err := laravel.New(laravel.Options{
			Config: cfg, Env: env, Drivers: []db.Driver{sqlite.Driver}, Packages: []laravel.Package{New()},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = app.Close() })
		ctx := app.Context(t.Context())
		for _, name := range []string{"default", "push"} {
			conn := db.Connection(ctx, name)
			exists, err := db.From(conn).Schema().HasTable(conn, DefaultTableName)
			if err != nil {
				t.Fatal(err)
			}
			if !exists {
				if err := Migration(DefaultTableName).Run(conn); err != nil {
					t.Fatal(err)
				}
			}
		}
		endpoint := sampleEndpoint + "/write-" + override
		if _, err := From(ctx).Store().UpdateSubscription(ctx, "user", "1", webpush.Subscription{Endpoint: endpoint}); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"default", "push"} {
			conn := db.Connection(ctx, name)
			count, err := db.Table(DefaultTableName).WhereEq("endpoint", endpoint).Count(conn)
			want := 0
			if override == name || override == "" && name == "default" {
				want = 1
			}
			if err != nil || count != want {
				t.Fatalf("override %q: connection %q has %d rows, want %d: %v", override, name, count, want, err)
			}
		}
	}
}
