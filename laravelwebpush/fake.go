package laravelwebpush

import (
	"context"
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
	Subscriptions []webpush.Subscription
	Message       ChannelMessage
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
		report.Success = report.IsSuccess()
		if report.Success {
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
