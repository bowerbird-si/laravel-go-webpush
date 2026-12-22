package laravelwebpush

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/notification"
)

const sampleSubject = "mailto:notifications@example.com"
const sampleEndpoint = "https://push.example.com/sub/synthetic"

type recipient struct{ route Route }

func (r recipient) WebPushRoute() Route { return r.route }

type notificationMessage struct{ message ChannelMessage }

func (n notificationMessage) Messages(context.Context, any) (notification.Messages, error) {
	return notification.Messages{Channels: []any{n.message}}, nil
}

func appFor(t *testing.T, p *Package, listeners ...laravel.Listener) *laraveltest.Client {
	t.Helper()
	return laraveltest.New(t, laravel.Options{
		Config: laraveltest.Config(), Env: config.NewEnv(nil), Packages: []laravel.Package{p}, Listeners: listeners,
	})
}

func keysFor(t *testing.T) webpush.VAPIDKeyPair {
	t.Helper()
	keys, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func browserFor(t *testing.T, endpoint string) (webpush.Subscription, *ecdh.PrivateKey) {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return webpush.Subscription{
		Endpoint: endpoint, PublicKey: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		AuthToken: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 16)),
	}, key
}

func TestPackageRegister(t *testing.T) {
	app := appFor(t, New())
	svc := From(app.Context())
	if cfg := svc.Config(); cfg.TableName != DefaultTableName || cfg.AutomaticPadding != 2820 || !cfg.ReuseVAPIDHeaders ||
		cfg.Timeout != 30*time.Second || cfg.ConnectTimeout != 10*time.Second ||
		cfg.MaxResponseBytes != 65536 || !cfg.RegisterMigrations || cfg.DatabaseConnection != "" {
		t.Fatalf("unexpected defaults: %v", cfg)
	}
	if _, err := svc.Client(); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("unconfigured client error = %v", err)
	}
	if _, ok := TryFrom(t.Context()); ok {
		t.Fatal("found service without Laravel context")
	}
	if err := sendNotification(t.Context(), OneSubscription(webpush.Subscription{Endpoint: sampleEndpoint}), ChannelMessage{}); !errors.Is(err, ErrNoApplicationContext) {
		t.Fatalf("missing application error = %v", err)
	}

	for _, test := range []struct {
		padding string
		want    int
		invalid bool
	}{
		{"true", 2820, false}, {"false", 0, false}, {"256", 256, false}, {"4078", 4078, false},
		{"-1", 0, true}, {"4079", 0, true}, {"invalid", 0, true},
	} {
		t.Run(test.padding, func(t *testing.T) {
			keys := keysFor(t)
			env := config.NewEnv(map[string]string{
				"VAPID_SUBJECT": sampleSubject, "VAPID_PUBLIC_KEY": keys.PublicKey, "VAPID_PRIVATE_KEY": keys.PrivateKey,
				"WEBPUSH_DB_TABLE": "browser_push", "WEBPUSH_AUTOMATIC_PADDING": test.padding,
				"WEBPUSH_TIMEOUT": "45s", "WEBPUSH_CONNECT_TIMEOUT": "4", "WEBPUSH_MAX_RESPONSE_BYTES": "2048",
			})
			app, err := laravel.New(laravel.Options{Config: laraveltest.Config(), Env: env, Packages: []laravel.Package{New()}})
			if test.invalid {
				if !errors.Is(err, ErrInvalidConfig) {
					t.Fatalf("invalid padding error = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			svc := From(app.Context(t.Context()))
			cfg := svc.Config()
			client, err := svc.Client()
			if err != nil {
				t.Fatal(err)
			}
			if cfg.TableName != "browser_push" || cfg.AutomaticPadding != test.want || client.AutomaticPadding() != test.want ||
				cfg.Timeout != 45*time.Second || cfg.ConnectTimeout != 4*time.Second || cfg.MaxResponseBytes != 2048 || !client.ReuseVAPIDHeaders() {
				t.Fatalf("environment values were not applied: %v", cfg)
			}
		})
	}
}

func TestProductionConfiguration(t *testing.T) {
	cfg := laraveltest.Config()
	cfg.App.Env = config.Production
	keys := keysFor(t)
	for _, test := range []struct {
		name string
		pkg  *Package
		want error
	}{
		{"missing_keys", New(), ErrNotConfigured},
		{"missing_private_key", New(func(cfg *Config) { cfg.VAPIDPublicKey = keys.PublicKey }), ErrInvalidConfig},
		{"missing_public_key", New(func(cfg *Config) { cfg.VAPIDPrivateKey = keys.PrivateKey }), ErrInvalidConfig},
		{"fake", New(func(cfg *Config) { cfg.Sender = &Fake{} }), ErrInvalidConfig},
		{"invalid_table", New(func(cfg *Config) { cfg.TableName = "push_subscriptions;invalid" }), ErrInvalidTableName},
		{"valid", New(func(cfg *Config) {
			cfg.VAPIDSubject, cfg.VAPIDPublicKey, cfg.VAPIDPrivateKey = sampleSubject, keys.PublicKey, keys.PrivateKey
		}), nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := config.NewEnv(nil)
			if test.name == "fake" {
				env = config.NewEnv(map[string]string{"VAPID_SUBJECT": sampleSubject, "VAPID_PUBLIC_KEY": keys.PublicKey, "VAPID_PRIVATE_KEY": keys.PrivateKey})
			}
			app, err := laravel.New(laravel.Options{Config: cfg, Env: env, Packages: []laravel.Package{test.pkg}})
			if !errors.Is(err, test.want) {
				t.Fatalf("registration error = %v, want %v", err, test.want)
			}
			if app != nil {
				app.Close()
			}
		})
	}
}

func TestPackagePEMFile(t *testing.T) {
	signingKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalECPrivateKey(signingKey)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "synthetic.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := laraveltest.Config()
	cfg.App.Env = config.Production
	app, err := laravel.New(laravel.Options{
		Config: cfg, Env: config.NewEnv(map[string]string{"VAPID_SUBJECT": sampleSubject, "VAPID_PEM_FILE": path}),
		Packages: []laravel.Package{New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if _, err := From(app.Context(t.Context())).Client(); err != nil {
		t.Fatal(err)
	}
}

func TestChannelSendAndQueue(t *testing.T) {
	var (
		calls       atomic.Int64
		events      atomic.Int64
		keys        = keysFor(t)
		constAppURL = "https://app.example.com"
	)
	sub, browser := browserFor(t, "")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "vapid t=")
		token, _, _ := strings.Cut(auth, ", k=")
		key, _ := base64.RawURLEncoding.DecodeString(keys.PublicKey)
		claims, err := webpush.VerifyVAPIDJWT(token, key, "https://"+r.Host, time.Now())
		if err != nil || claims.Sub != constAppURL {
			t.Errorf("VAPID APP_URL fallback failed: %v", err)
		}
		wire, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		payload, err := webpush.Decrypt(wire, browser, sub.AuthToken, webpush.EncodingAES128GCM, nil, nil)
		if err != nil || !bytes.Equal(payload, []byte(`{"title":"Update"}`)) {
			t.Errorf("unexpected delivered payload: %v", err)
		}
		if r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") != "3600" {
			t.Error("delivery headers lost options or encoding")
		}
		if call == 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	sub.Endpoint = server.URL + "/sub/queued"
	client, err := webpush.NewClient(webpush.WithLoopbackTesting(server.Client()))
	if err != nil {
		t.Fatal(err)
	}
	cfg := laraveltest.Config()
	cfg.App.URL = constAppURL
	app := laraveltest.New(t, laravel.Options{
		Config:   cfg,
		Env:      config.NewEnv(map[string]string{"VAPID_PUBLIC_KEY": keys.PublicKey, "VAPID_PRIVATE_KEY": keys.PrivateKey}),
		Packages: []laravel.Package{New(func(cfg *Config) { cfg.Client = client })},
		Listeners: []laravel.Listener{
			laravel.Listen(func(_ context.Context, e NotificationSent) error {
				if e.Subscription != channelSubscription(sub) || e.Report.StatusCode != 201 {
					t.Error("event subscription or status did not match delivered push")
				}
				events.Add(1)
				return nil
			}),
			laravel.Listen(func(_ context.Context, e NotificationFailed) error {
				if e.Subscription != channelSubscription(sub) || e.Report.StatusCode != 500 {
					t.Error("event subscription or status did not match failed push")
				}
				events.Add(1)
				return nil
			}),
		},
	})
	msg, err := FromMessage(webpush.NewMessage().Title("Update").WithOptions(webpush.SendOptions{TTL: new(3600)}))
	if err != nil {
		t.Fatal(err)
	}
	n := notificationMessage{msg}
	if err := notification.Send(app.Context(), n, any(recipient{OneSubscription(sub)})); err != nil {
		t.Fatal(err)
	}
	if err := notification.Queue(app.Context(), n, any(recipient{OneSubscription(sub)})); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || events.Load() != 2 {
		t.Fatalf("want two requests and events, got %d requests and %d events", calls.Load(), events.Load())
	}
	invalid := notificationMessage{ChannelMessage{Options: webpush.SendOptions{TTL: new(-1)}}}
	if err := notification.Queue(app.Context(), invalid, any(recipient{OneSubscription(sub)})); !errors.Is(err, webpush.ErrInvalidTTL) {
		t.Fatalf("queued invalid notification: %v", err)
	}
}

type lifecycleStore interface {
	SubscriptionDeleter
	SubscriptionsFor(context.Context, string, string) ([]PushSubscription, error)
	FindByEndpoint(context.Context, string) (*PushSubscription, error)
	UpdateSubscription(context.Context, string, string, webpush.Subscription) (PushSubscription, error)
	OwnsSubscription(string, string, PushSubscription) bool
	DeleteSubscription(context.Context, string, string, string) error
}

func TestSubscriptionStores(t *testing.T) {
	cfg := laraveltest.Config()
	cfg.Database.Connections = map[string]config.Connection{"push": {URL: "sqlite::memory:"}}
	app, err := laravel.New(laravel.Options{
		Config: cfg, Drivers: []db.Driver{sqlite.Driver}, Packages: []laravel.Package{New()},
		Env: config.NewEnv(map[string]string{"WEBPUSH_DB_CONNECTION": "push", "WEBPUSH_DB_TABLE": "browser_push"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	consoleOut := console.New(nil, io.Discard, io.Discard)
	if err := app.Call(t.Context(), consoleOut, "migrate", "--database=push"); err != nil {
		t.Fatal(err)
	}
	ctx := app.Context(t.Context())
	for name, store := range map[string]lifecycleStore{"sqlite": From(ctx).Store(), "memory": &MemoryStore{}} {
		t.Run(name, func(t *testing.T) {
			sub := webpush.Subscription{Endpoint: sampleEndpoint + strings.Repeat("x", webpush.MaxEndpointLength-len(sampleEndpoint))}
			tooLong := sub
			tooLong.Endpoint += "x"
			if _, err := store.UpdateSubscription(ctx, "user", "1", tooLong); !errors.Is(err, webpush.ErrInvalidEndpoint) {
				t.Fatalf("overlong endpoint error = %v", err)
			}
			got := subscriptionLifecycle(t, ctx, store, sub)
			if got["updated_same_id"] != true || got["user_b_count_after_delete"] != 0 {
				t.Fatalf("unexpected lifecycle: %v", got)
			}
			if _, err := store.FindByEndpoint(ctx, sub.Endpoint); !errors.Is(err, ErrSubscriptionNotFound) {
				t.Fatalf("missing endpoint error = %v", err)
			}
		})
	}

	// Named transactions must reuse the connection instead of taking a new write lock.
	txErr := errors.New("roll back")
	sub := webpush.Subscription{Endpoint: sampleEndpoint}
	if err := db.Transaction(db.Connection(ctx, "push"), func(tx context.Context) error {
		if _, err := From(ctx).Store().UpdateSubscription(tx, "user", "1", sub); err != nil {
			return err
		}
		return txErr
	}); !errors.Is(err, txErr) {
		t.Fatalf("named connection transaction = %v", err)
	}
	if _, err := From(ctx).Store().FindByEndpoint(ctx, sub.Endpoint); !errors.Is(err, ErrSubscriptionNotFound) {
		t.Fatalf("rolled back insert survived: %v", err)
	}
}

func TestDisabledMigration(t *testing.T) {
	t.Parallel()
	cfg := laraveltest.Config()
	cfg.Database.URL = "sqlite::memory:"
	app, err := laravel.New(laravel.Options{
		Config: cfg, Env: config.NewEnv(nil), Drivers: []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{New(func(cfg *Config) { cfg.RegisterMigrations = false })},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if err := app.Call(t.Context(), console.New(nil, io.Discard, io.Discard), "migrate"); err != nil {
		t.Fatal(err)
	}
	if From(app.Context(t.Context())).Config().RegisterMigrations {
		t.Fatal("registration ignored callback")
	}
	if exists, err := db.From(app.Context(t.Context())).Schema().HasTable(app.Context(t.Context()), DefaultTableName); err != nil || exists {
		t.Fatalf("disabled migration created a table: %t, %v", exists, err)
	}
}

func TestVapidKeysGenerateCommand(t *testing.T) {
	for _, production := range []bool{false, true} {
		t.Run(fmt.Sprint(production), func(t *testing.T) {
			cfg := laraveltest.Config()
			pkg := New()
			if production {
				cfg.App.Env = config.Production
				keys := keysFor(t)
				pkg = New(func(c *Config) {
					c.VAPIDSubject, c.VAPIDPublicKey, c.VAPIDPrivateKey = sampleSubject, keys.PublicKey, keys.PrivateKey
				})
			}
			app, err := laravel.New(laravel.Options{Config: cfg, Env: config.NewEnv(nil), Packages: []laravel.Package{pkg}})
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			path := filepath.Join(t.TempDir(), ".env")
			var out bytes.Buffer
			run := func(flags ...string) error {
				out.Reset()
				args := append([]string{"webpush:vapid", "-env", path}, flags...)
				return app.Call(t.Context(), console.New(nil, &out, io.Discard), args...)
			}
			if err := run("-show"); err != nil {
				t.Fatal(err)
			}
			verifyEnvKeys(t, out.String())
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("-show wrote environment file")
			}
			if err := run(); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			verifyEnvKeys(t, string(data))
			original := append([]byte("DEMO_SETTING=unchanged\n\n"), data...)
			if err := os.WriteFile(path, original, 0644); err != nil {
				t.Fatal(err)
			}
			if production {
				if err := run(); err == nil {
					t.Fatal("production overwrite succeeded without -force")
				}
				data, err = os.ReadFile(path)
				if err != nil || !bytes.Equal(data, original) {
					t.Fatalf("production guard changed the file: %v", err)
				}
				err = run("-force")
			} else {
				err = run()
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err = os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != 0600 || bytes.Equal(original, data) || !bytes.HasPrefix(data, []byte("DEMO_SETTING=unchanged\n\n")) {
				t.Fatalf("unexpected atomic dotenv update or mode: %v", err)
			}
			verifyEnvKeys(t, string(data))
		})
	}
}

func verifyEnvKeys(t *testing.T, data string) {
	t.Helper()
	if strings.Count(data, "VAPID_PUBLIC_KEY=") != 1 || strings.Count(data, "VAPID_PRIVATE_KEY=") != 1 {
		t.Fatal("expected one assignment of each VAPID key")
	}
	cfg := webpush.VAPIDConfig{Subject: sampleSubject}
	for line := range strings.SplitSeq(data, "\n") {
		if value, ok := strings.CutPrefix(line, "VAPID_PUBLIC_KEY="); ok {
			cfg.PublicKey = value
		}
		if value, ok := strings.CutPrefix(line, "VAPID_PRIVATE_KEY="); ok {
			cfg.PrivateKey = value
		}
	}
	if _, err := webpush.ValidateVAPID(cfg); err != nil {
		t.Fatal(err)
	}
}

func TestAdapterRedaction(t *testing.T) {
	sub := webpush.Subscription{Endpoint: sampleEndpoint + "-private-path", PublicKey: "browser-public-key-marker", AuthToken: "browser-auth-token-marker"}
	route := OneSubscription(sub)
	cfg := Config{VAPIDSubject: sampleSubject, VAPIDPublicKey: "vapid-public-marker", VAPIDPrivateKey: "vapid-private-marker", VAPIDPEMFile: "/secret/vapid.pem"}
	svc := &Service{cfg: cfg}
	record := subscriptionRecord(1, "type", "owner-id-marker", sub, time.Now(), time.Now())
	msg := ChannelMessage{Body: []byte("message-body-marker")}
	report := webpush.MessageSentReport{StatusCode: 404, ResponseBody: []byte("response-body-marker")}
	fake := &Fake{}
	if _, err := fake.Send(t.Context(), []webpush.Subscription{sub}, msg.Body, msg.Options); err != nil {
		t.Fatal(err)
	}
	store := &MemoryStore{rows: map[string]PushSubscription{sub.Endpoint: record}}
	cfg.Store, cfg.Sender = store, fake
	svc.cfg, svc.sender, svc.verifier = cfg, fake, store
	for _, v := range []any{cfg, svc, route, record, NotificationSent{report, sub, msg}, NotificationFailed{report, sub, msg}, store, fake} {
		var logged bytes.Buffer
		slog.New(slog.NewJSONHandler(&logged, nil)).Info("diagnostics", "value", v)
		js, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		output := fmt.Sprintf("%v %+v %#v %s", v, v, v, v) + logged.String() + string(js)
		if m, ok := v.(interface{ MarshalText() ([]byte, error) }); ok {
			txt, err := m.MarshalText()
			if err != nil {
				t.Fatal(err)
			}
			output += string(txt)
		}
		for _, secret := range []string{
			"private-path", sub.PublicKey, sub.AuthToken, cfg.VAPIDSubject, cfg.VAPIDPublicKey,
			cfg.VAPIDPrivateKey, cfg.VAPIDPEMFile, record.SubscribableID, "message-body-marker", "response-body-marker",
		} {
			encoded, err := json.Marshal([]byte(secret))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(output, secret) || strings.Contains(output, string(encoded[1:len(encoded)-1])) {
				t.Fatalf("%T leaked sensitive data", v)
			}
		}
	}
	for i, original := range []Route{{}, route, Subscriptions(sub, sub), FromRecords(record)} {
		j, err := original.MarshalQueueJSON()
		if err != nil {
			t.Fatal(err)
		}
		var decoded Route
		if err := decoded.UnmarshalQueueJSON(j); err != nil || decoded != original ||
			!slices.Equal(decoded.Subscriptions(), original.Subscriptions()) {
			t.Fatalf("route %d failed private JSON round trip: %v", i, err)
		}
	}
}

func TestConcurrentVAPIDProvisioning(t *testing.T) {
	cfg := laraveltest.Config()
	cfg.App.Env = config.Production
	keys := keysFor(t)
	app, err := laravel.New(laravel.Options{
		Config: cfg, Env: config.NewEnv(nil),
		Packages: []laravel.Package{New(func(cfg *Config) {
			cfg.VAPIDSubject, cfg.VAPIDPublicKey, cfg.VAPIDPrivateKey = sampleSubject, keys.PublicKey, keys.PrivateKey
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()

	path := filepath.Join(t.TempDir(), ".env")
	ctx := app.Context(t.Context())
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			cmd := &VapidKeysGenerateCommand{envPath: path}
			results <- cmd.Run(ctx, console.New(nil, io.Discard, io.Discard))
		}()
	}
	close(start)
	succeeded := 0
	for range 2 {
		if err := <-results; err == nil {
			succeeded++
		} else if err.Error() != "laravelwebpush: existing VAPID keys were preserved" {
			t.Fatalf("unexpected provisioning error: %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("got %d writes, want one", succeeded)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	verifyEnvKeys(t, string(data))
	if _, err := os.Stat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("provisioning left a lock file: %v", err)
	}
}
