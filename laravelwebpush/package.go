package laravelwebpush

import (
	"fmt"
	"slices"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

// Package installs the laravel-notification-channels/webpush WebPushServiceProvider equivalents.
type Package struct {
	configure []func(*Config)
}

// New creates the laravel-notification-channels/webpush package. Callbacks override environment defaults.
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: slices.Clone(configure)}
}

// Register installs the service, channel, command, and optional migration from
// laravel-notification-channels/webpush WebPushServiceProvider.
func (p *Package) Register(app *laravel.Registrar) error {
	cfg, err := readConfig(app.Env())
	if err != nil {
		return err
	}
	for _, change := range p.configure {
		if change != nil {
			change(&cfg)
		}
	}
	appCfg := app.Config()
	if cfg.VAPIDSubject == "" {
		cfg.VAPIDSubject = appCfg.App.URL
	}
	store, err := NewSubscriptionStore(cfg.TableName)
	if err != nil {
		return err
	}
	database := appCfg.Database.Connection
	if appCfg.Database.Default != "" {
		database = appCfg.Database.Connections[appCfg.Database.Default]
	}
	if cfg.DatabaseConnection != "" {
		var ok bool
		database, ok = appCfg.Database.Connections[cfg.DatabaseConnection]
		if !ok {
			return fmt.Errorf("%w: WEBPUSH_DB_CONNECTION is not configured", ErrInvalidConfig)
		}
		store.connection = cfg.DatabaseConnection
	}
	deleter := cfg.Store
	databaseConfigured := database.URL != "" || database.WriteURL != ""
	if deleter == nil && databaseConfigured {
		deleter = store
	}
	if cfg.ReportHandler == nil {
		cfg.ReportHandler = DefaultReportHandler{Store: deleter}
	}
	svc, err := buildService(cfg, appCfg.App.Env)
	if err != nil {
		return err
	}
	svc.store = store
	svc.verifier, _ = cfg.Store.(SubscriptionVerifier)
	if svc.verifier == nil && databaseConfigured {
		svc.verifier = store
	}
	app.Services(svc)
	app.NotificationChannels(Channel)
	app.Commands(&VapidKeysGenerateCommand{})
	if cfg.RegisterMigrations {
		app.Migrations(Migration(cfg.TableName))
	}
	return nil
}

func buildService(cfg Config, env config.Environment) (*Service, error) {
	if cfg.AutomaticPadding < 0 || cfg.AutomaticPadding > webpush.MaxPayloadLength ||
		cfg.Timeout <= 0 || cfg.ConnectTimeout <= 0 || cfg.MaxResponseBytes <= 0 {
		return nil, ErrInvalidConfig
	}
	if env != config.Testing {
		fake, ok := cfg.Sender.(interface{ IsWebPushTestFake() bool })
		if ok && fake.IsWebPushTestFake() || cfg.Client != nil && cfg.Client.IsWebPushTestFake() {
			return nil, fmt.Errorf("%w: Web Push test senders require APP_ENV=testing", ErrInvalidConfig)
		}
	}
	svc := &Service{cfg: cfg.summary(), client: cfg.Client, sender: cfg.Sender, handler: cfg.ReportHandler}
	if cfg.VAPIDPEMFile == "" && (cfg.VAPIDPublicKey != "") != (cfg.VAPIDPrivateKey != "") {
		return nil, fmt.Errorf("%w: configure both VAPID keys", ErrInvalidConfig)
	}
	if cfg.VAPIDPEMFile == "" && cfg.VAPIDPublicKey == "" {
		if env == config.Production {
			return nil, ErrNotConfigured
		}
		if svc.sender == nil && svc.client != nil {
			svc.sender = clientSender{client: svc.client}
		}
		return svc, nil
	}
	auth := webpush.VAPIDConfig{
		Subject: cfg.VAPIDSubject, PublicKey: cfg.VAPIDPublicKey, PrivateKey: cfg.VAPIDPrivateKey, PEMFile: cfg.VAPIDPEMFile,
	}
	if svc.client == nil {
		client, err := webpush.NewClient(
			webpush.WithVAPID(auth), webpush.WithAutomaticPadding(cfg.AutomaticPadding),
			webpush.WithReuseVAPIDHeaders(cfg.ReuseVAPIDHeaders), webpush.WithTimeout(cfg.Timeout),
			webpush.WithConnectTimeout(cfg.ConnectTimeout), webpush.WithMaxResponseBytes(cfg.MaxResponseBytes),
		)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidConfig, err)
		}
		svc.client = client
		if svc.sender == nil {
			svc.sender = clientSender{client: client}
		}
	} else {
		client, err := svc.client.WithVAPIDIdentity(auth)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidConfig, err)
		}
		svc.client = client
		if svc.sender == nil {
			svc.sender = clientSender{client: client}
		}
	}
	return svc, nil
}
