package laravelwebpush

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sync"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
)

// Fake records minishlink/web-push WebPush::flush calls for tests. Its zero
// value reports HTTP 201 for every subscription. Configure it before use.
type Fake struct {
	mu       sync.Mutex
	calls    []Delivery
	statuses []int
}

// Delivery records the subscriptions and message passed to a minishlink/web-push WebPush batch.
type Delivery struct {
	// Subscriptions are the recipients passed to the PHP WebPush::flush equivalent.
	Subscriptions []webpush.Subscription
	// Message is the message passed to the PHP WebPush::flush equivalent.
	Message ChannelMessage
}

// NewFake creates a minishlink/web-push fake with positional HTTP statuses
// for each batch. Subscriptions after the supplied statuses receive HTTP 201.
func NewFake(statuses ...int) *Fake { return &Fake{statuses: slices.Clone(statuses)} }

// IsWebPushTestFake identifies a test double for minishlink/web-push WebPush.
func (*Fake) IsWebPushTestFake() bool { return true }

// Send records an attempt and returns synthetic minishlink/web-push MessageSentReports.
func (f *Fake) Send(ctx context.Context, subs []webpush.Subscription, payload []byte, opts webpush.SendOptions) ([]webpush.MessageSentReport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, cloneDelivery(Delivery{subs, ChannelMessage{Body: payload, Options: opts}}))
	reports := make([]webpush.MessageSentReport, len(subs))
	for i, sub := range subs {
		status := http.StatusCreated
		if i < len(f.statuses) {
			status = f.statuses[i]
		}
		report := webpush.MessageSentReport{Endpoint: sub.Endpoint, StatusCode: status, Reason: http.StatusText(status)}
		if report.IsSuccess() {
			report.Reason = "OK"
		}
		reports[i] = report
	}
	return reports, nil
}

// Deliveries returns copies of recorded minishlink/web-push WebPush calls.
func (f *Fake) Deliveries() []Delivery {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := make([]Delivery, len(f.calls))
	for i, call := range f.calls {
		calls[i] = cloneDelivery(call)
	}
	return calls
}

func cloneDelivery(d Delivery) Delivery {
	return Delivery{slices.Clone(d.Subscriptions), ChannelMessage{slices.Clone(d.Message.Body), d.Message.SendOptions()}}
}

// String summarizes the minishlink/web-push WebPush test store by count.
func (f *Fake) String() string {
	if f == nil {
		return "Fake{Count:0}"
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return fmt.Sprintf("Fake{Count:%d}", len(f.calls))
}

// GoString redacts minishlink/web-push WebPush test data in Go syntax.
func (f *Fake) GoString() string { return f.String() }

// Format redacts minishlink/web-push WebPush test data across formatting verbs.
func (f *Fake) Format(fm fmt.State, _ rune) { _, _ = io.WriteString(fm, f.String()) }

// LogValue redacts minishlink/web-push WebPush test data in structured logs.
func (f *Fake) LogValue() slog.Value { return slog.StringValue(f.String()) }

// MarshalText redacts minishlink/web-push WebPush test data in text.
func (f *Fake) MarshalText() ([]byte, error) { return []byte(f.String()), nil }

// MarshalJSON redacts minishlink/web-push WebPush test data in diagnostic JSON.
func (f *Fake) MarshalJSON() ([]byte, error) { return json.Marshal(f.String()) }
