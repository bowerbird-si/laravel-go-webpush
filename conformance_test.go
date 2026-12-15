package webpush

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

type phpCase struct {
	ID       string
	Kind     string
	Input    json.RawMessage
	Expected json.RawMessage
}

func decodePHP[T any](t *testing.T, data []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal("invalid PHP conformance data:", err)
	}
	return value
}

func phpCases(t *testing.T, file string, count int, test func(*testing.T, phpCase)) {
	t.Helper()
	data, err := os.ReadFile("testdata/conformance/" + file + ".json")
	if err != nil {
		t.Fatal(err)
	}
	fixture := decodePHP[struct{ Cases []phpCase }](t, data)
	if len(fixture.Cases) != count {
		t.Fatalf("%s: got %d cases, want %d", file, len(fixture.Cases), count)
	}
	ids := make(map[string]bool, count)
	for _, c := range fixture.Cases {
		if c.ID == "" || ids[c.ID] {
			t.Fatalf("invalid or duplicate case ID %q", c.ID)
		}
		ids[c.ID] = true
		t.Run(c.ID, func(t *testing.T) { test(t, c) })
	}
}

func assertPHP(t *testing.T, got any, want json.RawMessage) {
	t.Helper()
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decodePHP[any](t, data), decodePHP[any](t, want)) {
		t.Fatalf("Go output %s differs from PHP output %s", data, want)
	}
}

func TestPHPEncryption(t *testing.T) {
	phpCases(t, "encryption", 26, func(t *testing.T, c phpCase) {
		switch c.Kind {
		case "constants":
			assertPHP(t, map[string]int{
				"max_payload_length": MaxPayloadLength, "max_compatibility_payload_length": MaxCompatibilityPayloadLength,
			}, c.Expected)
		case "pad_payload":
			in := decodePHP[struct {
				Payload  string
				Max      int             `json:"max_length_to_pad"`
				Encoding ContentEncoding `json:"content_encoding"`
			}](t, c.Input)
			padded, err := PadPayload([]byte(in.Payload), in.Max, in.Encoding)
			if err != nil {
				t.Fatal(err)
			}
			assertPHP(t, map[string]any{"padded_length": len(padded), "padded_b64": base64URL.EncodeToString(padded)}, c.Expected)
		case "deterministic_encrypt":
			testPHPDeterministicEncrypt(t, c)
		case "public_key":
			in := decodePHP[map[string]string](t, c.Input)
			var pub []byte
			if raw := in["public_key_hex"]; raw != "" {
				var err error
				pub, err = hex.DecodeString(raw)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				pub = decodeVector(t, in["public_key_b64"])
			}
			x, y, err := UnserializePublicKey(pub)
			want := decodePHP[struct{ OK bool }](t, c.Expected)
			if !want.OK {
				if !errors.Is(err, ErrInvalidPublicKey) {
					t.Fatalf("compressed point: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			assertPHP(t, map[string]any{"ok": true, "x_hex": hex.EncodeToString(x), "y_hex": hex.EncodeToString(y)}, c.Expected)
			if encoded, err := SerializePublicKey(x, y); err != nil || !bytes.Equal(encoded, pub) {
				t.Fatalf("public key round trip failed: %v", err)
			}
		default:
			t.Fatalf("unhandled case kind %q", c.Kind)
		}
	})
}

func testPHPDeterministicEncrypt(t *testing.T, c phpCase) {
	in := decodePHP[struct {
		Plaintext  string
		Encoding   ContentEncoding `json:"content_encoding"`
		Max        int             `json:"max_length_to_pad"`
		Private    string          `json:"local_private_key"`
		Public     string          `json:"local_public_key"`
		UserPublic string          `json:"user_public_key"`
		Auth       string          `json:"user_auth_token"`
		Salt       string
	}](t, c.Input)
	padded, err := PadPayload([]byte(in.Plaintext), in.Max, in.Encoding)
	if err != nil {
		t.Fatal(err)
	}
	salt, public := decodeVector(t, in.Salt), decodeVector(t, in.Public)
	got, err := DeterministicEncrypt(padded, in.UserPublic, in.Auth, in.Encoding, vectorKey(t, in.Private), salt)
	if err != nil {
		t.Fatal(err)
	}
	header, err := ContentCodingHeader(salt, public, in.Encoding)
	if err != nil || !bytes.Equal(got.ContentCodingHeader, header) {
		t.Fatalf("content coding header differs: %v", err)
	}
	assertPHP(t, map[string]any{
		"content_coding_header_b64": base64URL.EncodeToString(header), "content_coding_header_len": len(header),
		"ciphertext_b64": base64URL.EncodeToString(got.CipherText), "ciphertext_len": len(got.CipherText),
		"body_b64": base64URL.EncodeToString(got.Body), "body_len": len(got.Body),
	}, c.Expected)
	receiver := vectorKey(t, vectorReceiverPrivate)
	if !bytes.Equal(receiver.PublicKey().Bytes(), decodeVector(t, in.UserPublic)) {
		t.Fatal("receiver private key does not match fixture")
	}
	if in.Encoding == EncodingAES128GCM {
		salt, public = nil, nil
	}
	plain, err := Decrypt(got.Body, receiver, in.Auth, in.Encoding, salt, public)
	if err != nil || string(plain) != in.Plaintext {
		t.Fatalf("decryption round trip failed: %v", err)
	}
}

func TestPHPVAPID(t *testing.T) {
	phpCases(t, "vapid", 15, func(t *testing.T, c phpCase) {
		switch c.Kind {
		case "validate":
			in := decodePHP[map[string]string](t, c.Input)
			cfg := VAPIDConfig{Subject: in["subject"], PublicKey: in["publicKey"], PrivateKey: in["privateKey"], PEM: []byte(in["pem"])}
			key, err := ValidateVAPID(cfg)
			want := decodePHP[struct{ OK bool }](t, c.Expected)
			if !want.OK {
				wantErr := map[string]error{
					"vapid-validate-missing-subject":     ErrInvalidSubject,
					"vapid-validate-missing-public-key":  ErrInvalidPublicKey,
					"vapid-validate-bad-public-key-len":  ErrInvalidPublicKey,
					"vapid-validate-missing-private-key": ErrInvalidPrivateKey,
					"vapid-validate-bad-private-key-len": ErrInvalidPrivateKey,
					"vapid-validate-invalid-pem":         ErrInvalidPEM,
				}[c.ID]
				if wantErr == nil || !errors.Is(err, wantErr) {
					t.Fatalf("got %v, want %v", err, wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			expected := decodePHP[struct {
				Subject string
				Public  string `json:"public_key_b64"`
				Length  int    `json:"public_key_len"`
			}](t, c.Expected)
			public := decodeVector(t, key.PublicKeyBase64URL())
			if key.Subject() != expected.Subject || key.PublicKeyBase64URL() != expected.Public || len(public) != expected.Length {
				t.Fatal("PHP VAPID identity differs")
			}
			now := time.Unix(1800000000, 0)
			headers, err := VAPIDHeadersAt(now, testOrigin, key, EncodingAES128GCM, nil)
			if err != nil {
				t.Fatal(err)
			}
			claims, err := VerifyVAPIDJWT(tokenFromHeader(headers["Authorization"]), public, testOrigin, now)
			if err != nil || claims.Sub != expected.Subject {
				t.Fatalf("VAPID signing round trip: %v", err)
			}
			if len(cfg.PEM) != 0 {
				path := t.TempDir() + "/vapid.pem"
				if err := os.WriteFile(path, cfg.PEM, 0600); err != nil {
					t.Fatal(err)
				}
				fromFile, err := ValidateVAPID(VAPIDConfig{Subject: cfg.Subject, PEMFile: path})
				if err != nil || fromFile.PublicKeyBase64URL() != key.PublicKeyBase64URL() {
					t.Fatalf("PEM file validation: %v", err)
				}
			}
		case "headers":
			testPHPVAPIDHeaders(t, c)
		case "expiration_clamp":
			in := decodePHP[struct {
				Requested *int64 `json:"requested_expiration"`
			}](t, c.Input)
			var expiration *time.Time
			if in.Requested != nil {
				value := time.Unix(*in.Requested, 0)
				expiration = &value
			}
			now := time.Unix(1763059844, 0)
			vapid, err := ValidateVAPID(testVAPIDConfig())
			if err != nil {
				t.Fatal(err)
			}
			headers, err := VAPIDHeadersAt(now, testOrigin, vapid, EncodingAES128GCM, expiration)
			if err != nil {
				t.Fatal(err)
			}
			claims, err := VerifyVAPIDJWT(tokenFromHeader(headers["Authorization"]), vapid.rawPublicKey, testOrigin, now)
			if err != nil {
				t.Fatal(err)
			}
			assertPHP(t, map[string]int64{"exp_delta_seconds": claims.Exp - now.Unix()}, c.Expected)
		case "create_keys":
			pair, err := GenerateVAPIDKeys()
			if err != nil {
				t.Fatal(err)
			}
			pub, priv := decodeVector(t, pair.PublicKey), decodeVector(t, pair.PrivateKey)
			if _, err := ValidateVAPID(VAPIDConfig{Subject: testSubject, PublicKey: pair.PublicKey, PrivateKey: pair.PrivateKey}); err != nil {
				t.Fatal(err)
			}
			assertPHP(t, map[string]any{
				"public_key_raw_len": len(pub), "public_key_prefix_hex": hex.EncodeToString(pub[:1]),
				"private_key_raw_len": len(priv), "has_padding_chars": strings.Contains(pair.PublicKey+pair.PrivateKey, "="),
			}, c.Expected)
		default:
			t.Fatalf("unhandled case kind %q", c.Kind)
		}
	})
}

func testPHPVAPIDHeaders(t *testing.T, c phpCase) {
	in := decodePHP[struct {
		Subject, Audience string
		Public            string          `json:"public_key"`
		Private           string          `json:"private_key"`
		Encoding          ContentEncoding `json:"content_encoding"`
		Expiration        int64
	}](t, c.Input)
	key, err := ValidateVAPID(VAPIDConfig{Subject: in.Subject, PublicKey: in.Public, PrivateKey: in.Private})
	if err != nil {
		t.Fatal(err)
	}
	expires := time.Unix(in.Expiration, 0)
	now := expires.Add(-time.Hour)
	headers, err := VAPIDHeadersAt(now, in.Audience, key, in.Encoding, &expires)
	if err != nil {
		t.Fatal(err)
	}
	scheme, _, _ := strings.Cut(headers["Authorization"], " ")
	_, k, _ := strings.Cut(headers["Authorization"], ", k=")
	token := tokenFromHeader(headers["Authorization"])
	parts := strings.Split(token, ".")
	claims, err := VerifyVAPIDJWT(token, key.rawPublicKey, in.Audience, now)
	if err != nil || claims.Sub != in.Subject || claims.Exp != in.Expiration || len(parts) != 3 {
		t.Fatalf("VAPID signature or claims failed verification: %v", err)
	}
	assertPHP(t, map[string]any{
		"scheme": scheme, "k_param": phpNullable(k), "crypto_key": phpNullable(headers["Crypto-Key"]),
		"jwt_header_b64": parts[0], "jwt_payload_b64": parts[1],
		"jwt_header": json.RawMessage(decodeVector(t, parts[0])), "jwt_payload": claims,
		"signature_raw_len": len(decodeVector(t, parts[2])),
	}, c.Expected)
}

func phpNullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func TestPHPDelivery(t *testing.T) {
	phpCases(t, "delivery", 21, func(t *testing.T, c phpCase) {
		switch c.Kind {
		case "subscription_create":
			sub, err := SubscriptionFromJSON(c.Input)
			want := decodePHP[struct{ OK bool }](t, c.Expected)
			if !want.OK {
				if !errors.Is(err, ErrUnsupportedContentEncoding) {
					t.Fatalf("invalid content encoding: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			assertPHP(t, map[string]any{
				"ok": true, "endpoint": sub.Endpoint, "public_key": phpNullable(sub.PublicKey),
				"auth_token": phpNullable(sub.AuthToken), "content_encoding": phpNullable(string(sub.ContentEncoding)),
			}, c.Expected)
		case "default_options":
			client := testClient(t)
			opts := client.DefaultOptions()
			assertPHP(t, map[string]any{
				"default_options": map[string]any{
					"TTL": opts.TTL, "urgency": phpNullable(string(opts.Urgency)), "topic": phpNullable(opts.Topic),
					"batchSize": opts.BatchSize, "requestConcurrency": opts.RequestConcurrency, "contentType": opts.ContentType,
				},
				"automatic_padding": client.AutomaticPadding(), "is_automatic_padding": client.AutomaticPadding() > 0,
				"reuse_vapid_headers": client.ReuseVAPIDHeaders(),
			}, c.Expected)
		case "automatic_padding":
			want := decodePHP[map[string]json.RawMessage](t, c.Expected)
			for name, opt := range map[string]ClientOption{
				"false": WithAutomaticPaddingDisabled(), "true": nil, "custom_512": WithAutomaticPadding(512),
			} {
				padding := testClient(t, opt).AutomaticPadding()
				assertPHP(t, map[string]any{"value": padding, "enabled": padding > 0}, want[name])
			}
			for _, invalid := range []int{-1, MaxPayloadLength + 1} {
				if _, err := NewClient(WithAutomaticPadding(invalid)); !errors.Is(err, ErrInvalidPadding) {
					t.Fatalf("invalid padding accepted: %v", err)
				}
			}
		case "delivery_request":
			testPHPRequest(t, c)
		case "payload_limit":
			in := decodePHP[struct {
				Length int `json:"payload_length"`
			}](t, c.Input)
			want := decodePHP[struct{ Rejected bool }](t, c.Expected)
			err := testClient(t).QueueNotification(testSubscription(testOrigin+"/sub/1"), make([]byte, in.Length), nil, nil)
			if !want.Rejected || !errors.Is(err, ErrPayloadTooLarge) {
				t.Fatalf("payload size limit: %v", err)
			}
		case "report_classification":
			testPHPReport(t, c)
		case "batch_and_reuse":
			testPHPBatch(t, c)
		default:
			t.Fatalf("unhandled case kind %q", c.Kind)
		}
	})
}

func readPHPOptions(t *testing.T, raw json.RawMessage) SendOptions {
	t.Helper()
	if len(raw) == 0 || bytes.Equal(raw, []byte("[]")) {
		return SendOptions{}
	}
	return decodePHP[SendOptions](t, raw)
}

func testPHPRequest(t *testing.T, c phpCase) {
	hasInput := len(c.Input) != 0
	if !hasInput {
		c.Input = json.RawMessage("{}")
	}
	in := decodePHP[struct {
		Endpoint string
		Encoding ContentEncoding `json:"content_encoding"`
		Payload  *string
		Padding  int `json:"automatic_padding"`
		Options  json.RawMessage
		Status   int `json:"response_status"`
	}](t, c.Input)
	opts := readPHPOptions(t, in.Options)
	var payload []byte
	if in.Payload != nil {
		payload = []byte(*in.Payload)
	}
	if !hasInput {
		msg := NewDeclarativeMessage().Title("Alert").Navigate("https://example.com/alerts/1")
		var err error
		payload, err = msg.Payload()
		if err != nil {
			t.Fatal(err)
		}
		opts = msg.SendOptions()
		in.Endpoint, in.Encoding, in.Status = testOrigin+"/sub/decl", EncodingAES128GCM, http.StatusCreated
	}
	sub := testSubscription(in.Endpoint)
	sub.ContentEncoding = in.Encoding
	settings := []ClientOption{WithAutomaticPadding(in.Padding), WithVAPID(testVAPIDConfig())}
	client := testClient(t, settings...)
	prepared, err := client.PrepareRequest(t.Context(), sub, payload, &opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(prepared.Body)
	if err != nil {
		t.Fatal(err)
	}
	prepared.Body.Close()
	want := decodePHP[map[string]json.RawMessage](t, c.Expected)
	check := func(r *http.Request, length int) {
		t.Helper()
		h := r.Header
		values := map[string]any{
			"method": r.Method, "uri": in.Endpoint, "content_type": h.Get("Content-Type"),
			"content_encoding": h.Get("Content-Encoding"), "content_length": strconv.FormatInt(r.ContentLength, 10),
			"body_length": length, "ttl": h.Get("TTL"), "urgency": h.Get("Urgency"), "topic": h.Get("Topic"),
			"has_authorization_vapid":   strings.HasPrefix(h.Get("Authorization"), "vapid t="),
			"has_authorization_webpush": strings.HasPrefix(h.Get("Authorization"), "WebPush "),
			"has_crypto_key":            h.Get("Crypto-Key") != "", "has_encryption_header": h.Get("Encryption") != "",
			"has_encryption_salt_header":      strings.HasPrefix(h.Get("Encryption"), "salt="),
			"crypto_key_has_dh_and_p256ecdsa": strings.HasPrefix(h.Get("Crypto-Key"), "dh=") && strings.Contains(h.Get("Crypto-Key"), ";p256ecdsa="),
			"has_content_type":                h.Get("Content-Type") != "", "has_content_encoding": h.Get("Content-Encoding") != "",
		}
		for name, expected := range want {
			if name != "report" {
				assertPHP(t, values[name], expected)
			}
		}
	}
	if prepared.URL.String() != in.Endpoint {
		t.Fatal("prepared endpoint differs from the fixture")
	}
	if prepared.Header.Get("Content-Length") != strconv.Itoa(len(body)) {
		t.Fatal("prepared Content-Length header differs from the wire body")
	}
	check(prepared, len(body))

	type requestData struct {
		request *http.Request
		length  int
		err     error
	}
	requests := make(chan requestData, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wire, readErr := io.ReadAll(r.Body)
		requests <- requestData{r.Clone(r.Context()), len(wire), readErr}
		w.WriteHeader(in.Status)
	}))
	defer server.Close()
	client = testClient(t, append(settings, WithLoopbackTesting(server.Client()))...)
	sub.Endpoint = server.URL + prepared.URL.RequestURI()
	report, err := client.SendOne(t.Context(), sub, payload, &opts, nil)
	if err != nil || report.StatusCode != in.Status {
		t.Fatalf("loopback delivery: %v, %v", report, err)
	}
	wire := <-requests
	if wire.err != nil || wire.request.URL.RequestURI() != prepared.URL.RequestURI() {
		t.Fatalf("loopback request did not match prepared path: %v", wire.err)
	}
	check(wire.request, wire.length)
	if raw, ok := want["report"]; ok {
		expected := decodePHP[map[string]json.RawMessage](t, raw)
		actual := map[string]any{
			"success": report.IsSuccess(), "expired": report.IsSubscriptionExpired(),
			"status_code": report.StatusCode, "reason": report.Reason,
		}
		for name, value := range expected {
			assertPHP(t, actual[name], value)
		}
	}
}

func testPHPReport(t *testing.T, c phpCase) {
	want := decodePHP[struct {
		Endpoint, Reason string
		Status           *int `json:"status_code"`
	}](t, c.Expected)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(*want.Status)
		_, _ = io.WriteString(w, "synthetic response")
	}))
	defer server.Close()
	client := testClient(t, WithLoopbackTesting(server.Client()))
	if want.Status == nil {
		server.Close()
	}
	sub := testSubscription(server.URL + strings.TrimPrefix(want.Endpoint, testOrigin))
	report, err := client.SendOne(t.Context(), sub, nil, nil, nil)
	if (err != nil && (want.Status != nil || !errors.Is(err, errRequestFailed))) || report.Endpoint != sub.Endpoint {
		t.Fatalf("delivery report: %v, %v", report, err)
	}
	var status any = report.StatusCode
	reason := report.Reason
	if want.Status == nil {
		// The core protects transport error details from disclosure.
		if report.StatusCode != 0 || !errors.Is(report.Err, errRequestFailed) || reason != errRequestFailed.Error() || want.Reason != "connection refused" {
			t.Fatalf("unexpected transport report: %v", report)
		}
		reason, status = want.Reason, nil
	} else if string(report.ResponseBody) != "synthetic response" {
		t.Fatal("report omitted response body")
	}
	assertPHP(t, map[string]any{
		"success": report.IsSuccess(), "expired": report.IsSubscriptionExpired(), "status_code": status,
		"reason": reason, "endpoint": testOrigin + strings.TrimPrefix(report.Endpoint, server.URL),
	}, c.Expected)
	diagnostic, err := report.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	expectedJSON, err := json.Marshal(map[string]any{
		"success": report.IsSuccess(), "expired": report.IsSubscriptionExpired(),
		"reason": report.Reason, "endpoint": server.URL, "payload": "",
	})
	if err != nil || !bytes.Equal(diagnostic, expectedJSON) {
		t.Fatal("unexpected report diagnostic JSON contract")
	}
}

func testPHPBatch(t *testing.T, c phpCase) {
	auth := make(chan string, 3)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth <- r.Header.Get("Authorization")
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	client := testClient(t, WithLoopbackTesting(server.Client()), WithVAPID(testVAPIDConfig()), WithReuseVAPIDHeaders(true))
	for i := range 3 {
		if err := client.QueueNotification(testSubscription(server.URL+"/sub/"+strconv.Itoa(i)), nil, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	pending := client.CountPending()
	reports, err := client.Flush(t.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	close(auth)
	allOK, reused, seen := true, true, 0
	var first string
	for header := range auth {
		if seen == 0 {
			first = header
		}
		seen++
		reused = reused && header != "" && header == first
	}
	for _, report := range reports {
		allOK = allOK && report.IsSuccess()
	}
	assertPHP(t, map[string]any{
		"pending_before_flush": pending, "pending_after_flush": client.CountPending(),
		"report_count": len(reports), "all_succeeded": allOK, "reused_same_authorization_header": reused && seen == 3,
	}, c.Expected)
}

func TestPHPMessages(t *testing.T) {
	phpCases(t, "messages", 10, func(t *testing.T, c phpCase) {
		var msg PayloadMessage
		switch c.ID {
		case "message-webpush-empty":
			msg = NewMessage()
		case "message-webpush-full":
			ttl := 300
			msg = NewMessage().Title("New order").Action("View", "view_order").
				Action("Dismiss", "dismiss_order", "/icons/close.png").Badge("/icons/badge.png").
				Body("Order #42 is ready").Dir("ltr").Icon("/icons/order.png").Image("/images/preview.jpg").
				Lang("en").Renotify(true).RequireInteraction(true).Tag("order-42").Vibrate(100, 50, 100).
				Data(map[string]int{"order_id": 42}).WithOptions(SendOptions{TTL: &ttl, Urgency: UrgencyHigh, Topic: "orders"})
		case "message-webpush-falsy-filtering":
			msg = NewMessage().Title("Filter check").Badge("0").Body("").Renotify(false).RequireInteraction(false).
				Vibrate().Data(map[string]int{"count": 0})
		case "message-declarative-minimal":
			msg = NewDeclarativeMessage().Title("Minimal alert").Navigate("https://example.com/alerts/1")
		case "message-declarative-full":
			ttl := 600
			msg = NewDeclarativeMessage().Title("System update").Action("Open", "open_update", "https://example.com/updates/9").
				Action("Later", "snooze", "https://example.com/snooze", "/snooze.png").Badge("/badge.png").
				Body("Version 2 is live").Dir("rtl").Icon("/icon.png").Image("/banner.png").Lang("ar").
				Navigate("https://example.com/updates/9").Renotify(true).RequireInteraction(true).Silent(true).
				Tag("sys-update").Timestamp(1763059844).Vibrate(200, 100).Data(map[string]string{"release": "2.0"}).
				Mutable(true).WithOptions(SendOptions{TTL: &ttl})
		case "message-declarative-mutable-false-and-falsy":
			msg = NewDeclarativeMessage().Title("Immutable alert").Navigate("https://example.com").
				Mutable(false).Silent(false).Timestamp(0).Body("").Icon("0").Vibrate()
		case "message-declarative-missing-title":
			msg = NewDeclarativeMessage().Navigate("https://example.com")
		case "message-declarative-blank-title":
			msg = NewDeclarativeMessage().Title(" ").Navigate("https://example.com")
		case "message-declarative-missing-navigate":
			msg = NewDeclarativeMessage().Title("Alert")
		case "message-declarative-blank-navigate":
			msg = NewDeclarativeMessage().Title("Alert").Navigate(" ")
		default:
			t.Fatalf("unhandled message fixture %q", c.ID)
		}
		payload, err := msg.Payload()
		if c.Kind == "declarative_validation_error" {
			want := decodePHP[struct {
				Failed bool
				Error  string `json:"php_error"`
			}](t, c.Expected)
			target := ErrNavigateRequired
			if strings.Contains(want.Error, "\"title\"") {
				target = ErrTitleRequired
			}
			if !want.Failed || !errors.Is(err, target) || !errors.Is(msg.Validate(), target) {
				t.Fatalf("expected %v, got %v", target, err)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := msg.Validate(); err != nil {
			t.Fatal(err)
		}
		opts := msg.SendOptions()
		values := map[string]any{}
		if opts.TTL != nil {
			values["TTL"] = *opts.TTL
		}
		if opts.Urgency != "" {
			values["urgency"] = opts.Urgency
		}
		if opts.Topic != "" {
			values["topic"] = opts.Topic
		}
		if opts.ContentType != "" {
			values["contentType"] = opts.ContentType
		}
		var options any = values
		if len(values) == 0 {
			options = []any{}
		}
		assertPHP(t, map[string]any{"array": json.RawMessage(payload), "options": options}, c.Expected)
	})
}
