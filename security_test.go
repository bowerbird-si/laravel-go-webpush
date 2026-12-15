package webpush

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestEndpointSSRFValidation(t *testing.T) {
	for _, raw := range []string{
		"", "http://push.example.com", "https://10.0.0.1", "https://172.16.0.1", "https://192.168.0.1",
		"https://127.0.0.1", "https://127.0.0.1.", "https://[::1]", "https://[fc00::1]", "https://[fe80::1]",
		"https://169.254.169.254", "https://100.64.0.1", "https://[::ffff:127.0.0.1]", "https://[::ffff:169.254.169.254]",
		"https://localhost", "https://sub.localhost", "https://LOCALHOST.", "https://sub.LOCALHOST.",
		"https://user:dummy@push.example.com", testOrigin + "#fragment", testOrigin + "#",
		testOrigin + "/\n", testOrigin + "/\x00", testOrigin + "/\x7f", testOrigin + "/path space",
		testOrigin + "\\@localhost/path", testOrigin + "/" + strings.Repeat("x", MaxEndpointLength),
		"https://[fe80::1%25zone]", "https://[2606:4700::1%25zone]", "https://[push.example.com]",
		"https://[64:ff9b::a00:1]", "https://[64:ff9b:1::1]", "https://192.0.0.1", "https://192.0.2.1",
		"https://198.51.100.1", "https://203.0.113.1", "https://[2001:db8::1]", "https://198.18.0.1",
		"https://255.255.255.255", "https://0.0.0.0", "https://224.0.0.1", "https://[ff02::1]",
		testOrigin + ":0", testOrigin + ":65536", testOrigin + ":", "https://%70ush.example.com",
	} {
		if _, err := ValidateEndpoint(raw); !errors.Is(err, ErrInvalidEndpoint) && !errors.Is(err, ErrEndpointBlocked) {
			t.Errorf("endpoint validation did not reject %q", raw)
		}
	}
	for input, want := range map[string]string{
		"HTTPS://PUSH.EXAMPLE.COM:443/private?q=1":                                  testOrigin,
		testOrigin + ":0443/private":                                                testOrigin,
		testOrigin + ":8443/private":                                                testOrigin + ":8443",
		testOrigin + "/" + strings.Repeat("x", MaxEndpointLength-len(testOrigin)-1): testOrigin,
	} {
		if got, err := EndpointOrigin(input); got != want || err != nil {
			t.Errorf("origin mismatch: got %q, want %q, err %v", got, want, err)
		}
	}
}

func TestDialRejectsBlockedAddresses(t *testing.T) {
	dial := newSafeDialContext(time.Second)
	for _, addr := range []string{"127.0.0.1:80", "[::ffff:169.254.169.254]:80", "localhost:80", "100.64.0.1:80"} {
		if conn, err := dial(t.Context(), "tcp", addr); !errors.Is(err, ErrEndpointBlocked) {
			if conn != nil {
				_ = conn.Close()
			}
			t.Fatalf("unsafe address was not blocked: %v", err)
		}
	}
}

func TestLoopbackClientRestrictsEndpointsAndBypassesProxy(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(201)
	}))
	defer server.Close()
	testHTTP := server.Client()
	transport := testHTTP.Transport.(*http.Transport)
	var proxyCalled atomic.Bool
	transport.Proxy = func(*http.Request) (*url.URL, error) {
		proxyCalled.Store(true)
		return nil, errors.New("proxy should never be called")
	}
	client := testClient(t, WithLoopbackTesting(testHTTP))
	report, err := client.SendOne(t.Context(), Subscription{Endpoint: server.URL}, nil, nil, nil)
	if err != nil || !report.IsSuccess() || proxyCalled.Load() {
		t.Fatalf("loopback delivery or proxy isolation failed: %v", err)
	}
	for _, endpoint := range []string{
		"https://127.0.0.2", "https://[::ffff:127.0.0.1]", "https://localhost",
		"https://10.0.0.1", testOrigin,
	} {
		if _, err := client.PrepareRequest(t.Context(), Subscription{Endpoint: endpoint}, nil, nil, nil); err == nil {
			t.Errorf("loopback mode accepted %q", endpoint)
		}
	}
	for _, input := range []string{"http://127.0.0.1:80/path", "http://[::1]:80/path", "https://[::1]:443/path"} {
		u, err := validateEndpoint(input, true)
		if err != nil || strings.Contains(endpointOrigin(u), net.JoinHostPort(u.Hostname(), u.Port())) {
			t.Errorf("loopback default port normalization failed: %v", err)
		}
	}
}

func TestRedirectDoesNotLeakJWT(t *testing.T) {
	var redirected atomic.Bool
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Store(true)
		w.WriteHeader(201)
	}))
	defer target.Close()
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "vapid t=") {
			t.Error("initial push omitted VAPID")
		}
		http.Redirect(w, r, target.URL+"/different", http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	client := testClient(t, WithLoopbackTesting(source.Client()), WithVAPID(testVAPIDConfig()))
	sub := testSubscription(source.URL + "/capability?secret=1")
	report, err := client.SendOne(t.Context(), sub, []byte("test"), nil, nil)
	if !errors.Is(err, ErrRedirectBlocked) || report.StatusCode != 307 || report.IsSuccess() || redirected.Load() {
		t.Fatalf("redirect was not blocked: %v", report)
	}
}

func TestSecretRedaction(t *testing.T) {
	const secretPath = "/capability-private?secret-query=marker"
	const pemPath = "private-vapid-path-marker"
	const pemMarker = "pem-private-marker"
	cfg := VAPIDConfig{Subject: testSubject, PublicKey: vectorReceiverPublic, PrivateKey: vectorReceiverPrivate, PEMFile: pemPath, PEM: []byte(pemMarker)}
	vapid, err := ValidateVAPID(testVAPIDConfig())
	if err != nil {
		t.Fatal(err)
	}
	client := testClient(t, WithVAPID(testVAPIDConfig()), WithReuseVAPIDHeaders(true))
	sub := testSubscription(testOrigin + secretPath)
	if err := client.QueueNotification(sub, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	req, err := client.PrepareRequest(t.Context(), sub, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	jwt := tokenFromHeader(req.Header.Get("Authorization"))
	if jwt == "" {
		t.Fatal("missing redaction test token")
	}
	_, endpointErr := ValidateEndpoint(sub.Endpoint + "#")
	_, pemErr := ValidateVAPID(cfg)
	_, jwtErr := VerifyVAPIDJWT(jwt, nil, testOrigin, time.Now())
	report := MessageSentReport{Endpoint: sub.Endpoint, StatusCode: 500, Reason: jwt, ResponseBody: []byte(jwt), Err: errors.New(jwt)}
	pair := VAPIDKeyPair{cfg.PublicKey, cfg.PrivateKey}
	secrets := []string{cfg.PrivateKey, vectorSenderPrivate, vectorReceiverPublic, vapid.PublicKeyBase64URL(),
		jwt, vectorAuth, secretPath, "secret-query", pemPath, pemMarker}
	values := []any{cfg, &cfg, vapid, *vapid, client, *client, sub, &sub, endpointErr, pemErr, jwtErr, report, &report, pair, &pair}
	for _, value := range values {
		var log bytes.Buffer
		slog.New(slog.NewJSONHandler(&log, nil)).Info("example", "value", value)
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("could not marshal safe %T: %v", value, err)
		}
		for _, output := range []string{fmt.Sprintf("%v %+v %#v %s", value, value, value, value), log.String(), string(encoded)} {
			for _, secret := range secrets {
				if strings.Contains(output, secret) {
					t.Fatalf("%T leaked a sensitive value", value)
				}
			}
		}
	}
}
