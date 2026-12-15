package laravelwebpush

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	"go.laravel.com/config"
)

// DefaultTableName is the push_subscriptions table from laravel-notification-channels/webpush.
const DefaultTableName = "push_subscriptions"

var tableIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// Config holds laravel-notification-channels/webpush settings. New reads the
// environment before applying configure callbacks.
type Config struct {
	// VAPIDSubject sets the PHP webpush.vapid.subject setting.
	VAPIDSubject string
	// VAPIDPublicKey sets the PHP webpush.vapid.public_key setting.
	VAPIDPublicKey string
	// VAPIDPrivateKey sets the PHP webpush.vapid.private_key setting.
	VAPIDPrivateKey string
	// VAPIDPEMFile sets the PHP webpush.vapid.pem_file setting.
	VAPIDPEMFile string
	// TableName sets the PHP webpush.table_name setting.
	TableName string
	// DatabaseConnection sets the PHP webpush.database_connection setting.
	DatabaseConnection string
	// AutomaticPadding sets the PHP webpush.automatic_padding setting in bytes.
	AutomaticPadding int
	// ReuseVAPIDHeaders configures the PHP WebPush::setReuseVAPIDHeaders() behavior.
	ReuseVAPIDHeaders bool
	// Timeout configures the overall request timeout from PHP webpush.client_options.
	Timeout time.Duration
	// ConnectTimeout configures the connection timeout from PHP webpush.client_options.
	ConnectTimeout time.Duration
	// MaxResponseBytes bounds the response body available through the PHP MessageSentReport equivalent.
	MaxResponseBytes int
	// Client provides the equivalent of the PHP WebPushServiceProvider client singleton.
	Client *webpush.Client
	// Sender overrides the equivalent of the PHP WebPush::flush delivery operation.
	Sender Sender
	// ReportHandler overrides the equivalent of the PHP ReportHandlerInterface binding.
	ReportHandler ReportHandler
	// Store overrides storage used by the PHP ReportHandler and HasPushSubscriptions equivalents.
	Store SubscriptionDeleter
	// RegisterMigrations registers the Go equivalent of the PHP push_subscriptions migration.
	RegisterMigrations bool
}

func readConfig(env *config.Env) (Config, error) {
	cfg := Config{
		TableName: DefaultTableName, AutomaticPadding: webpush.MaxCompatibilityPayloadLength,
		ReuseVAPIDHeaders: true, RegisterMigrations: true, Timeout: webpush.DefaultTimeout,
		ConnectTimeout: webpush.DefaultConnectTimeout, MaxResponseBytes: webpush.DefaultMaxResponseBytes,
	}
	for _, entry := range []struct {
		name string
		dest *string
	}{
		{"VAPID_SUBJECT", &cfg.VAPIDSubject}, {"VAPID_PUBLIC_KEY", &cfg.VAPIDPublicKey},
		{"VAPID_PRIVATE_KEY", &cfg.VAPIDPrivateKey}, {"VAPID_PEM_FILE", &cfg.VAPIDPEMFile},
		{"WEBPUSH_DB_TABLE", &cfg.TableName}, {"WEBPUSH_DB_CONNECTION", &cfg.DatabaseConnection},
	} {
		if raw, ok := env.Lookup(entry.name); ok {
			*entry.dest = raw
		}
	}
	if raw, ok := env.Lookup("WEBPUSH_AUTOMATIC_PADDING"); ok {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "true":
			cfg.AutomaticPadding = webpush.MaxCompatibilityPayloadLength
		case "false":
			cfg.AutomaticPadding = 0
		default:
			n, err := strconv.Atoi(strings.TrimSpace(raw))
			if err != nil || n < 0 || n > webpush.MaxPayloadLength {
				return Config{}, fmt.Errorf("%w: WEBPUSH_AUTOMATIC_PADDING must be true, false, or 0..%d", ErrInvalidConfig, webpush.MaxPayloadLength)
			}
			cfg.AutomaticPadding = n
		}
	}
	for _, entry := range []struct {
		name string
		dest *time.Duration
	}{
		{"WEBPUSH_TIMEOUT", &cfg.Timeout}, {"WEBPUSH_CONNECT_TIMEOUT", &cfg.ConnectTimeout},
	} {
		if raw, ok := env.Lookup(entry.name); ok {
			raw = strings.TrimSpace(raw)
			if _, err := strconv.ParseInt(raw, 10, 64); err == nil {
				raw += "s"
			}
			d, err := time.ParseDuration(raw)
			if err != nil || d <= 0 {
				return Config{}, fmt.Errorf("%w: %s must be a positive duration", ErrInvalidConfig, entry.name)
			}
			*entry.dest = d
		}
	}
	if raw, ok := env.Lookup("WEBPUSH_MAX_RESPONSE_BYTES"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("%w: WEBPUSH_MAX_RESPONSE_BYTES must be positive", ErrInvalidConfig)
		}
		cfg.MaxResponseBytes = n
	}
	return cfg, nil
}

func (c Config) summary() Config {
	return Config{
		TableName: c.TableName, DatabaseConnection: c.DatabaseConnection,
		AutomaticPadding: c.AutomaticPadding, ReuseVAPIDHeaders: c.ReuseVAPIDHeaders,
		Timeout: c.Timeout, ConnectTimeout: c.ConnectTimeout, MaxResponseBytes: c.MaxResponseBytes,
		RegisterMigrations: c.RegisterMigrations,
	}
}

// String summarizes laravel-notification-channels/webpush settings with VAPID credentials redacted.
func (c Config) String() string {
	return fmt.Sprintf("laravelwebpush.Config{AutomaticPadding:%d ReuseVAPIDHeaders:%t Timeout:%s ConnectTimeout:%s MaxResponseBytes:%d RegisterMigrations:%t}",
		c.AutomaticPadding, c.ReuseVAPIDHeaders, c.Timeout, c.ConnectTimeout, c.MaxResponseBytes, c.RegisterMigrations)
}

// GoString redacts laravel-notification-channels/webpush settings in Go syntax.
func (c Config) GoString() string { return c.String() }

// Format redacts laravel-notification-channels/webpush settings across formatting verbs.
func (c Config) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, c.String()) }

// LogValue redacts laravel-notification-channels/webpush settings in structured logs.
func (c Config) LogValue() slog.Value { return slog.StringValue(c.String()) }

// MarshalText redacts laravel-notification-channels/webpush settings in text.
func (c Config) MarshalText() ([]byte, error) { return []byte(c.String()), nil }

// MarshalJSON redacts laravel-notification-channels/webpush settings in diagnostic JSON.
func (c Config) MarshalJSON() ([]byte, error) { return json.Marshal(c.String()) }
