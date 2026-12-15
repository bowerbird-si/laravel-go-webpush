package laravelwebpush

import (
	"slices"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
)

// ChannelMessage contains the serialized payload and options from a
// laravel-notification-channels/webpush WebPushMessageInterface. A nil Body
// sends a payloadless push. Use the constructors to snapshot message builders
// for synchronous or queued delivery.
type ChannelMessage struct {
	// Body holds a snapshot of the PHP WebPushMessageInterface::toArray() payload.
	Body []byte `json:"payload"`
	// Options holds the PHP WebPushMessageInterface::getOptions() overrides.
	Options webpush.SendOptions `json:"options"`
}

// FromMessage snapshots a laravel-notification-channels/webpush WebPushMessage.
func FromMessage(m *webpush.Message) (ChannelMessage, error) {
	if m == nil {
		return ChannelMessage{}, webpush.ErrMessageValidationFailed
	}
	return snapshot(m)
}

// FromDeclarativeMessage snapshots a laravel-notification-channels/webpush DeclarativeWebPushMessage.
func FromDeclarativeMessage(m *webpush.DeclarativeMessage) (ChannelMessage, error) {
	if m == nil {
		return ChannelMessage{}, webpush.ErrMessageValidationFailed
	}
	return snapshot(m)
}

func snapshot(m webpush.PayloadMessage) (ChannelMessage, error) {
	if err := m.Validate(); err != nil {
		return ChannelMessage{}, err
	}
	payload, err := m.Payload()
	if err != nil {
		return ChannelMessage{}, webpush.ErrMessageValidationFailed
	}
	msg := ChannelMessage{Body: payload, Options: m.SendOptions()}
	return msg, msg.Validate()
}

// Validate checks the serialized laravel-notification-channels/webpush message and options.
func (m ChannelMessage) Validate() error {
	if len(m.Body) > webpush.MaxPayloadLength {
		return webpush.ErrPayloadTooLarge
	}
	return m.Options.Validate()
}

// Payload returns the wire payload from laravel-notification-channels/webpush WebPushMessageInterface::toArray.
func (m ChannelMessage) Payload() ([]byte, error) { return slices.Clone(m.Body), nil }

// SendOptions returns the overrides from laravel-notification-channels/webpush WebPushMessageInterface::getOptions.
func (m ChannelMessage) SendOptions() webpush.SendOptions {
	opts := m.Options
	if opts.TTL != nil {
		ttl := *opts.TTL
		opts.TTL = &ttl
	}
	return opts
}

var _ webpush.PayloadMessage = ChannelMessage{}
