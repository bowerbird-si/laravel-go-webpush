package webpush

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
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
	for _, address := range []string{"127.0.0.1", "::ffff:169.254.169.254", "localhost", "100.64.0.1"} {
		if conn, err := dial(t.Context(), "tcp", net.JoinHostPort(address, "443")); !errors.Is(err, ErrEndpointBlocked) {
			if conn != nil {
				_ = conn.Close()
			}
			t.Fatalf("unsafe address was not blocked: %v", err)
		}
	}
	for _, address := range []string{
		"100::1", "100:0:0:1::1", "2001::1", "2001:2::1", "2001:20::1", "2001:db8::1",
		"2002:a00:1::1", "3fff::1", "5f00::1", "64:ff9b::a00:1", "64:ff9b:1::1", "fec0::1",
	} {
		addr := net.JoinHostPort(address, "443")
		if _, err := ValidateEndpoint("https://" + addr); !errors.Is(err, ErrEndpointBlocked) {
			t.Errorf("URL validation accepted special-purpose address %s: %v", address, err)
		}
		if conn, err := dial(t.Context(), "tcp", addr); !errors.Is(err, ErrEndpointBlocked) {
			if conn != nil {
				_ = conn.Close()
			}
			t.Errorf("dialer accepted special-purpose address %s: %v", address, err)
		}
	}
}

func TestSafeDialValidatesWholeDNSAnswerAndFallsBack(t *testing.T) {
	publicV6 := net.ParseIP("2606:4700::1111")
	publicV4 := net.ParseIP("8.8.8.8")
	for _, test := range []struct {
		name string
		ips  []net.IP
		want []string
		err  error
	}{
		{"mixed", []net.IP{publicV6, net.ParseIP("2001:2::1"), publicV4}, nil, ErrEndpointBlocked},
		{"fallback", []net.IP{publicV6, publicV4}, []string{"[2606:4700::1111]:443", "8.8.8.8:443"}, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			var actual []string
			lookup := func(_ context.Context, host string) ([]net.IPAddr, error) {
				if host != "app.example.com" {
					t.Fatalf("lookup got unexpected hostname %q", host)
				}
				var addresses []net.IPAddr
				for _, ip := range test.ips {
					addresses = append(addresses, net.IPAddr{IP: ip})
				}
				return addresses, nil
			}
			dial := func(_ context.Context, _, addr string) (net.Conn, error) {
				actual = append(actual, addr)
				if addr == "[2606:4700::1111]:443" {
					return nil, errors.New("synthetic IPv6 connection failure")
				}
				client, server := net.Pipe()
				t.Cleanup(func() { _ = server.Close() })
				return client, nil
			}
			conn, err := safeDialContext(time.Second, lookup, dial)(t.Context(), "tcp", "app.example.com:443")
			if conn != nil {
				defer conn.Close()
			}
			if !errors.Is(err, test.err) || (conn == nil) != (err != nil) || !slices.Equal(actual, test.want) {
				t.Fatalf("dial attempts %v and error %v, want %v and %v", actual, err, test.want, test.err)
			}
		})
	}
}

func TestVAPIDRejectsInvalidSubjectsAndJWTs(t *testing.T) {
	for _, subject := range []string{
		"mailto:notifications", "mailto:@example.com", "mailto:notifications@", "mailto:a@b@example.com",
		"mailto:a@example..com", "mailto:a@-example.com", "mailto:a@example", "mailto:a@example.com?subject=demo",
		"mailto:nötifications@example.com", "mailto:a%0a@example.com", "mailto:a..b@example.com",
	} {
		if err := ValidateVAPIDSubject(subject); !errors.Is(err, ErrInvalidSubject) {
			t.Fatalf("accepted malformed VAPID contact URI %q", subject)
		}
	}
	vapid, err := ValidateVAPID(testVAPIDConfig())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0)
	const header = `{"typ":"JWT","alg":"ES256"}`
	claims := fmt.Sprintf(`{"aud":%q,"exp":%d`, testOrigin, now.Unix()+600)
	for _, subject := range []string{`null`, `{}`, `""`, `"mailto:bad"`, `"http://app.example.com"`} {
		token := signTestJWT(t, vapid.key, header, claims+`,"sub":`+subject+"}")
		if _, err := VerifyVAPIDJWT(token, vapid.rawPublicKey, testOrigin, now); !errors.Is(err, ErrInvalidVAPIDToken) {
			t.Fatalf("authenticated JWT accepted invalid subject claim %s", subject)
		}
	}
	valid := signTestJWT(t, vapid.key, header, claims+"}")
	oversized := signTestJWT(t, vapid.key, header, claims+`,"padding":"`+strings.Repeat("x", 4096)+`"}`)
	for _, token := range []string{oversized, valid + "A", valid[:len(valid)-1]} {
		if _, err := VerifyVAPIDJWT(token, vapid.rawPublicKey, testOrigin, now); !errors.Is(err, ErrInvalidVAPIDToken) {
			t.Fatal("JWT length validation failed")
		}
	}
	if _, err := VerifyVAPIDJWT(valid, vapid.rawPublicKey, testOrigin, now); err != nil {
		t.Fatalf("optional subject was required: %v", err)
	}
}

func TestVAPIDPEMRejectsTrailingDER(t *testing.T) {
	vapid, err := ValidateVAPID(testVAPIDConfig())
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []struct {
		label   string
		marshal func() ([]byte, error)
	}{
		{"PRIVATE KEY", func() ([]byte, error) { return x509.MarshalPKCS8PrivateKey(vapid.key) }},
		{"EC PRIVATE KEY", func() ([]byte, error) { return x509.MarshalECPrivateKey(vapid.key) }},
	} {
		der, err := format.marshal()
		if err != nil {
			t.Fatal(err)
		}
		withTrailing := pem.EncodeToMemory(&pem.Block{Type: format.label, Bytes: append(der, 0)})
		if _, err := ValidateVAPID(VAPIDConfig{Subject: testSubject, PEM: withTrailing}); !errors.Is(err, ErrInvalidPEM) {
			t.Fatalf("accepted trailing DER in %s", format.label)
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
