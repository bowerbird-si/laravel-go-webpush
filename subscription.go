package webpush

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// MaxEndpointLength matches PushSubscription::ENDPOINT_MAX_LENGTH in laravel-notification-channels/webpush.
const MaxEndpointLength = 1024

// Subscription contains the delivery credentials of a minishlink/web-push Subscription.
type Subscription struct {
	// Endpoint is the delivery URL from minishlink/web-push Subscription::getEndpoint.
	Endpoint string
	// PublicKey is the browser key from minishlink/web-push Subscription::getPublicKey.
	PublicKey string
	// AuthToken is the secret from minishlink/web-push Subscription::getAuthToken.
	AuthToken string
	// ContentEncoding is the wire format from minishlink/web-push Subscription::getContentEncoding.
	ContentEncoding ContentEncoding
}

// NewSubscription builds a minishlink/web-push Subscription, defaulting keyed subscriptions to aesgcm.
func NewSubscription(endpoint, publicKey, authToken string, encoding ContentEncoding) (Subscription, error) {
	if endpoint == "" {
		return Subscription{}, ErrInvalidEndpoint
	}
	if encoding == "" && (publicKey != "" || authToken != "") {
		encoding = EncodingAESGCM
	}
	if encoding != "" && !encoding.IsValid() {
		return Subscription{}, ErrUnsupportedContentEncoding
	}
	return Subscription{endpoint, publicKey, authToken, encoding}, nil
}

// SubscriptionFromJSON reads browser or flat subscription JSON, as in minishlink/web-push Subscription::create.
func SubscriptionFromJSON(data []byte) (Subscription, error) {
	var fields map[string]any
	if json.Unmarshal(data, &fields) != nil {
		return Subscription{}, ErrInvalidEndpoint
	}
	return SubscriptionFromMap(fields)
}

// SubscriptionFromMap reads browser or flat fields, as in minishlink/web-push Subscription::create.
func SubscriptionFromMap(m map[string]any) (Subscription, error) {
	endpoint, _ := m["endpoint"].(string)
	public, auth := m["publicKey"], m["authToken"]
	_, hasPublic := m["publicKey"]
	_, hasAuth := m["authToken"]
	rawEncoding, hasEncoding := m["contentEncoding"]
	if keys, ok := m["keys"].(map[string]any); ok {
		public, auth = keys["p256dh"], keys["auth"]
		hasPublic, hasAuth = true, true
	}

	pk, ok := optionalString(public)
	if !ok {
		return Subscription{}, ErrInvalidPublicKey
	}
	token, ok := optionalString(auth)
	if !ok {
		return Subscription{}, ErrInvalidAuthToken
	}
	encoding, ok := optionalString(rawEncoding)
	if !ok {
		return Subscription{}, ErrUnsupportedContentEncoding
	}
	if encoding == "" && (hasPublic || hasAuth || hasEncoding) {
		encoding = string(EncodingAESGCM)
	}
	return NewSubscription(endpoint, pk, token, ContentEncoding(encoding))
}

func optionalString(value any) (string, bool) {
	if value == nil {
		return "", true
	}
	s, ok := value.(string)
	return s, ok
}

// ValidateEndpoint checks a minishlink/web-push Subscription endpoint before delivery.
func ValidateEndpoint(raw string) (*url.URL, error) {
	return validateEndpoint(raw, false)
}

func validateEndpoint(raw string, loopback bool) (*url.URL, error) {
	if len(raw) > MaxEndpointLength {
		return nil, ErrInvalidEndpoint
	}
	u, ok := parseHTTPSURL(raw, loopback)
	if !ok {
		return nil, ErrInvalidEndpoint
	}
	host := u.Hostname()
	ip, _ := netip.ParseAddr(strings.TrimSuffix(host, "."))
	if loopback {
		if !isTestLoopback(host) {
			return nil, ErrEndpointBlocked
		}
	} else if ip.IsValid() {
		if isBlockedIP(ip) {
			return nil, ErrEndpointBlocked
		}
	} else {
		name := strings.TrimSuffix(strings.ToLower(host), ".")
		if name == "localhost" || strings.HasSuffix(name, ".localhost") {
			return nil, ErrEndpointBlocked
		}
	}
	return u, nil
}

func parseHTTPSURL(raw string, allowHTTP bool) (*url.URL, bool) {
	if strings.ContainsAny(raw, "\\#") || hasUnsafeSpace(raw) {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Opaque != "" {
		return nil, false
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "https" && !(allowHTTP && u.Scheme == "http" && isTestLoopback(u.Hostname())) {
		return nil, false
	}
	host := u.Hostname()
	ip, ipErr := netip.ParseAddr(host)
	if strings.HasPrefix(u.Host, "[") {
		if ipErr != nil || !ip.Is6() || ip.Zone() != "" {
			return nil, false
		}
	} else if !validDNSName(host) {
		return nil, false
	}
	if p := u.Port(); p != "" {
		port, err := strconv.ParseUint(p, 10, 16)
		if err != nil || port == 0 {
			return nil, false
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return nil, false
	}
	return u, true
}

func hasUnsafeSpace(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	})
}

func validDNSName(host string) bool {
	host = strings.TrimSuffix(host, ".")
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := range len(label) {
			c := label[i]
			if !isASCIIAlnum(c) && c != '-' {
				return false
			}
		}
	}
	return true
}

func isASCIIAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func isTestLoopback(host string) bool { return host == "127.0.0.1" || host == "::1" }

// EndpointOrigin extracts the VAPID audience for minishlink/web-push WebPush.
func EndpointOrigin(raw string) (string, error) {
	u, err := ValidateEndpoint(raw)
	if err != nil {
		return "", err
	}
	return endpointOrigin(u), nil
}

func endpointOrigin(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	if port := strings.TrimLeft(u.Port(), "0"); port != "" &&
		!(u.Scheme == "https" && port == "443" || u.Scheme == "http" && port == "80") {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return u.Scheme + "://" + host
}

var blockedPrefixes = [...]netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("100:0:0:1::/64"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
	netip.MustParsePrefix("5f00::/16"),
	netip.MustParsePrefix("fec0::/10"),
}

func isBlockedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return true
	}
	for _, prefix := range blockedPrefixes {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func newSafeDialContext(connectTimeout time.Duration) func(context.Context, string, string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: connectTimeout}
	return safeDialContext(connectTimeout, net.DefaultResolver.LookupIPAddr, dialer.DialContext)
}

func safeDialContext(
	connectTimeout time.Duration,
	lookup func(context.Context, string) ([]net.IPAddr, error),
	dial func(context.Context, string, string) (net.Conn, error),
) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(ctx, connectTimeout)
		defer cancel()
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, ErrInvalidEndpoint
		}
		name := strings.TrimSuffix(strings.ToLower(host), ".")
		if name == "localhost" || strings.HasSuffix(name, ".localhost") {
			return nil, ErrEndpointBlocked
		}
		resolved, err := lookup(ctx, host)
		if err != nil || len(resolved) == 0 {
			return nil, ErrEndpointBlocked
		}
		for _, address := range resolved {
			ip, _ := netip.AddrFromSlice(address.IP)
			if address.Zone != "" || isBlockedIP(ip) {
				return nil, ErrEndpointBlocked
			}
		}
		for _, address := range resolved {
			conn, err := dial(ctx, network, net.JoinHostPort(address.IP.String(), port))
			if err == nil {
				return conn, nil
			}
		}
		return nil, errRequestFailed
	}
}

func redactedOrigin(raw string) string {
	if origin, err := EndpointOrigin(raw); err == nil {
		return origin
	}
	if u, err := validateEndpoint(raw, true); err == nil {
		return endpointOrigin(u)
	}
	return "[invalid-endpoint]"
}

func (s Subscription) logEncoding() ContentEncoding {
	if s.ContentEncoding == "" || s.ContentEncoding.IsValid() {
		return s.ContentEncoding
	}
	return "[invalid-encoding]"
}

// String formats a minishlink/web-push Subscription using its origin and key presence.
func (s Subscription) String() string {
	return fmt.Sprintf("Subscription{Origin:%q ContentEncoding:%q HasPublicKey:%t HasAuthToken:%t}",
		redactedOrigin(s.Endpoint), s.logEncoding(), s.PublicKey != "", s.AuthToken != "")
}

// GoString protects minishlink/web-push Subscription credentials in Go syntax.
func (s Subscription) GoString() string { return s.String() }

// Format protects minishlink/web-push Subscription credentials across formatting verbs.
func (s Subscription) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, s.String()) }

// LogValue exposes only safe minishlink/web-push Subscription metadata.
func (s Subscription) LogValue() slog.Value {
	return slog.GroupValue(slog.String("origin", redactedOrigin(s.Endpoint)), slog.String("contentEncoding", string(s.logEncoding())),
		slog.Bool("hasPublicKey", s.PublicKey != ""), slog.Bool("hasAuthToken", s.AuthToken != ""))
}

// MarshalJSON emits redacted minishlink/web-push Subscription metadata for diagnostics.
func (s Subscription) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{
		"endpoint": redactedOrigin(s.Endpoint), "contentEncoding": s.logEncoding(),
		"hasPublicKey": s.PublicKey != "", "hasAuthToken": s.AuthToken != "",
	})
}
