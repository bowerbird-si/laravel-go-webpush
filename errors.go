package webpush

import "errors"

var (
	// ErrInvalidEndpoint reports invalid push endpoint in the minishlink/web-push Subscription flow.
	ErrInvalidEndpoint = errors.New("invalid push endpoint")
	// ErrEndpointBlocked reports push endpoint is blocked in the minishlink/web-push WebPush flow.
	ErrEndpointBlocked = errors.New("push endpoint is blocked")
	// ErrUnsupportedContentEncoding reports unsupported content encoding in the minishlink/web-push ContentEncoding flow.
	ErrUnsupportedContentEncoding = errors.New("unsupported content encoding")
	// ErrInvalidPublicKey reports invalid P-256 public key in the minishlink/web-push Encryption and VAPID flow.
	ErrInvalidPublicKey = errors.New("invalid P-256 public key")
	// ErrInvalidPrivateKey reports invalid P-256 private key in the minishlink/web-push VAPID flow.
	ErrInvalidPrivateKey = errors.New("invalid P-256 private key")
	// ErrKeyMismatch reports VAPID public and private keys do not match in the minishlink/web-push VAPID flow.
	ErrKeyMismatch = errors.New("VAPID public and private keys do not match")
	// ErrInvalidAuthToken reports invalid subscription authentication secret in the minishlink/web-push Encryption flow.
	ErrInvalidAuthToken = errors.New("invalid subscription authentication secret")
	// ErrInvalidPEM reports invalid VAPID PEM key in the minishlink/web-push VAPID flow.
	ErrInvalidPEM = errors.New("invalid VAPID PEM key")
	// ErrInvalidSubject reports invalid VAPID subject in the minishlink/web-push VAPID flow.
	ErrInvalidSubject = errors.New("invalid VAPID subject")
	// ErrInvalidExpiration reports invalid VAPID expiration in the minishlink/web-push VAPID flow.
	ErrInvalidExpiration = errors.New("invalid VAPID expiration")
	// ErrPayloadTooLarge reports push payload is too large in the minishlink/web-push Encryption flow.
	ErrPayloadTooLarge = errors.New("push payload is too large")
	// ErrInvalidPadding reports invalid payload padding in the minishlink/web-push Encryption flow.
	ErrInvalidPadding = errors.New("invalid payload padding")
	// ErrInvalidTTL reports invalid TTL in the minishlink/web-push WebPush flow.
	ErrInvalidTTL = errors.New("invalid TTL")
	// ErrInvalidUrgency reports invalid urgency in the minishlink/web-push WebPush flow.
	ErrInvalidUrgency = errors.New("invalid urgency")
	// ErrInvalidTopic reports invalid topic in the minishlink/web-push WebPush flow.
	ErrInvalidTopic = errors.New("invalid topic")
	// ErrInvalidContentType reports invalid content type in the minishlink/web-push WebPush flow.
	ErrInvalidContentType = errors.New("invalid content type")
	// ErrInvalidBatchSize reports invalid batch size in the minishlink/web-push WebPush flow.
	ErrInvalidBatchSize = errors.New("invalid batch size")
	// ErrInvalidConcurrency reports invalid request concurrency in the minishlink/web-push WebPush flow.
	ErrInvalidConcurrency = errors.New("invalid request concurrency")
	// ErrInvalidResponseLimit reports invalid response size limit in the minishlink/web-push WebPush flow.
	ErrInvalidResponseLimit = errors.New("invalid response size limit")
	// ErrMessageValidationFailed reports message validation failed in the laravel-notification-channels/webpush MessageValidationFailed flow.
	ErrMessageValidationFailed = errors.New("message validation failed")
	// ErrDecryptionFailed reports payload decryption failed in the minishlink/web-push Encryption flow.
	ErrDecryptionFailed = errors.New("payload decryption failed")
	// ErrInvalidVAPIDToken reports invalid VAPID token in the minishlink/web-push VAPID flow.
	ErrInvalidVAPIDToken = errors.New("invalid VAPID token")
	// ErrRedirectBlocked reports push redirect blocked in the minishlink/web-push WebPush flow.
	ErrRedirectBlocked = errors.New("push redirect blocked")
	// ErrResponseTooLarge reports push response is too large in the minishlink/web-push MessageSentReport flow.
	ErrResponseTooLarge = errors.New("push response is too large")

	// ErrTitleRequired matches MessageValidationFailed::titleRequired in laravel-notification-channels/webpush.
	ErrTitleRequired error = requiredFieldError("notification title is required")
	// ErrNavigateRequired matches MessageValidationFailed::navigateRequired in laravel-notification-channels/webpush.
	ErrNavigateRequired error = requiredFieldError("notification navigate URL is required")
)

type requiredFieldError string

func (e requiredFieldError) Error() string { return string(e) }
func (e requiredFieldError) Unwrap() error { return ErrMessageValidationFailed }

var (
	errInvalidSalt              = errors.New("invalid encryption salt")
	errInvalidTimeout           = errors.New("invalid push timeout")
	errInvalidLoopbackTransport = errors.New("loopback testing requires an HTTP transport")
	errRequestFailed            = errors.New("push request failed")
	errResponseRead             = errors.New("could not read push response")
)
