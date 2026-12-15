package webpush

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"unicode"
)

// Urgency selects the delivery priority in minishlink/web-push WebPush options.
type Urgency string

const (
	// UrgencyVeryLow is the very-low urgency in minishlink/web-push WebPush options.
	UrgencyVeryLow Urgency = "very-low"
	// UrgencyLow is the low urgency in minishlink/web-push WebPush options.
	UrgencyLow Urgency = "low"
	// UrgencyNormal is the normal urgency in minishlink/web-push WebPush options.
	UrgencyNormal Urgency = "normal"
	// UrgencyHigh is the high urgency in minishlink/web-push WebPush options.
	UrgencyHigh Urgency = "high"
)

// ParseUrgency checks an RFC 8030 urgency for minishlink/web-push WebPush options.
func ParseUrgency(s string) (Urgency, error) {
	switch u := Urgency(s); u {
	case UrgencyVeryLow, UrgencyLow, UrgencyNormal, UrgencyHigh:
		return u, nil
	default:
		return "", ErrInvalidUrgency
	}
}

// ValidateTopic checks the optional RFC 8030 topic for minishlink/web-push WebPush options.
func ValidateTopic(topic string) error {
	if len(topic) > 32 {
		return ErrInvalidTopic
	}
	for i := range len(topic) {
		c := topic[i]
		if !isASCIIAlnum(c) && c != '-' && c != '_' {
			return ErrInvalidTopic
		}
	}
	return nil
}

// ValidateContentType checks the media type header for minishlink/web-push WebPush options.
func ValidateContentType(ct string) error {
	if len(ct) == 0 || len(ct) > 256 || strings.ContainsFunc(ct, unicode.IsControl) {
		return ErrInvalidContentType
	}
	return nil
}

// SendOptions holds per-message overrides or client defaults from minishlink/web-push WebPush.
type SendOptions struct {
	// TTL is the time to live in seconds for minishlink/web-push WebPush. Nil inherits the default.
	TTL *int
	// Urgency is the optional urgency from minishlink/web-push WebPush options.
	Urgency Urgency
	// Topic is the optional collapse topic from minishlink/web-push WebPush options.
	Topic string
	// ContentType is the media type from minishlink/web-push WebPush options.
	ContentType string
	// BatchSize is the batch size from minishlink/web-push WebPush options.
	BatchSize int
	// RequestConcurrency is the worker limit from minishlink/web-push WebPush options.
	RequestConcurrency int
}

func (opts SendOptions) validate() error {
	switch {
	case opts.TTL != nil && *opts.TTL < 0:
		return ErrInvalidTTL
	case opts.BatchSize < 0:
		return ErrInvalidBatchSize
	case opts.RequestConcurrency < 0:
		return ErrInvalidConcurrency
	}
	if opts.Urgency != "" {
		if _, err := ParseUrgency(string(opts.Urgency)); err != nil {
			return err
		}
	}
	if opts.ContentType != "" {
		if err := ValidateContentType(opts.ContentType); err != nil {
			return err
		}
	}
	return ValidateTopic(opts.Topic)
}

func (opts SendOptions) clone() SendOptions {
	if opts.TTL != nil {
		ttl := *opts.TTL
		opts.TTL = &ttl
	}
	return opts
}

// PayloadMessage describes a sendable laravel-notification-channels/webpush WebPushMessageInterface.
type PayloadMessage interface {
	// Payload encodes the notification from laravel-notification-channels/webpush WebPushMessageInterface::toArray.
	Payload() ([]byte, error)
	// SendOptions returns the overrides from laravel-notification-channels/webpush WebPushMessageInterface::getOptions.
	SendOptions() SendOptions
	// Validate checks the notification as laravel-notification-channels/webpush WebPushMessageInterface::toArray does.
	Validate() error
}

// Action represents a button from laravel-notification-channels/webpush WebPushMessage::action.
type Action struct {
	// Title is the label passed to laravel-notification-channels/webpush WebPushMessage::action.
	Title string `json:"title"`
	// Action is the identifier passed to laravel-notification-channels/webpush WebPushMessage::action.
	Action string `json:"action"`
	// Icon is the optional image passed to laravel-notification-channels/webpush WebPushMessage::action.
	Icon string `json:"icon,omitempty"`
}

// DeclarativeAction represents a button from laravel-notification-channels/webpush DeclarativeWebPushMessage::action.
type DeclarativeAction struct {
	// Title is the label passed to laravel-notification-channels/webpush DeclarativeWebPushMessage::action.
	Title string `json:"title"`
	// Action is the identifier passed to laravel-notification-channels/webpush DeclarativeWebPushMessage::action.
	Action string `json:"action"`
	// Navigate is the target passed to laravel-notification-channels/webpush DeclarativeWebPushMessage::action.
	Navigate string `json:"navigate"`
	// Icon is the optional image passed to laravel-notification-channels/webpush DeclarativeWebPushMessage::action.
	Icon string `json:"icon,omitempty"`
}

type notification struct {
	title, badge, body, dir, icon, image, lang, tag string
	renotify, requireInteraction                    bool
	vibrate                                         []int
	data                                            any
	actions                                         []map[string]any
	options                                         SendOptions
}

func (n notification) fields() map[string]any {
	actions := make([]map[string]any, len(n.actions))
	for i, action := range n.actions {
		actions[i] = make(map[string]any, len(action))
		for key, value := range action {
			actions[i][key] = value
		}
	}
	fields := map[string]any{
		"title": n.title, "badge": n.badge, "body": n.body, "dir": n.dir,
		"icon": n.icon, "image": n.image, "lang": n.lang, "tag": n.tag,
		"renotify": n.renotify, "requireInteraction": n.requireInteraction,
		"vibrate": slices.Clone(n.vibrate), "data": n.data, "actions": actions,
	}
	for key, value := range fields {
		if !phpTruthy(value) {
			delete(fields, key)
		}
	}
	return fields
}

func phpTruthy(value any) bool {
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Invalid:
		return false
	case reflect.String:
		return v.Len() != 0 && v.String() != "0"
	case reflect.Array, reflect.Map, reflect.Slice:
		return v.Len() != 0
	case reflect.Pointer, reflect.Interface:
		return !v.IsNil()
	default:
		return !v.IsZero() || v.Kind() == reflect.Struct
	}
}

func payloadJSON(fields map[string]any) ([]byte, error) {
	data, err := json.Marshal(fields)
	if err != nil {
		return nil, ErrMessageValidationFailed
	}
	return data, nil
}

// Message builds the service worker payload of laravel-notification-channels/webpush WebPushMessage.
type Message struct {
	n notification
}

// NewMessage creates a laravel-notification-channels/webpush WebPushMessage. For example, NewMessage().Title("Update").
func NewMessage() *Message { return &Message{} }

// DeclarativeMessage builds the browser payload of laravel-notification-channels/webpush DeclarativeWebPushMessage.
type DeclarativeMessage struct {
	n         notification
	navigate  string
	mutable   *bool
	silent    bool
	timestamp int64
}

// NewDeclarativeMessage creates a laravel-notification-channels/webpush DeclarativeWebPushMessage with JSON content type.
func NewDeclarativeMessage() *DeclarativeMessage { return &DeclarativeMessage{} }

// Title sets the notification field as in laravel-notification-channels/webpush WebPushMessage::title.
func (m *Message) Title(value string) *Message {
	m.n.title = value
	return m
}

// Badge sets the notification field as in laravel-notification-channels/webpush WebPushMessage::badge.
func (m *Message) Badge(value string) *Message {
	m.n.badge = value
	return m
}

// Body sets the notification field as in laravel-notification-channels/webpush WebPushMessage::body.
func (m *Message) Body(value string) *Message {
	m.n.body = value
	return m
}

// Dir sets the notification field as in laravel-notification-channels/webpush WebPushMessage::dir.
func (m *Message) Dir(value string) *Message {
	m.n.dir = value
	return m
}

// Icon sets the notification field as in laravel-notification-channels/webpush WebPushMessage::icon.
func (m *Message) Icon(value string) *Message {
	m.n.icon = value
	return m
}

// Image sets the notification field as in laravel-notification-channels/webpush WebPushMessage::image.
func (m *Message) Image(value string) *Message {
	m.n.image = value
	return m
}

// Lang sets the notification field as in laravel-notification-channels/webpush WebPushMessage::lang.
func (m *Message) Lang(value string) *Message {
	m.n.lang = value
	return m
}

// Renotify sets the notification field as in laravel-notification-channels/webpush WebPushMessage::renotify.
func (m *Message) Renotify(value bool) *Message {
	m.n.renotify = value
	return m
}

// RequireInteraction sets the notification field as in laravel-notification-channels/webpush WebPushMessage::requireInteraction.
func (m *Message) RequireInteraction(value bool) *Message {
	m.n.requireInteraction = value
	return m
}

// Tag sets the notification field as in laravel-notification-channels/webpush WebPushMessage::tag.
func (m *Message) Tag(value string) *Message {
	m.n.tag = value
	return m
}

// Vibrate sets the notification field as in laravel-notification-channels/webpush WebPushMessage::vibrate.
func (m *Message) Vibrate(value ...int) *Message {
	m.n.vibrate = slices.Clone(value)
	return m
}

// Data sets the notification field as in laravel-notification-channels/webpush WebPushMessage::data.
func (m *Message) Data(value any) *Message {
	m.n.data = value
	return m
}

// WithOptions sets delivery overrides as in laravel-notification-channels/webpush WebPushMessage::options.
func (m *Message) WithOptions(opts SendOptions) *Message {
	m.n.options = opts.clone()
	return m
}

// SendOptions returns delivery overrides as in laravel-notification-channels/webpush WebPushMessage::getOptions.
func (m *Message) SendOptions() SendOptions { return m.Options() }

// Title sets the notification field as in laravel-notification-channels/webpush DeclarativeWebPushMessage::title.
func (m *DeclarativeMessage) Title(value string) *DeclarativeMessage {
	m.n.title = value
	return m
}

// Badge sets the notification field as in laravel-notification-channels/webpush DeclarativeWebPushMessage::badge.
func (m *DeclarativeMessage) Badge(value string) *DeclarativeMessage {
	m.n.badge = value
	return m
}

// Body sets the notification field as in laravel-notification-channels/webpush DeclarativeWebPushMessage::body.
func (m *DeclarativeMessage) Body(value string) *DeclarativeMessage {
	m.n.body = value
	return m
}

// Dir sets the notification field as in laravel-notification-channels/webpush DeclarativeWebPushMessage::dir.
func (m *DeclarativeMessage) Dir(value string) *DeclarativeMessage {
	m.n.dir = value
	return m
}

// Icon sets the notification field as in laravel-notification-channels/webpush DeclarativeWebPushMessage::icon.
func (m *DeclarativeMessage) Icon(value string) *DeclarativeMessage {
	m.n.icon = value
	return m
}

// Image sets the notification field as in laravel-notification-channels/webpush DeclarativeWebPushMessage::image.
func (m *DeclarativeMessage) Image(value string) *DeclarativeMessage {
	m.n.image = value
	return m
}

// Lang sets the notification field as in laravel-notification-channels/webpush DeclarativeWebPushMessage::lang.
func (m *DeclarativeMessage) Lang(value string) *DeclarativeMessage {
	m.n.lang = value
	return m
}

// Renotify sets the notification field as in laravel-notification-channels/webpush DeclarativeWebPushMessage::renotify.
func (m *DeclarativeMessage) Renotify(value bool) *DeclarativeMessage {
	m.n.renotify = value
	return m
}

// RequireInteraction sets the notification field as in laravel-notification-channels/webpush DeclarativeWebPushMessage::requireInteraction.
func (m *DeclarativeMessage) RequireInteraction(value bool) *DeclarativeMessage {
	m.n.requireInteraction = value
	return m
}

// Tag sets the notification field as in laravel-notification-channels/webpush DeclarativeWebPushMessage::tag.
func (m *DeclarativeMessage) Tag(value string) *DeclarativeMessage {
	m.n.tag = value
	return m
}

// Vibrate sets the notification field as in laravel-notification-channels/webpush DeclarativeWebPushMessage::vibrate.
func (m *DeclarativeMessage) Vibrate(value ...int) *DeclarativeMessage {
	m.n.vibrate = slices.Clone(value)
	return m
}

// Data sets the notification field as in laravel-notification-channels/webpush DeclarativeWebPushMessage::data.
func (m *DeclarativeMessage) Data(value any) *DeclarativeMessage {
	m.n.data = value
	return m
}

// WithOptions sets delivery overrides as in laravel-notification-channels/webpush DeclarativeWebPushMessage::options.
func (m *DeclarativeMessage) WithOptions(opts SendOptions) *DeclarativeMessage {
	m.n.options = opts.clone()
	return m
}

// SendOptions returns delivery overrides as in laravel-notification-channels/webpush DeclarativeWebPushMessage::getOptions.
func (m *DeclarativeMessage) SendOptions() SendOptions { return m.Options() }

// Action adds a button as in laravel-notification-channels/webpush WebPushMessage::action.
func (m *Message) Action(title, action string, icon ...string) *Message {
	fields := map[string]any{"title": title, "action": action}
	if len(icon) > 0 {
		fields["icon"] = icon[0]
	}
	m.n.actions = append(m.n.actions, fields)
	return m
}

// Options returns the overrides from laravel-notification-channels/webpush WebPushMessage::getOptions.
func (m *Message) Options() SendOptions { return m.n.options.clone() }

// Validate checks delivery options for laravel-notification-channels/webpush WebPushMessage.
func (m *Message) Validate() error { return m.n.options.validate() }

// ToMap returns the filtered notification as in laravel-notification-channels/webpush WebPushMessage::toArray.
func (m *Message) ToMap() map[string]any { return m.n.fields() }

// Payload JSON-encodes laravel-notification-channels/webpush WebPushMessage::toArray.
func (m *Message) Payload() ([]byte, error) {
	fields := m.ToMap()
	if len(fields) == 0 {
		return []byte("[]"), nil
	}
	return payloadJSON(fields)
}

// Action adds a button and destination as in laravel-notification-channels/webpush DeclarativeWebPushMessage::action.
func (m *DeclarativeMessage) Action(title, action, navigate string, icon ...string) *DeclarativeMessage {
	fields := map[string]any{"title": title, "action": action, "navigate": navigate}
	if len(icon) > 0 {
		fields["icon"] = icon[0]
	}
	m.n.actions = append(m.n.actions, fields)
	return m
}

// Navigate sets the destination as in laravel-notification-channels/webpush DeclarativeWebPushMessage::navigate.
func (m *DeclarativeMessage) Navigate(value string) *DeclarativeMessage {
	m.navigate = value
	return m
}

// Mutable sets the top-level flag as in laravel-notification-channels/webpush DeclarativeWebPushMessage::mutable.
func (m *DeclarativeMessage) Mutable(value bool) *DeclarativeMessage {
	m.mutable = &value
	return m
}

// Silent sets the sound preference as in laravel-notification-channels/webpush DeclarativeWebPushMessage::silent.
func (m *DeclarativeMessage) Silent(value bool) *DeclarativeMessage {
	m.silent = value
	return m
}

// Timestamp sets the notification timestamp as in laravel-notification-channels/webpush DeclarativeWebPushMessage::timestamp.
func (m *DeclarativeMessage) Timestamp(value int64) *DeclarativeMessage {
	m.timestamp = value
	return m
}

// Options returns the overrides and JSON media type from laravel-notification-channels/webpush DeclarativeWebPushMessage::getOptions.
func (m *DeclarativeMessage) Options() SendOptions {
	opts := m.n.options.clone()
	if opts.ContentType == "" {
		opts.ContentType = "application/json"
	}
	return opts
}

// Validate checks required fields as in laravel-notification-channels/webpush DeclarativeWebPushMessage::toArray.
func (m *DeclarativeMessage) Validate() error {
	if strings.TrimSpace(m.n.title) == "" {
		return ErrTitleRequired
	}
	if strings.TrimSpace(m.navigate) == "" {
		return ErrNavigateRequired
	}
	return m.n.options.validate()
}

// ToMap returns the browser envelope as in laravel-notification-channels/webpush DeclarativeWebPushMessage::toArray.
func (m *DeclarativeMessage) ToMap() (map[string]any, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	fields := m.n.fields()
	if m.navigate != "0" {
		fields["navigate"] = m.navigate
	}
	if m.silent {
		fields["silent"] = true
	}
	if m.timestamp != 0 {
		fields["timestamp"] = m.timestamp
	}
	envelope := map[string]any{"web_push": 8030, "notification": fields}
	if m.mutable != nil {
		envelope["mutable"] = *m.mutable
	}
	return envelope, nil
}

// Payload JSON-encodes laravel-notification-channels/webpush DeclarativeWebPushMessage::toArray.
func (m *DeclarativeMessage) Payload() ([]byte, error) {
	fields, err := m.ToMap()
	if err != nil {
		return nil, err
	}
	return payloadJSON(fields)
}

// Validate checks the per-message options accepted by minishlink/web-push WebPush.
func (opts SendOptions) Validate() error { return opts.validate() }
