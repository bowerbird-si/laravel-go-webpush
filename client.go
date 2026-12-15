package webpush

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

const (
	// DefaultTTL matches the four-week TTL in minishlink/web-push WebPush defaults.
	DefaultTTL = 2419200
	// DefaultBatchSize matches the batch size in minishlink/web-push WebPush defaults.
	DefaultBatchSize = 1000
	// DefaultRequestConcurrency matches the worker limit in minishlink/web-push WebPush defaults.
	DefaultRequestConcurrency = 100
	// DefaultContentType matches the default media type in minishlink/web-push WebPush.
	DefaultContentType = "application/octet-stream"
	// DefaultTimeout bounds delivery time for the minishlink/web-push WebPush HTTP client.
	DefaultTimeout = 30 * time.Second
	// DefaultConnectTimeout bounds connection time for the minishlink/web-push WebPush HTTP client.
	DefaultConnectTimeout = 10 * time.Second
	// DefaultMaxResponseBytes bounds the body retained by the minishlink/web-push MessageSentReport port.
	DefaultMaxResponseBytes = 65536
)

type clientConfig struct {
	defaults      SendOptions
	vapid         *ValidatedVAPID
	padding       int
	reuse         bool
	timeout       time.Duration
	connect       time.Duration
	responseLimit int
	clock         func() time.Time
	loopback      bool
	testClient    *http.Client
}

// ClientOption configures NewClient like the constructor and setters of minishlink/web-push WebPush.
type ClientOption func(*clientConfig) error

// WithVAPID sets the default signing identity as in minishlink/web-push WebPush::__construct.
func WithVAPID(config VAPIDConfig) ClientOption {
	return func(cfg *clientConfig) error {
		vapid, err := ValidateVAPID(config)
		if err != nil {
			return err
		}
		cfg.vapid = vapid
		return nil
	}
}

// WithDefaultOptions applies delivery defaults as in minishlink/web-push WebPush::setDefaultOptions.
func WithDefaultOptions(opts SendOptions) ClientOption {
	return func(cfg *clientConfig) error {
		if err := opts.validate(); err != nil {
			return err
		}
		cfg.defaults = mergeOptions(cfg.defaults, opts)
		return nil
	}
}

// WithAutomaticPadding sets the padding target as in minishlink/web-push WebPush::setAutomaticPadding.
func WithAutomaticPadding(size int) ClientOption {
	return func(cfg *clientConfig) error {
		if size < 0 || size > MaxPayloadLength {
			return ErrInvalidPadding
		}
		cfg.padding = size
		return nil
	}
}

// WithAutomaticPaddingDisabled disables automatic padding as in minishlink/web-push WebPush::setAutomaticPadding(false).
func WithAutomaticPaddingDisabled() ClientOption { return WithAutomaticPadding(0) }

// WithReuseVAPIDHeaders enables VAPID header reuse as in minishlink/web-push WebPush::setReuseVAPIDHeaders.
func WithReuseVAPIDHeaders(reuse bool) ClientOption {
	return func(cfg *clientConfig) error {
		cfg.reuse = reuse
		return nil
	}
}

// WithTimeout sets the total HTTP timeout for delivery by minishlink/web-push WebPush.
func WithTimeout(timeout time.Duration) ClientOption {
	return func(cfg *clientConfig) error {
		if timeout <= 0 {
			return errInvalidTimeout
		}
		cfg.timeout = timeout
		return nil
	}
}

// WithConnectTimeout sets the connection timeout for delivery by minishlink/web-push WebPush.
func WithConnectTimeout(timeout time.Duration) ClientOption {
	return func(cfg *clientConfig) error {
		if timeout <= 0 {
			return errInvalidTimeout
		}
		cfg.connect = timeout
		return nil
	}
}

// WithMaxResponseBytes caps the body retained by the minishlink/web-push MessageSentReport port.
func WithMaxResponseBytes(limit int) ClientOption {
	return func(cfg *clientConfig) error {
		if limit <= 0 || int64(limit) == math.MaxInt64 {
			return ErrInvalidResponseLimit
		}
		cfg.responseLimit = limit
		return nil
	}
}

// WithClock supplies the time for tokens from minishlink/web-push VAPID::getVapidHeaders.
// If the client is shared, clock must be safe to call concurrently.
func WithClock(clock func() time.Time) ClientOption {
	return func(cfg *clientConfig) error {
		if clock != nil {
			cfg.clock = clock
		}
		return nil
	}
}

// WithLoopbackTesting configures local delivery tests for minishlink/web-push WebPush.
// It accepts only numeric 127.0.0.1 and ::1 endpoints. Pass an httptest server's
// client to copy its TLS configuration. A nil client uses the system trust store.
func WithLoopbackTesting(httpClient *http.Client) ClientOption {
	return func(cfg *clientConfig) error {
		cfg.loopback, cfg.testClient = true, httpClient
		return nil
	}
}

type queuedPush struct {
	sub     Subscription
	url     *url.URL
	padded  []byte
	options SendOptions
	vapid   *ValidatedVAPID
}

type cachedHeaders struct {
	headers map[string]string
	expires int64
}

type clientState struct {
	mu    sync.Mutex
	queue []queuedPush
	cache map[[32]byte]cachedHeaders
}

// Client sends Web Push notifications and manages a queue like minishlink/web-push WebPush.
// Construct it with NewClient. Copies share the HTTP client, queue, and header cache.
type Client struct {
	state         *clientState
	http          *http.Client
	defaults      SendOptions
	vapid         *ValidatedVAPID
	padding       int
	reuse         bool
	loopback      bool
	responseLimit int
	clock         func() time.Time
}

// NewClient constructs a minishlink/web-push WebPush delivery client.
// For example, NewClient(WithAutomaticPaddingDisabled()) uses minimal record framing.
func NewClient(opts ...ClientOption) (*Client, error) {
	ttl := DefaultTTL
	cfg := clientConfig{
		defaults: SendOptions{TTL: &ttl, ContentType: DefaultContentType, BatchSize: DefaultBatchSize, RequestConcurrency: DefaultRequestConcurrency},
		padding:  MaxCompatibilityPayloadLength, timeout: DefaultTimeout, connect: DefaultConnectTimeout,
		responseLimit: DefaultMaxResponseBytes, clock: time.Now,
	}
	for _, option := range opts {
		if option != nil {
			if err := option(&cfg); err != nil {
				return nil, err
			}
		}
	}
	transport := &http.Transport{
		DialContext: newSafeDialContext(cfg.connect), ForceAttemptHTTP2: true,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   cfg.connect,
		ResponseHeaderTimeout: cfg.timeout,
		IdleConnTimeout:       90 * time.Second, MaxIdleConns: 100,
		MaxResponseHeaderBytes: 64 << 10,
	}
	if cfg.loopback {
		transport.DialContext = newLoopbackDialContext(cfg.connect)
		if cfg.testClient != nil && cfg.testClient.Transport != nil {
			testTransport, ok := cfg.testClient.Transport.(*http.Transport)
			if !ok || testTransport == nil {
				return nil, errInvalidLoopbackTransport
			}
			if testTransport.TLSClientConfig != nil {
				tlsCfg := testTransport.TLSClientConfig.Clone()
				tlsCfg.KeyLogWriter = nil
				if tlsCfg.MinVersion < tls.VersionTLS12 {
					tlsCfg.MinVersion = tls.VersionTLS12
				}
				transport.TLSClientConfig = tlsCfg
			}
		}
	}
	httpClient := &http.Client{
		Transport: transport, Timeout: cfg.timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &Client{
		state: &clientState{cache: make(map[[32]byte]cachedHeaders)}, http: httpClient,
		defaults: cfg.defaults, vapid: cfg.vapid, padding: cfg.padding, reuse: cfg.reuse,
		loopback: cfg.loopback, responseLimit: cfg.responseLimit, clock: cfg.clock,
	}, nil
}

func newLoopbackDialContext(timeout time.Duration) func(context.Context, string, string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: timeout}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if err != nil || !isTestLoopback(host) {
			return nil, ErrEndpointBlocked
		}
		return dialer.DialContext(ctx, network, addr)
	}
}

func mergeOptions(defaults, overrides SendOptions) SendOptions {
	if overrides.TTL != nil {
		defaults.TTL = overrides.TTL
	}
	if overrides.Urgency != "" {
		defaults.Urgency = overrides.Urgency
	}
	if overrides.Topic != "" {
		defaults.Topic = overrides.Topic
	}
	if overrides.ContentType != "" {
		defaults.ContentType = overrides.ContentType
	}
	if overrides.BatchSize != 0 {
		defaults.BatchSize = overrides.BatchSize
	}
	if overrides.RequestConcurrency != 0 {
		defaults.RequestConcurrency = overrides.RequestConcurrency
	}
	return defaults.clone()
}

func (c *Client) newPush(sub Subscription, payload []byte, opts *SendOptions, auth *VAPIDConfig) (queuedPush, error) {
	u, err := validateEndpoint(sub.Endpoint, c.loopback)
	if err != nil {
		return queuedPush{}, err
	}
	sub, err = NewSubscription(sub.Endpoint, sub.PublicKey, sub.AuthToken, sub.ContentEncoding)
	if err != nil {
		return queuedPush{}, err
	}
	options := c.defaults
	if opts != nil {
		options = mergeOptions(options, *opts)
	}
	if err := options.validate(); err != nil {
		return queuedPush{}, err
	}
	var padded []byte
	if payload != nil {
		if len(payload) > MaxPayloadLength {
			return queuedPush{}, ErrPayloadTooLarge
		}
		_, secret, err := subscriptionKeys(sub.PublicKey, sub.AuthToken)
		if err != nil {
			return queuedPush{}, err
		}
		clear(secret)
		padded, err = PadPayload(payload, c.padding, sub.ContentEncoding)
		if err != nil {
			return queuedPush{}, err
		}
	}
	vapid := c.vapid
	if auth != nil {
		vapid, err = ValidateVAPID(*auth)
		if err != nil {
			clear(padded)
			return queuedPush{}, err
		}
	}
	return queuedPush{sub, u, padded, options, vapid}, nil
}

// QueueNotification validates and queues a notification as in minishlink/web-push WebPush::queueNotification.
// A nil payload queues an empty push.
func (c *Client) QueueNotification(sub Subscription, payload []byte, opts *SendOptions, auth *VAPIDConfig) error {
	push, err := c.newPush(sub, payload, opts, auth)
	if err != nil {
		return err
	}
	c.state.mu.Lock()
	c.state.queue = append(c.state.queue, push)
	c.state.mu.Unlock()
	return nil
}

// ValidateMessage returns safe validation errors for a laravel-notification-channels/webpush
// WebPushMessageInterface, including application-supplied implementations.
func ValidateMessage(msg PayloadMessage) error {
	if msg == nil {
		return ErrMessageValidationFailed
	}
	if err := msg.Validate(); err != nil {
		for _, known := range [...]error{
			ErrTitleRequired, ErrNavigateRequired, ErrInvalidTTL, ErrInvalidUrgency,
			ErrInvalidTopic, ErrInvalidContentType, ErrInvalidBatchSize, ErrInvalidConcurrency, ErrPayloadTooLarge,
		} {
			if errors.Is(err, known) {
				return known
			}
		}
		return ErrMessageValidationFailed
	}
	return nil
}

func messageParts(msg PayloadMessage) ([]byte, SendOptions, error) {
	if err := ValidateMessage(msg); err != nil {
		return nil, SendOptions{}, err
	}
	payload, err := msg.Payload()
	if err != nil {
		return nil, SendOptions{}, ErrMessageValidationFailed
	}
	return payload, msg.SendOptions(), nil
}

// QueueMessage queues a laravel-notification-channels/webpush WebPushMessageInterface payload.
func (c *Client) QueueMessage(sub Subscription, msg PayloadMessage, auth *VAPIDConfig) error {
	payload, opts, err := messageParts(msg)
	if err != nil {
		return err
	}
	return c.QueueNotification(sub, payload, &opts, auth)
}

// SendOne sends one notification as in minishlink/web-push WebPush::sendOneNotification.
func (c *Client) SendOne(ctx context.Context, sub Subscription, payload []byte, opts *SendOptions, auth *VAPIDConfig) (MessageSentReport, error) {
	push, err := c.newPush(sub, payload, opts, auth)
	if err != nil {
		return failureReport(sub.Endpoint, err), err
	}
	defer clear(push.padded)
	req, err := c.prepare(ctx, push, false)
	if err != nil {
		return failureReport(sub.Endpoint, err), err
	}
	report := c.deliver(req, sub.Endpoint)
	return report, report.Err
}

// SendMessage sends an encoded laravel-notification-channels/webpush WebPushMessageInterface payload.
func (c *Client) SendMessage(ctx context.Context, sub Subscription, msg PayloadMessage, auth *VAPIDConfig) (MessageSentReport, error) {
	payload, opts, err := messageParts(msg)
	if err != nil {
		return failureReport(sub.Endpoint, err), err
	}
	return c.SendOne(ctx, sub, payload, &opts, auth)
}

// PrepareRequest builds the encrypted POST used by minishlink/web-push WebPush::prepare.
// The request contains credentials and is intended for delivery to its endpoint.
func (c *Client) PrepareRequest(ctx context.Context, sub Subscription, payload []byte, opts *SendOptions, auth *VAPIDConfig) (*http.Request, error) {
	push, err := c.newPush(sub, payload, opts, auth)
	if err != nil {
		return nil, err
	}
	defer clear(push.padded)
	return c.prepare(ctx, push, true)
}

func (c *Client) prepare(ctx context.Context, push queuedPush, useCache bool) (*http.Request, error) {
	if ctx == nil {
		return nil, errRequestFailed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var sealed EncryptedPayload
	encoding := push.sub.ContentEncoding
	if push.padded != nil {
		var err error
		sealed, err = Encrypt(push.padded, push.sub.PublicKey, push.sub.AuthToken, encoding)
		if err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, push.url.String(), bytes.NewReader(sealed.Body))
	if err != nil {
		return nil, ErrInvalidEndpoint
	}
	req.Header.Set("Content-Length", strconv.Itoa(len(sealed.Body)))
	if push.padded != nil {
		req.Header.Set("Content-Type", push.options.ContentType)
		req.Header.Set("Content-Encoding", encoding.String())
		if encoding == EncodingAESGCM {
			req.Header.Set("Encryption", "salt="+base64URL.EncodeToString(sealed.Salt))
			req.Header.Set("Crypto-Key", "dh="+base64URL.EncodeToString(sealed.LocalPublicKey))
		}
	}
	req.Header.Set("TTL", strconv.Itoa(*push.options.TTL))
	if push.options.Urgency != "" {
		req.Header.Set("Urgency", string(push.options.Urgency))
	}
	if push.options.Topic != "" {
		req.Header.Set("Topic", push.options.Topic)
	}
	if push.vapid != nil && encoding.IsValid() {
		headers, err := c.signHeaders(endpointOrigin(push.url), push.vapid, encoding, useCache)
		if err != nil {
			return nil, err
		}
		for name, value := range headers {
			if existing := req.Header.Get(name); existing != "" {
				value = existing + ";" + value
			}
			req.Header.Set(name, value)
		}
	}
	return req, nil
}

func (c *Client) signHeaders(origin string, vapid *ValidatedVAPID, encoding ContentEncoding, useCache bool) (map[string]string, error) {
	if !useCache || !c.reuse {
		return VAPIDHeadersAt(c.clock(), origin, vapid, encoding, nil)
	}
	hash := sha256.New()
	hash.Write([]byte(origin))
	hash.Write([]byte{0})
	hash.Write([]byte(encoding))
	hash.Write(vapid.fingerprint[:])
	var key [32]byte
	hash.Sum(key[:0])

	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	now := c.clock()
	if entry, ok := c.state.cache[key]; ok && now.Unix() < entry.expires {
		return entry.headers, nil
	}
	headers, err := VAPIDHeadersAt(now, origin, vapid, encoding, nil)
	if err == nil {
		if len(c.state.cache) >= 1024 {
			clear(c.state.cache)
		}
		c.state.cache[key] = cachedHeaders{headers, now.Add(DefaultVAPIDExpiration).Unix()}
	}
	return headers, err
}

// CountPending returns the queue length as in minishlink/web-push WebPush::countPendingNotifications.
func (c *Client) CountPending() int {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	return len(c.state.queue)
}

// AutomaticPadding returns the padding target as in minishlink/web-push WebPush::getAutomaticPadding.
func (c *Client) AutomaticPadding() int { return c.padding }

// ReuseVAPIDHeaders returns the reuse setting as in minishlink/web-push WebPush::getReuseVAPIDHeaders.
func (c *Client) ReuseVAPIDHeaders() bool { return c.reuse }

// DefaultOptions returns a copy of the defaults from minishlink/web-push WebPush::getDefaultOptions.
func (c *Client) DefaultOptions() SendOptions { return c.defaults.clone() }

// Flush sends the current queue in order as in minishlink/web-push WebPush::flush.
// Zero batchSize uses the client default. Delivery failures appear in the reports.
func (c *Client) Flush(ctx context.Context, batchSize int) ([]MessageSentReport, error) {
	var reports []MessageSentReport
	err := c.flush(ctx, batchSize, 1, func(report MessageSentReport) {
		reports = append(reports, report)
	})
	return reports, err
}

// FlushPooled sends batches concurrently as in minishlink/web-push WebPush::flushPooled.
// Zero limits use client defaults. The callback runs serially in completion order.
func (c *Client) FlushPooled(ctx context.Context, batchSize, concurrency int, fn func(MessageSentReport)) error {
	if concurrency == 0 {
		concurrency = c.defaults.RequestConcurrency
	}
	if fn == nil {
		fn = func(MessageSentReport) {}
	}
	return c.flush(ctx, batchSize, concurrency, fn)
}

func (c *Client) flush(ctx context.Context, batchSize, concurrency int, fn func(MessageSentReport)) error {
	if batchSize < 0 {
		return ErrInvalidBatchSize
	}
	if concurrency <= 0 {
		return ErrInvalidConcurrency
	}
	if ctx == nil {
		return errRequestFailed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if batchSize == 0 {
		batchSize = c.defaults.BatchSize
	}

	c.state.mu.Lock()
	queue := c.state.queue
	c.state.queue = nil
	c.state.mu.Unlock()
	defer func() {
		c.state.mu.Lock()
		clear(c.state.cache)
		c.state.mu.Unlock()
	}()
	for len(queue) > 0 {
		n := min(batchSize, len(queue))
		batch := queue[:n]
		if concurrency == 1 || n == 1 {
			for _, push := range batch {
				fn(c.sendQueued(ctx, push))
			}
		} else {
			c.sendBatch(ctx, batch, min(concurrency, n), fn)
		}
		clear(batch)
		queue = queue[n:]
	}
	return nil
}

func (c *Client) sendBatch(ctx context.Context, batch []queuedPush, concurrency int, fn func(MessageSentReport)) {
	jobs := make(chan queuedPush, len(batch))
	reports := make(chan MessageSentReport, len(batch))
	for _, push := range batch {
		jobs <- push
	}
	close(jobs)
	for range concurrency {
		go func() {
			for push := range jobs {
				reports <- c.sendQueued(ctx, push)
			}
		}()
	}
	for range batch {
		fn(<-reports)
	}
}

func (c *Client) sendQueued(ctx context.Context, push queuedPush) MessageSentReport {
	defer clear(push.padded)
	req, err := c.prepare(ctx, push, true)
	if err != nil {
		return failureReport(push.sub.Endpoint, err)
	}
	return c.deliver(req, push.sub.Endpoint)
}

func (c *Client) deliver(req *http.Request, endpoint string) MessageSentReport {
	response, err := c.http.Do(req)
	if err != nil {
		switch {
		case errors.Is(err, ErrEndpointBlocked):
			err = ErrEndpointBlocked
		case errors.Is(err, context.Canceled):
			err = context.Canceled
		case errors.Is(err, context.DeadlineExceeded):
			err = context.DeadlineExceeded
		default:
			err = errRequestFailed
		}
		return failureReport(endpoint, err)
	}
	defer response.Body.Close()
	report := MessageSentReport{Endpoint: endpoint, StatusCode: response.StatusCode}
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		report.Err = ErrRedirectBlocked
	} else {
		body, err := io.ReadAll(io.LimitReader(response.Body, int64(c.responseLimit)+1))
		switch {
		case len(body) > c.responseLimit:
			report.Err = ErrResponseTooLarge
		case err != nil:
			report.Err = errResponseRead
		default:
			report.ResponseBody = body
		}
	}
	report.Reason = report.safeReason()
	return report
}

// String protects the credentials held by minishlink/web-push WebPush.
func (c Client) String() string { return "Client{[redacted]}" }

// GoString protects minishlink/web-push WebPush state in Go syntax.
func (c Client) GoString() string { return c.String() }

// Format protects minishlink/web-push WebPush state across formatting verbs.
func (c Client) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, c.String()) }

// LogValue protects minishlink/web-push WebPush state in structured logs.
func (c Client) LogValue() slog.Value { return slog.StringValue(c.String()) }

// MarshalText protects minishlink/web-push WebPush state in text.
func (c Client) MarshalText() ([]byte, error) { return []byte(c.String()), nil }

// MarshalJSON protects minishlink/web-push WebPush state in JSON.
func (c Client) MarshalJSON() ([]byte, error) { return json.Marshal(c.String()) }

// SendBatch queues and flushes a single minishlink/web-push WebPush batch in
// isolation from other batches and from notifications pending on c. Shared
// payload, option, and VAPID validation failures return directly; invalid
// subscriptions produce individual failure reports in input order.
func (c *Client) SendBatch(ctx context.Context, subs []Subscription, payload []byte, opts *SendOptions, auth *VAPIDConfig) ([]MessageSentReport, error) {
	if ctx == nil {
		return nil, errRequestFailed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(payload) > MaxPayloadLength {
		return nil, ErrPayloadTooLarge
	}
	options := c.defaults
	if opts != nil {
		options = mergeOptions(options, *opts)
	}
	if err := options.validate(); err != nil {
		return nil, err
	}
	batch := *c
	if auth != nil {
		vapid, err := ValidateVAPID(*auth)
		if err != nil {
			return nil, err
		}
		batch.vapid = vapid
	}
	batch.state = &clientState{cache: make(map[[32]byte]cachedHeaders)}
	reports := make([]MessageSentReport, len(subs))
	var queued []int
	for i, sub := range subs {
		if err := batch.QueueNotification(sub, payload, opts, nil); err != nil {
			reports[i] = failureReport(sub.Endpoint, err)
			continue
		}
		queued = append(queued, i)
	}
	sent, err := batch.Flush(ctx, 0)
	if err != nil {
		for _, push := range batch.state.queue {
			clear(push.padded)
		}
		for _, i := range queued {
			reports[i] = failureReport(subs[i].Endpoint, err)
		}
	}
	for i, report := range sent {
		reports[queued[i]] = report
	}
	return reports, err
}

// IsWebPushTestFake reports whether the minishlink/web-push client uses the
// loopback-only test transport.
func (c *Client) IsWebPushTestFake() bool { return c.loopback }

// WithVAPIDIdentity copies the minishlink/web-push client with the given VAPID
// identity, sharing its HTTP transport and creating an independent queue.
func (c *Client) WithVAPIDIdentity(auth VAPIDConfig) (*Client, error) {
	vapid, err := ValidateVAPID(auth)
	if err != nil {
		return nil, err
	}
	copy := *c
	copy.vapid = vapid
	copy.state = &clientState{cache: make(map[[32]byte]cachedHeaders)}
	return &copy, nil
}
