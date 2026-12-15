package laravelwebpush

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	laravel "go.laravel.com"
)

// Sender sends a batch as minishlink/web-push WebPush::flush does. Reports
// identify each attempted subscription by its endpoint.
type Sender interface {
	Send(ctx context.Context, subs []webpush.Subscription, payload []byte, opts webpush.SendOptions) ([]webpush.MessageSentReport, error)
}

type clientSender struct {
	client *webpush.Client
}

func (s clientSender) Send(ctx context.Context, subs []webpush.Subscription, payload []byte, opts webpush.SendOptions) ([]webpush.MessageSentReport, error) {
	return s.client.SendBatch(ctx, subs, payload, &opts, nil)
}

// Service holds the Laravel equivalent of the laravel-notification-channels/webpush
// WebPushServiceProvider singleton. Retrieve it with From or TryFrom.
type Service struct {
	client  *webpush.Client
	sender  Sender
	store   *SubscriptionStore
	handler ReportHandler
	cfg     Config
}

// From returns the laravel-notification-channels/webpush service from ctx, panicking if missing.
func From(ctx context.Context) *Service { return laravel.ServicesOf[*Service](ctx) }

// TryFrom looks up the laravel-notification-channels/webpush service if installed.
func TryFrom(ctx context.Context) (svc *Service, ok bool) {
	if ctx == nil {
		return nil, false
	}
	defer func() {
		if recover() != nil {
			svc, ok = nil, false
		}
	}()
	svc = From(ctx)
	return svc, svc != nil
}

// Client returns the minishlink/web-push client, or ErrNotConfigured when absent.
func (s *Service) Client() (*webpush.Client, error) {
	if s == nil || s.client == nil {
		return nil, ErrNotConfigured
	}
	return s.client, nil
}

// Store returns the laravel-notification-channels/webpush PushSubscription repository.
func (s *Service) Store() *SubscriptionStore { return s.store }

// Config returns a credential-free summary of the laravel-notification-channels/webpush settings.
func (s *Service) Config() Config { return s.cfg }

// Send delivers and handles reports as laravel-notification-channels/webpush
// WebPushChannel::send does. Remote HTTP and transport failures are represented
// by reports. Local validation, sender, and report-handler failures return an error.
func (s *Service) Send(ctx context.Context, route Route, msg webpush.PayloadMessage) ([]webpush.MessageSentReport, error) {
	if route.IsZero() {
		return nil, nil
	}
	if s == nil || s.sender == nil {
		return nil, ErrNotConfigured
	}
	if msg == nil {
		return nil, webpush.ErrMessageValidationFailed
	}
	if err := msg.Validate(); err != nil {
		return nil, err
	}
	payload, err := msg.Payload()
	if err != nil {
		return nil, webpush.ErrMessageValidationFailed
	}
	if len(payload) > webpush.MaxPayloadLength {
		return nil, webpush.ErrPayloadTooLarge
	}
	opts := msg.SendOptions()
	if err := opts.Validate(); err != nil {
		return nil, err
	}

	subs := route.Subscriptions()
	byEndpoint := make(map[string]webpush.Subscription, len(subs))
	for i, sub := range subs {
		sub = channelSubscription(sub)
		subs[i] = sub
		if _, exists := byEndpoint[sub.Endpoint]; !exists {
			byEndpoint[sub.Endpoint] = sub
		}
	}
	reports, firstErr := s.sender.Send(ctx, subs, payload, opts)
	for _, report := range reports {
		if sub, ok := byEndpoint[report.Endpoint]; ok {
			if err := s.handler.HandleReport(ctx, report, sub, msg); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return reports, firstErr
}

// String gives the readiness of the laravel-notification-channels/webpush service.
func (s Service) String() string {
	return fmt.Sprintf("laravelwebpush.Service{Ready:%t}", s.sender != nil)
}

// GoString redacts the laravel-notification-channels/webpush service in Go syntax.
func (s Service) GoString() string { return s.String() }

// Format redacts the laravel-notification-channels/webpush service across formatting verbs.
func (s Service) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, s.String()) }

// LogValue gives the readiness of the laravel-notification-channels/webpush service.
func (s Service) LogValue() slog.Value { return slog.StringValue(s.String()) }
