package webpush

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	maxVAPIDTokenLength  = 4096
	vapidSignatureLength = 86 // Base64URL length of an unpadded 64-byte signature.

	// DefaultVAPIDExpiration matches the 12-hour lifetime in minishlink/web-push VAPID::getVapidHeaders.
	DefaultVAPIDExpiration = 12 * time.Hour
	// MaxVAPIDExpiration is the RFC 8292 upper bound for claims from minishlink/web-push VAPID.
	MaxVAPIDExpiration = 24 * time.Hour
	// VAPIDPublicKeyLength is the P-256 point length checked by minishlink/web-push VAPID::validate.
	VAPIDPublicKeyLength = 65
	// VAPIDPrivateKeyLength is the P-256 scalar length checked by minishlink/web-push VAPID::validate.
	VAPIDPrivateKeyLength = 32
)

// VAPIDKeyPair holds the Base64URL strings from minishlink/web-push VAPID::createVapidKeys.
type VAPIDKeyPair struct {
	// PublicKey is the public point from minishlink/web-push VAPID::createVapidKeys.
	PublicKey string
	// PrivateKey is the private scalar from minishlink/web-push VAPID::createVapidKeys.
	PrivateKey string
}

// GenerateVAPIDKeys generates a P-256 key pair as in minishlink/web-push VAPID::createVapidKeys.
func GenerateVAPIDKeys() (VAPIDKeyPair, error) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return VAPIDKeyPair{}, ErrInvalidPrivateKey
	}
	raw := key.Bytes()
	defer clear(raw)
	return VAPIDKeyPair{base64URL.EncodeToString(key.PublicKey().Bytes()), base64URL.EncodeToString(raw)}, nil
}

// VAPIDConfig accepts the key forms supported by minishlink/web-push VAPID::validate.
type VAPIDConfig struct {
	// Subject is the contact URI for minishlink/web-push VAPID::getVapidHeaders.
	Subject string
	// PublicKey is the encoded point supplied to minishlink/web-push VAPID::validate.
	PublicKey string
	// PrivateKey is the encoded scalar supplied to minishlink/web-push VAPID::validate.
	PrivateKey string
	// PEM holds inline key data like minishlink/web-push VAPID's pem option.
	PEM []byte
	// PEMFile names a key file like minishlink/web-push VAPID's pemFile option.
	PEMFile string
}

// ValidatedVAPID holds the signing identity from minishlink/web-push VAPID::validate.
type ValidatedVAPID struct {
	key          *ecdsa.PrivateKey
	subject      string
	rawPublicKey []byte
	fingerprint  [32]byte
}

// Subject returns the contact URI used by minishlink/web-push VAPID::getVapidHeaders.
func (v ValidatedVAPID) Subject() string { return v.subject }

// PublicKeyBase64URL returns the public key for minishlink/web-push VAPID authorization.
func (v ValidatedVAPID) PublicKeyBase64URL() string { return base64URL.EncodeToString(v.rawPublicKey) }

// ValidateVAPIDSubject checks the contact URI from minishlink/web-push VAPID::validate.
func ValidateVAPIDSubject(subject string) error {
	if hasUnsafeSpace(subject) {
		return ErrInvalidSubject
	}
	u, err := url.Parse(subject)
	if err != nil {
		return ErrInvalidSubject
	}
	if u.Scheme == "mailto" {
		local, domain, ok := strings.Cut(u.Opaque, "@")
		if !ok || local == "" || !strings.Contains(domain, ".") || strings.HasSuffix(domain, ".") ||
			!validDNSName(domain) || strings.ContainsAny(subject, "?#") {
			return ErrInvalidSubject
		}
		for _, atom := range strings.Split(local, ".") {
			if atom == "" || strings.ContainsFunc(atom, func(r rune) bool {
				return r > 127 || !(isASCIIAlnum(byte(r)) || strings.ContainsRune("!$&'*+-=_^`{|}~", r))
			}) {
				return ErrInvalidSubject
			}
		}
		return nil
	}
	httpsContact, _, _ := strings.Cut(subject, "#")
	if _, ok := parseHTTPSURL(httpsContact, false); ok {
		return nil
	}
	return ErrInvalidSubject
}

// ValidateVAPID checks and loads signing credentials as in minishlink/web-push VAPID::validate.
func ValidateVAPID(cfg VAPIDConfig) (*ValidatedVAPID, error) {
	if err := ValidateVAPIDSubject(cfg.Subject); err != nil {
		return nil, err
	}
	var key *ecdsa.PrivateKey
	var err error
	switch {
	case cfg.PEMFile != "":
		raw, readErr := os.ReadFile(cfg.PEMFile)
		defer clear(raw)
		if readErr != nil {
			return nil, ErrInvalidPEM
		}
		key, err = parseVAPIDPEM(raw)
	case len(cfg.PEM) != 0:
		key, err = parseVAPIDPEM(cfg.PEM)
	default:
		if cfg.PublicKey == "" {
			return nil, ErrInvalidPublicKey
		}
		if len(cfg.PrivateKey) > 44 {
			return nil, ErrInvalidPrivateKey
		}
		raw, decodeErr := decodeBase64Flex(cfg.PrivateKey)
		defer clear(raw)
		if decodeErr != nil || len(raw) != VAPIDPrivateKeyLength {
			return nil, ErrInvalidPrivateKey
		}
		if _, scalarErr := ecdh.P256().NewPrivateKey(raw); scalarErr != nil {
			return nil, ErrInvalidPrivateKey
		}
		key, err = ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
		if err != nil {
			return nil, ErrInvalidPrivateKey
		}
	}
	if err != nil {
		return nil, err
	}
	ecdhKey, err := key.ECDH()
	if err != nil {
		return nil, ErrInvalidPrivateKey
	}
	public := ecdhKey.PublicKey().Bytes()
	if cfg.PublicKey != "" {
		if len(cfg.PublicKey) > 88 {
			return nil, ErrInvalidPublicKey
		}
		expected, err := decodeBase64Flex(cfg.PublicKey)
		if err != nil || len(expected) != VAPIDPublicKeyLength {
			return nil, ErrInvalidPublicKey
		}
		if _, err := ecdh.P256().NewPublicKey(expected); err != nil {
			return nil, ErrInvalidPublicKey
		}
		if subtle.ConstantTimeCompare(expected, public) != 1 {
			return nil, ErrKeyMismatch
		}
	}
	h := sha256.New()
	h.Write([]byte(cfg.Subject))
	h.Write([]byte{0})
	h.Write(public)
	var fingerprint [32]byte
	h.Sum(fingerprint[:0])
	return &ValidatedVAPID{key, cfg.Subject, public, fingerprint}, nil
}

func parseVAPIDPEM(raw []byte) (*ecdsa.PrivateKey, error) {
	trimmed := bytes.TrimSpace(raw)
	if !bytes.HasPrefix(trimmed, []byte("-----BEGIN ")) || bytes.Count(trimmed, []byte("-----BEGIN ")) != 1 {
		return nil, ErrInvalidPEM
	}
	block, rest := pem.Decode(trimmed)
	if block == nil {
		return nil, ErrInvalidPEM
	}
	defer clear(block.Bytes)
	if len(bytes.TrimSpace(rest)) != 0 || len(block.Headers) != 0 {
		return nil, ErrInvalidPEM
	}
	var der asn1.RawValue
	if trailing, err := asn1.Unmarshal(block.Bytes, &der); err != nil || len(trailing) != 0 {
		return nil, ErrInvalidPEM
	}
	var parsed any
	var err error
	switch block.Type {
	case "PRIVATE KEY":
		var pkcs8 struct {
			Version    int
			Algo       pkix.AlgorithmIdentifier
			PrivateKey []byte
		}
		if rest, parseErr := asn1.Unmarshal(block.Bytes, &pkcs8); parseErr != nil || len(rest) != 0 {
			return nil, ErrInvalidPEM
		}
		defer clear(pkcs8.PrivateKey)
		var inner asn1.RawValue
		if rest, parseErr := asn1.Unmarshal(pkcs8.PrivateKey, &inner); parseErr != nil || len(rest) != 0 {
			return nil, ErrInvalidPEM
		}
		parsed, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		parsed, err = x509.ParseECPrivateKey(block.Bytes)
	default:
		return nil, ErrInvalidPEM
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if err != nil || !ok || key.Curve != elliptic.P256() {
		return nil, ErrInvalidPEM
	}
	// Parse again from the scalar so public key derivation always uses the private key.
	rawScalar, err := key.Bytes()
	if err != nil {
		return nil, ErrInvalidPEM
	}
	defer clear(rawScalar)
	key, err = ecdsa.ParseRawPrivateKey(elliptic.P256(), rawScalar)
	if err != nil {
		return nil, ErrInvalidPEM
	}
	return key, nil
}

// VAPIDClaims contains the JWT claims from minishlink/web-push VAPID::getVapidHeaders.
type VAPIDClaims struct {
	// Aud identifies the push origin for minishlink/web-push VAPID::getVapidHeaders.
	Aud string `json:"aud"`
	// Exp is the Unix expiration from minishlink/web-push VAPID::getVapidHeaders.
	Exp int64 `json:"exp"`
	// Sub is the contact URI from minishlink/web-push VAPID::getVapidHeaders.
	Sub string `json:"sub"`
}

func validAudience(audience string) bool {
	u, ok := parseHTTPSURL(audience, true)
	return ok && u.Path == "" && u.RawQuery == "" && !u.ForceQuery
}

// VAPIDHeaders signs a token with the current time, as in minishlink/web-push VAPID::getVapidHeaders.
func VAPIDHeaders(audience string, vapid *ValidatedVAPID, encoding ContentEncoding, expiration *time.Time) (map[string]string, error) {
	return VAPIDHeadersAt(time.Now(), audience, vapid, encoding, expiration)
}

// VAPIDHeadersAt signs a minishlink/web-push VAPID::getVapidHeaders token using an explicit clock.
func VAPIDHeadersAt(now time.Time, audience string, vapid *ValidatedVAPID, encoding ContentEncoding, expiration *time.Time) (map[string]string, error) {
	if !validAudience(audience) {
		return nil, ErrInvalidEndpoint
	}
	if vapid == nil || vapid.key == nil {
		return nil, ErrInvalidPrivateKey
	}
	if !encoding.IsValid() {
		return nil, ErrUnsupportedContentEncoding
	}
	expires := now.Add(DefaultVAPIDExpiration)
	if expiration != nil && expiration.Before(expires) {
		expires = *expiration
	}
	if expires.Unix() <= now.Unix() {
		return nil, ErrInvalidExpiration
	}

	var claims bytes.Buffer
	encoder := json.NewEncoder(&claims)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(VAPIDClaims{audience, expires.Unix(), vapid.subject}); err != nil {
		return nil, ErrInvalidVAPIDToken
	}
	const header = `{"typ":"JWT","alg":"ES256"}`
	input := base64URL.EncodeToString([]byte(header)) + "." + base64URL.EncodeToString(bytes.TrimSuffix(claims.Bytes(), []byte{'\n'}))
	if len(input)+1+vapidSignatureLength > maxVAPIDTokenLength {
		return nil, ErrInvalidVAPIDToken
	}
	hash := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, vapid.key, hash[:])
	if err != nil {
		return nil, ErrInvalidVAPIDToken
	}
	var signature [64]byte
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	token := input + "." + base64URL.EncodeToString(signature[:])
	public := vapid.PublicKeyBase64URL()
	if encoding == EncodingAES128GCM {
		return map[string]string{"Authorization": "vapid t=" + token + ", k=" + public}, nil
	}
	return map[string]string{"Authorization": "WebPush " + token, "Crypto-Key": "p256ecdsa=" + public}, nil
}

// VerifyVAPIDJWT verifies the ES256 token and claims from minishlink/web-push VAPID::getVapidHeaders.
func VerifyVAPIDJWT(token string, publicKey []byte, expectedAudience string, now time.Time) (VAPIDClaims, error) {
	if len(token) > maxVAPIDTokenLength || !validAudience(expectedAudience) || strings.ContainsAny(token, "\r\n") || strings.Count(token, ".") != 2 {
		return VAPIDClaims{}, ErrInvalidVAPIDToken
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), publicKey)
	if err != nil {
		return VAPIDClaims{}, ErrInvalidVAPIDToken
	}
	headerPart, rest, _ := strings.Cut(token, ".")
	payload, signature, _ := strings.Cut(rest, ".")
	if len(signature) != vapidSignatureLength {
		return VAPIDClaims{}, ErrInvalidVAPIDToken
	}
	sigBytes, err := base64URL.DecodeString(signature)
	if err != nil || len(sigBytes) != 64 {
		return VAPIDClaims{}, ErrInvalidVAPIDToken
	}
	hash := sha256.Sum256([]byte(headerPart + "." + payload))
	if !ecdsa.Verify(pub, hash[:], new(big.Int).SetBytes(sigBytes[:32]), new(big.Int).SetBytes(sigBytes[32:])) {
		return VAPIDClaims{}, ErrInvalidVAPIDToken
	}
	header, err := base64URL.DecodeString(headerPart)
	var fields map[string]json.RawMessage
	var algorithm string
	if err != nil || json.Unmarshal(header, &fields) != nil || json.Unmarshal(fields["alg"], &algorithm) != nil ||
		algorithm != "ES256" || fields["crit"] != nil || fields["b64"] != nil {
		return VAPIDClaims{}, ErrInvalidVAPIDToken
	}
	raw, err := base64URL.DecodeString(payload)
	var values map[string]json.RawMessage
	var claims VAPIDClaims
	var expiration *int64
	if err != nil || json.Unmarshal(raw, &values) != nil ||
		json.Unmarshal(values["aud"], &claims.Aud) != nil || claims.Aud != expectedAudience ||
		json.Unmarshal(values["exp"], &expiration) != nil || expiration == nil ||
		*expiration <= now.Unix() || *expiration > now.Add(MaxVAPIDExpiration).Unix() {
		return VAPIDClaims{}, ErrInvalidVAPIDToken
	}
	if subject, ok := values["sub"]; ok && (json.Unmarshal(subject, &claims.Sub) != nil || ValidateVAPIDSubject(claims.Sub) != nil) {
		return VAPIDClaims{}, ErrInvalidVAPIDToken
	}
	claims.Exp = *expiration
	return claims, nil
}

// String redacts the credentials of minishlink/web-push VAPID::createVapidKeys.
func (v VAPIDKeyPair) String() string { return "VAPIDKeyPair{[redacted]}" }

// GoString redacts minishlink/web-push VAPID::createVapidKeys credentials in Go syntax.
func (v VAPIDKeyPair) GoString() string { return v.String() }

// Format redacts minishlink/web-push VAPID::createVapidKeys credentials across formatting verbs.
func (v VAPIDKeyPair) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, v.String()) }

// LogValue redacts minishlink/web-push VAPID::createVapidKeys credentials in structured logs.
func (v VAPIDKeyPair) LogValue() slog.Value { return slog.StringValue(v.String()) }

// MarshalText redacts minishlink/web-push VAPID::createVapidKeys credentials in text.
func (v VAPIDKeyPair) MarshalText() ([]byte, error) { return []byte(v.String()), nil }

// MarshalJSON redacts minishlink/web-push VAPID::createVapidKeys credentials in JSON.
func (v VAPIDKeyPair) MarshalJSON() ([]byte, error) { return json.Marshal(v.String()) }

// String redacts the credentials of minishlink/web-push VAPID::validate.
func (v VAPIDConfig) String() string { return "VAPIDConfig{[redacted]}" }

// GoString redacts minishlink/web-push VAPID::validate credentials in Go syntax.
func (v VAPIDConfig) GoString() string { return v.String() }

// Format redacts minishlink/web-push VAPID::validate credentials across formatting verbs.
func (v VAPIDConfig) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, v.String()) }

// LogValue redacts minishlink/web-push VAPID::validate credentials in structured logs.
func (v VAPIDConfig) LogValue() slog.Value { return slog.StringValue(v.String()) }

// MarshalText redacts minishlink/web-push VAPID::validate credentials in text.
func (v VAPIDConfig) MarshalText() ([]byte, error) { return []byte(v.String()), nil }

// MarshalJSON redacts minishlink/web-push VAPID::validate credentials in JSON.
func (v VAPIDConfig) MarshalJSON() ([]byte, error) { return json.Marshal(v.String()) }

// String redacts the credentials of minishlink/web-push VAPID::validate.
func (v ValidatedVAPID) String() string { return "ValidatedVAPID{[redacted]}" }

// GoString redacts minishlink/web-push VAPID::validate credentials in Go syntax.
func (v ValidatedVAPID) GoString() string { return v.String() }

// Format redacts minishlink/web-push VAPID::validate credentials across formatting verbs.
func (v ValidatedVAPID) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, v.String()) }

// LogValue redacts minishlink/web-push VAPID::validate credentials in structured logs.
func (v ValidatedVAPID) LogValue() slog.Value { return slog.StringValue(v.String()) }

// MarshalText redacts minishlink/web-push VAPID::validate credentials in text.
func (v ValidatedVAPID) MarshalText() ([]byte, error) { return []byte(v.String()), nil }

// MarshalJSON redacts minishlink/web-push VAPID::validate credentials in JSON.
func (v ValidatedVAPID) MarshalJSON() ([]byte, error) { return json.Marshal(v.String()) }
