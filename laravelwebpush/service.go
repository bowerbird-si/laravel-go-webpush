package laravelwebpush

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	laravel "go.laravel.com"
)

// Sender sends a batch as minishlink/web-push WebPush::flush does. Reports
// identify each attempted subscription by its endpoint.
type Sender interface {
	// Send delivers the batch as PHP WebPush::flush does.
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
	client   *webpush.Client
	sender   Sender
	store    *SubscriptionStore
	verifier SubscriptionVerifier
	handler  ReportHandler
	cfg      Config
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
	if err := webpush.ValidateMessage(msg); err != nil {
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

	entries := route.entries()
	if _, isClient := s.sender.(clientSender); isClient && s.verifier != nil {
		hasBound := false
		for _, entry := range entries {
			if entry.RecordID > 0 {
				hasBound = true
				break
			}
		}
		if hasBound {
			return s.sendBoundSequentially(ctx, entries, payload, opts, msg)
		}
	}

	subs := make([]webpush.Subscription, 0, len(entries))
	type attempt struct {
		sub       webpush.Subscription
		record    PushSubscription
		ambiguous bool
	}
	byEndpoint := make(map[string]attempt, len(entries))
	for _, entry := range entries {
		sub := channelSubscription(entry.subscription())
		var record PushSubscription
		if entry.RecordID > 0 {
			if s.verifier == nil {
				continue
			}
			current, ok, err := s.verifier.VerifyRecord(ctx, entry.RecordID, entry.OwnerType, entry.OwnerID, entry.Endpoint, entry.Revision)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			record, sub = current, current.ToSubscription()
		}
		subs = append(subs, sub)
		if prior, exists := byEndpoint[sub.Endpoint]; !exists {
			byEndpoint[sub.Endpoint] = attempt{sub: sub, record: record}
		} else if prior.sub != sub || prior.record != record {
			// A custom sender can report only the endpoint. If attempts to the
			// same endpoint differ, there is no safe row to prune.
			prior.ambiguous = true
			byEndpoint[sub.Endpoint] = prior
		}
	}
	if len(subs) == 0 {
		return nil, nil
	}
	reports, firstErr := s.sender.Send(ctx, subs, payload, opts)
	for _, report := range reports {
		if sent, ok := byEndpoint[report.Endpoint]; ok {
			if err := s.dispatchReport(ctx, report, sent.sub, msg, sent.record, !sent.ambiguous); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return reports, firstErr
}

func (s *Service) sendBoundSequentially(ctx context.Context, entries []subscriptionWire, payload []byte, opts webpush.SendOptions, msg webpush.PayloadMessage) ([]webpush.MessageSentReport, error) {
	var reports []webpush.MessageSentReport
	var firstErr error
	for _, entry := range entries {
		sub := channelSubscription(entry.subscription())
		var record PushSubscription
		if entry.RecordID > 0 {
			current, ok, err := s.verifier.VerifyRecord(ctx, entry.RecordID, entry.OwnerType, entry.OwnerID, entry.Endpoint, entry.Revision)
			if err != nil {
				return reports, err
			}
			if !ok {
				continue
			}
			record, sub = current, current.ToSubscription()
		}
		batchReports, err := s.sender.Send(ctx, []webpush.Subscription{sub}, payload, opts)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		for _, report := range batchReports {
			reports = append(reports, report)
			if err := s.dispatchReport(ctx, report, sub, msg, record, true); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return reports, firstErr
}

func (s *Service) dispatchReport(ctx context.Context, report webpush.MessageSentReport, sub webpush.Subscription, msg webpush.PayloadMessage, record PushSubscription, allowPrune bool) error {
	switch handler := s.handler.(type) {
	case interface {
		handleReport(context.Context, webpush.MessageSentReport, webpush.Subscription, webpush.PayloadMessage, PushSubscription, bool) error
	}:
		return handler.handleReport(ctx, report, sub, msg, record, allowPrune)
	case ReportHandler:
		return handler.HandleReport(ctx, report, sub, msg)
	default:
		return nil
	}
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

// MarshalText redacts the credentials of the PHP WebPushServiceProvider service.
func (s Service) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// MarshalJSON reports readiness of the PHP WebPushServiceProvider service.
func (s Service) MarshalJSON() ([]byte, error) { return json.Marshal(s.String()) }
