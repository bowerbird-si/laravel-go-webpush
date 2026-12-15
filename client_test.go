package webpush

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t testing.TB, options ...ClientOption) *Client {
	t.Helper()
	c, err := NewClient(options...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.http.CloseIdleConnections)
	return c
}

func testSubscription(url string) Subscription {
	return Subscription{url, vectorReceiverPublic, vectorAuth, EncodingAES128GCM}
}

func testVAPIDConfig() VAPIDConfig {
	return VAPIDConfig{Subject: testSubject, PublicKey: vectorSenderPublic, PrivateKey: vectorSenderPrivate}
}

func TestFlushDeliveryReports(t *testing.T) {
	statuses := []int{201, 404, 410, 302, 500, 200}
	seen := make(chan int, len(statuses))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		index, err := strconv.Atoi(strings.TrimPrefix(req.URL.Path, "/"))
		if err != nil || index < 0 || index >= len(statuses) {
			t.Error("unexpected request URL")
			w.WriteHeader(400)
			return
		}
		if req.Method != "POST" || req.Header.Get("TTL") != strconv.Itoa(DefaultTTL) {
			t.Error("unexpected method or TTL")
		}
		body, err := io.ReadAll(req.Body)
		plain, decryptionErr := Decrypt(body, vectorKey(t, vectorReceiverPrivate), vectorAuth, EncodingAES128GCM, nil, nil)
		if err != nil || decryptionErr != nil || !bytes.Equal(plain, []byte{byte(index)}) {
			t.Errorf("push %d had the wrong encrypted body", index)
		}
		seen <- index
		w.WriteHeader(statuses[index])
		if index == len(statuses)-1 {
			_, _ = io.WriteString(w, strings.Repeat("x", 65))
		} else {
			_, _ = io.WriteString(w, "example")
		}
	}))
	defer server.Close()
	client := testClient(t, WithLoopbackTesting(server.Client()), WithMaxResponseBytes(64))
	for i := range statuses {
		payload := []byte{byte(i)}
		if err := client.QueueNotification(testSubscription(server.URL+"/"+strconv.Itoa(i)), payload, nil, nil); err != nil {
			t.Fatal(err)
		}
		payload[0] = 100
	}
	if client.CountPending() != len(statuses) {
		t.Fatal("queue count before flush is incorrect")
	}
	reports, err := client.Flush(t.Context(), 2)
	if err != nil || len(reports) != len(statuses) || client.CountPending() != 0 {
		t.Fatalf("flush did not drain queue: %v", err)
	}
	for i, report := range reports {
		if <-seen != i || report.StatusCode != statuses[i] || report.IsSuccess() != (i == 0) ||
			report.IsSubscriptionExpired() != (i == 1 || i == 2) {
			t.Errorf("unexpected report at index %d: %v", i, report)
		}
		switch i {
		case 3:
			if !errors.Is(report.Err, ErrRedirectBlocked) {
				t.Errorf("redirect report: %v", report.Err)
			}
		case 5:
			if !errors.Is(report.Err, ErrResponseTooLarge) || len(report.ResponseBody) != 0 {
				t.Errorf("response limit: %v", report.Err)
			}
		default:
			if report.Err != nil || string(report.ResponseBody) != "example" {
				t.Errorf("response report: %v", report)
			}
		}
	}
}

func TestFlushPooled(t *testing.T) {
	const count = 6
	var active, peak atomic.Int32
	started := make(chan struct{}, count)
	release := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		n := active.Add(1)
		defer active.Add(-1)
		for p := peak.Load(); p < n && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		started <- struct{}{}
		select {
		case <-release:
			w.WriteHeader(201)
		case <-req.Context().Done():
		}
	}))
	defer server.Close()
	client := testClient(t, WithLoopbackTesting(server.Client()), WithTimeout(5*time.Second))
	for range count {
		if err := client.QueueNotification(Subscription{Endpoint: server.URL}, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	var reports []MessageSentReport
	go func() {
		finished <- client.FlushPooled(ctx, 3, 2, func(r MessageSentReport) {
			reports = append(reports, r)
		})
	}()
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("pool did not start two concurrent requests")
		}
	}
	close(release)
	if err := <-finished; err != nil || len(reports) != count || peak.Load() != 2 || client.CountPending() != 0 {
		t.Fatalf("pooled flush failed: reports=%d peak=%d err=%v", len(reports), peak.Load(), err)
	}
	for _, report := range reports {
		if !report.IsSuccess() {
			t.Error(report)
		}
	}
}

func TestVAPIDReuse(t *testing.T) {
	now := time.Unix(1800000000, 0)
	cfg := testVAPIDConfig()
	client := testClient(t, WithVAPID(cfg), WithReuseVAPIDHeaders(true), WithClock(func() time.Time { return now }))
	extract := func(sub Subscription, auth *VAPIDConfig) string {
		t.Helper()
		req, err := client.PrepareRequest(t.Context(), sub, nil, nil, auth)
		if err != nil {
			t.Fatal(err)
		}
		return req.Header.Get("Authorization")
	}
	sub := testSubscription(testOrigin + "/one")
	first := extract(sub, nil)
	sub.Endpoint = testOrigin + "/two"
	if first == "" || first != extract(sub, nil) {
		t.Fatal("same origin failed to reuse VAPID headers")
	}
	for _, alternative := range []Subscription{
		{Endpoint: testOrigin + ":8443", ContentEncoding: EncodingAES128GCM},
		{Endpoint: testOrigin, ContentEncoding: EncodingAESGCM},
	} {
		if first == extract(alternative, nil) {
			t.Fatal("reused headers with a different origin or encoding")
		}
	}
	override := cfg
	override.PublicKey = vectorReceiverPublic
	override.PrivateKey = vectorReceiverPrivate
	if first == extract(sub, &override) {
		t.Fatal("reused headers with a different signing key")
	}
	override = cfg
	override.Subject = testOrigin + "/contact"
	if first == extract(sub, &override) {
		t.Fatal("reused headers with a different subject")
	}
	now = now.Add(DefaultVAPIDExpiration)
	fresh := extract(sub, nil)
	if first == fresh {
		t.Fatal("reused expired headers")
	}
	if _, err := client.Flush(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	afterFlush := extract(sub, nil)
	if afterFlush == fresh {
		t.Fatal("flush did not clear the cache")
	}
	if err := client.FlushPooled(t.Context(), 0, 0, nil); err != nil {
		t.Fatal(err)
	}
	if extract(sub, nil) == afterFlush {
		t.Fatal("pooled flush did not clear the cache")
	}
}

func TestPrepareRequestLegacyAndMessageOptions(t *testing.T) {
	client := testClient(t, WithVAPID(testVAPIDConfig()), WithAutomaticPaddingDisabled())
	sub := testSubscription(testOrigin + "/legacy")
	sub.ContentEncoding = EncodingAESGCM
	ttl := 0
	opts := SendOptions{TTL: &ttl, Urgency: UrgencyHigh, Topic: "topic_1"}
	req, err := client.PrepareRequest(t.Context(), sub, []byte("body"), &opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	headers := req.Header
	dh, vapid, found := strings.Cut(headers.Get("Crypto-Key"), ";")
	if !found || !strings.HasPrefix(dh, "dh=") || !strings.HasPrefix(vapid, "p256ecdsa=") ||
		headers.Get("TTL") != "0" || headers.Get("Urgency") != "high" || headers.Get("Topic") != "topic_1" {
		t.Fatal("legacy request headers differ")
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatal(err)
	}
	salt := decodeVector(t, strings.TrimPrefix(headers.Get("Encryption"), "salt="))
	public := decodeVector(t, strings.TrimPrefix(dh, "dh="))
	plain, err := Decrypt(body, vectorKey(t, vectorReceiverPrivate), vectorAuth, EncodingAESGCM, salt, public)
	if err != nil || string(plain) != "body" {
		t.Fatalf("legacy request decryption: %v", err)
	}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Topic") != opts.Topic {
			t.Error("declarative message headers differ")
		}
		w.WriteHeader(201)
	}))
	defer server.Close()
	loopback := testClient(t, WithLoopbackTesting(server.Client()))
	msg := NewDeclarativeMessage().Title("News").Navigate(testOrigin).WithOptions(opts)
	report, err := loopback.SendMessage(t.Context(), testSubscription(server.URL), msg, nil)
	if err != nil || !report.IsSuccess() {
		t.Fatalf("send declarative message: %v", err)
	}
}

func TestSendBatchKeepsQueueIsolated(t *testing.T) {
	requests := make(chan string, 4)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.URL.Path
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	client := testClient(t, WithLoopbackTesting(server.Client()))
	pending := testSubscription(server.URL + "/sub/pending")
	first := testSubscription(server.URL + "/sub/first")
	second := testSubscription(server.URL + "/sub/second")
	bad := testSubscription(server.URL + "/sub/malformed")
	bad.AuthToken = "invalid"
	if err := client.QueueNotification(pending, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	reports, err := client.SendBatch(t.Context(), []Subscription{first, bad, second}, []byte("alert"), nil, nil)
	if err != nil || len(reports) != 3 || reports[0].Endpoint != first.Endpoint ||
		reports[0].StatusCode != 201 || reports[1].Endpoint != bad.Endpoint || reports[1].IsSuccess() ||
		!errors.Is(reports[1].Err, ErrInvalidAuthToken) || reports[2].Endpoint != second.Endpoint ||
		reports[2].StatusCode != 201 || client.CountPending() != 1 {
		t.Fatalf("isolated batch delivery failed: %v %v", reports, err)
	}
	reports, err = client.Flush(t.Context(), 0)
	if err != nil || len(reports) != 1 || reports[0].Endpoint != pending.Endpoint || client.CountPending() != 0 {
		t.Fatalf("original queue flush failed: %v", err)
	}
	close(requests)
	var got []string
	for request := range requests {
		got = append(got, request)
	}
	if want := []string{"/sub/first", "/sub/second", "/sub/pending"}; !slices.Equal(got, want) {
		t.Fatalf("requests = %v, want %v", got, want)
	}
}

func TestSendOneKeepsQueueIsolated(t *testing.T) {
	seen := make(chan string, 3)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.URL.Path
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	client := testClient(t, WithLoopbackTesting(server.Client()))
	if err := client.QueueNotification(testSubscription(server.URL+"/pending"), nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	report, err := client.SendOne(t.Context(), testSubscription(server.URL+"/now"), nil, nil, nil)
	if err != nil || !report.IsSuccess() || client.CountPending() != 1 || len(seen) != 1 || <-seen != "/now" {
		t.Fatalf("SendOne did not isolate delivery: %v, %v", report, err)
	}
	if reports, err := client.Flush(t.Context(), 0); err != nil || len(reports) != 1 ||
		!reports[0].IsSuccess() || len(seen) != 1 || <-seen != "/pending" {
		t.Fatalf("pending notification was not flushed: %v", err)
	}
}

func TestSendOneRejectsPayloadWithoutKeys(t *testing.T) {
	client := testClient(t)
	sub := Subscription{Endpoint: testOrigin}
	if report, err := client.SendOne(t.Context(), sub, []byte("alert"), nil, nil); !errors.Is(err, ErrInvalidPublicKey) || report.IsSuccess() {
		t.Fatalf("payload without browser keys: %v, %v", report, err)
	}
}

func TestSendBatchSharedValidationErrors(t *testing.T) {
	client := testClient(t)
	sub := testSubscription(testOrigin + "/sub/1")
	oversized := bytes.Repeat([]byte("a"), MaxPayloadLength+1)
	if _, err := client.SendBatch(t.Context(), []Subscription{sub}, oversized, nil, nil); !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("expected ErrPayloadTooLarge, got %v", err)
	}
	negTTL := -1
	if _, err := client.SendBatch(t.Context(), []Subscription{sub}, nil, &SendOptions{TTL: &negTTL}, nil); !errors.Is(err, ErrInvalidTTL) {
		t.Fatalf("expected ErrInvalidTTL, got %v", err)
	}
	badAuth := VAPIDConfig{Subject: "ftp://invalid.example.com"}
	if _, err := client.SendBatch(t.Context(), []Subscription{sub}, nil, nil, &badAuth); !errors.Is(err, ErrInvalidSubject) {
		t.Fatalf("expected ErrInvalidSubject, got %v", err)
	}
}
