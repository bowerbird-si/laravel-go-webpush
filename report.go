package webpush

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
)

// MessageSentReport describes delivery as in minishlink/web-push MessageSentReport.
// Endpoint and ResponseBody are available to callers and should be treated as sensitive.
type MessageSentReport struct {
	// Endpoint is the original destination from minishlink/web-push MessageSentReport::getEndpoint.
	Endpoint string
	// StatusCode is the HTTP status from minishlink/web-push MessageSentReport::getResponse.
	StatusCode int
	// Success reports delivery as in minishlink/web-push MessageSentReport::isSuccess.
	Success bool
	// Reason is a safe description of the result from minishlink/web-push MessageSentReport::getReason.
	Reason string
	// ResponseBody holds the bounded response from minishlink/web-push MessageSentReport::getResponseContent.
	ResponseBody []byte
	// Err describes a local delivery failure in the minishlink/web-push MessageSentReport port.
	Err error
}

func failureReport(endpoint string, err error) MessageSentReport {
	return MessageSentReport{Endpoint: endpoint, Reason: err.Error(), Err: err}
}

// IsSuccess reports successful delivery as in minishlink/web-push MessageSentReport::isSuccess.
func (r MessageSentReport) IsSuccess() bool {
	return r.StatusCode >= 200 && r.StatusCode < 300 && r.Err == nil
}

// IsSubscriptionExpired checks for a stale recipient as in minishlink/web-push MessageSentReport::isSubscriptionExpired.
func (r MessageSentReport) IsSubscriptionExpired() bool {
	return r.StatusCode == http.StatusNotFound || r.StatusCode == http.StatusGone
}

func (r MessageSentReport) safeReason() string {
	if r.Err != nil {
		switch r.Err {
		case ErrRedirectBlocked, ErrResponseTooLarge, ErrEndpointBlocked, errResponseRead:
			return r.Err.Error()
		default:
			return errRequestFailed.Error()
		}
	}
	if r.IsSuccess() {
		return "OK"
	}
	return http.StatusText(r.StatusCode)
}

// String formats a minishlink/web-push MessageSentReport with redacted endpoint and body.
func (r MessageSentReport) String() string {
	return fmt.Sprintf("MessageSentReport{Origin:%q StatusCode:%d Success:%t Expired:%t}",
		redactedOrigin(r.Endpoint), r.StatusCode, r.IsSuccess(), r.IsSubscriptionExpired())
}

// GoString protects minishlink/web-push MessageSentReport contents in Go syntax.
func (r MessageSentReport) GoString() string { return r.String() }

// Format protects minishlink/web-push MessageSentReport contents across formatting verbs.
func (r MessageSentReport) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, r.String()) }

// LogValue exposes only safe minishlink/web-push MessageSentReport metadata.
func (r MessageSentReport) LogValue() slog.Value {
	return slog.GroupValue(slog.String("origin", redactedOrigin(r.Endpoint)), slog.Int("statusCode", r.StatusCode),
		slog.Bool("success", r.IsSuccess()), slog.Bool("expired", r.IsSubscriptionExpired()))
}

// MarshalJSON uses the minishlink/web-push MessageSentReport::jsonSerialize keys with a redacted endpoint and payload.
func (r MessageSentReport) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{
		"success": r.IsSuccess(), "expired": r.IsSubscriptionExpired(), "reason": r.safeReason(),
		"endpoint": redactedOrigin(r.Endpoint), "payload": "",
	})
}
