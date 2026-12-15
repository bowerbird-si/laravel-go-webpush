package webpush

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestPadPayload(t *testing.T) {
	for _, enc := range []ContentEncoding{EncodingAESGCM, EncodingAES128GCM} {
		for _, size := range []int{0, 1, 2820, 4078, 4079} {
			for _, target := range []int{-1, 0, 2, 2820, 4078, 4079} {
				plain := bytes.Repeat([]byte{0xa5}, size)
				padded, err := PadPayload(plain, target, enc)
				switch {
				case size > MaxPayloadLength:
					if !errors.Is(err, ErrPayloadTooLarge) {
						t.Fatalf("payload size %d: %v", size, err)
					}
				case target < 0 || target > MaxPayloadLength:
					if !errors.Is(err, ErrInvalidPadding) {
						t.Fatalf("padding target %d: %v", target, err)
					}
				default:
					if err != nil {
						t.Fatal(err)
					}
					want := max(size+1, target)
					if enc == EncodingAESGCM {
						want = max(size, target) + 2
					}
					decoded, err := unpadPayload(padded, enc)
					if len(padded) != want || err != nil || !bytes.Equal(decoded, plain) {
						t.Fatalf("bad padding for %s size %d target %d", enc, size, target)
					}
				}
			}
		}
	}
	legacy, _ := PadPayload([]byte("ok"), 4, EncodingAESGCM)
	current, _ := PadPayload([]byte("ok"), 4, EncodingAES128GCM)
	if !bytes.Equal(legacy, []byte{0, 2, 0, 0, 'o', 'k'}) || !bytes.Equal(current, []byte{'o', 'k', 2, 0}) {
		t.Fatal("padding wire layout differs")
	}
}

func TestEncryptionRoundTripAndPaddingRejection(t *testing.T) {
	plain := []byte{0, 'a', 2, 0}
	for _, enc := range []ContentEncoding{EncodingAESGCM, EncodingAES128GCM} {
		t.Run(string(enc), func(t *testing.T) {
			padded, err := PadPayload(plain, 20, enc)
			if err != nil {
				t.Fatal(err)
			}
			sealed, err := Encrypt(padded, vectorReceiverPublic, vectorAuth, enc)
			if err != nil {
				t.Fatal(err)
			}
			receiver := vectorKey(t, vectorReceiverPrivate)
			open := func(sealed EncryptedPayload) ([]byte, error) {
				return Decrypt(sealed.Body, receiver, vectorAuth, enc, sealed.Salt, sealed.LocalPublicKey)
			}
			if got, err := open(sealed); err != nil || !bytes.Equal(got, plain) {
				t.Fatalf("decrypt: %v", err)
			}
			sealed.Body[len(sealed.Body)-1] ^= 1
			if _, err := open(sealed); !errors.Is(err, ErrDecryptionFailed) {
				t.Fatal("accepted modified ciphertext")
			}
			malformed := []byte{0, 1, 1}
			sealed, err = Encrypt(malformed, vectorReceiverPublic, vectorAuth, enc)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := open(sealed); !errors.Is(err, ErrDecryptionFailed) {
				t.Fatal("accepted malformed authenticated padding")
			}
		})
	}
}

func TestDecodeBase64Flex(t *testing.T) {
	raw := []byte{0xfb, 0xff}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		got, err := decodeBase64Flex(enc.EncodeToString(raw))
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatal("standard or URL-safe encoding rejected")
		}
	}
	for _, raw := range []string{"-_+/", "\nAA==", "AA\r\n==", "AA== ", "A==="} {
		if _, err := decodeBase64Flex(raw); err == nil {
			t.Fatal("accepted malformed Base64")
		}
	}
}

func TestSubscriptionFormats(t *testing.T) {
	for _, raw := range []string{
		`{"endpoint":"https://push.example.com/topic","keys":{"p256dh":"public","auth":"auth"}}`,
		`{"endpoint":"https://push.example.com/topic","publicKey":"public","authToken":"auth","contentEncoding":"aesgcm"}`,
	} {
		sub, err := SubscriptionFromJSON([]byte(raw))
		if err != nil || sub != (Subscription{testOrigin + "/topic", "public", "auth", EncodingAESGCM}) {
			t.Fatalf("parse subscription: %v", err)
		}
	}
	sub, err := SubscriptionFromMap(map[string]any{"endpoint": testOrigin, "keys": map[string]any{}, "contentEncoding": "aes128gcm"})
	if err != nil || sub.ContentEncoding != EncodingAES128GCM {
		t.Fatalf("parse explicit encoding: %v", err)
	}
	sub, err = SubscriptionFromMap(map[string]any{"endpoint": testOrigin})
	if err != nil || sub.ContentEncoding != "" {
		t.Fatalf("parse endpoint-only subscription: %v", err)
	}
	if _, err := NewSubscription("", "", "", ""); !errors.Is(err, ErrInvalidEndpoint) {
		t.Fatal("accepted empty endpoint")
	}
	if _, err := NewSubscription(testOrigin, "", "", "unsupported"); !errors.Is(err, ErrUnsupportedContentEncoding) {
		t.Fatal("accepted unsupported encoding")
	}
}

func TestMessageJSON(t *testing.T) {
	msg := NewMessage().Title("News").Action("Read", "open", "").RequireInteraction(true).Renotify(false).
		Badge("0").Vibrate(0, 12).Data([]int{}).WithOptions(SendOptions{Topic: "updates"})
	verifyJSON(t, msg, `{"title":"News","actions":[{"title":"Read","action":"open","icon":""}],"requireInteraction":true,"vibrate":[0,12]}`)
	if msg.SendOptions().Topic != "updates" {
		t.Fatal("message options were lost")
	}

	decl := NewDeclarativeMessage()
	if err := decl.Title(" \t").Validate(); !errors.Is(err, ErrTitleRequired) || !errors.Is(err, ErrMessageValidationFailed) {
		t.Fatalf("missing title: %v", err)
	}
	if _, err := decl.Title("News").ToMap(); !errors.Is(err, ErrNavigateRequired) || !errors.Is(err, ErrMessageValidationFailed) {
		t.Fatalf("missing navigate: %v", err)
	}
	decl.Navigate(testOrigin).Action("Read", "open", testOrigin+"/post").Mutable(false).Silent(false).Timestamp(10)
	verifyJSON(t, decl, `{"web_push":8030,"mutable":false,"notification":{"title":"News","navigate":"https://push.example.com","timestamp":10,"actions":[{"title":"Read","action":"open","navigate":"https://push.example.com/post"}]}}`)
	if ct := decl.WithOptions(SendOptions{Topic: "updates"}).SendOptions().ContentType; ct != "application/json" {
		t.Fatalf("wrong declarative content type: %s", ct)
	}
}

func verifyJSON(t *testing.T, msg PayloadMessage, expected string) {
	t.Helper()
	b, err := msg.Payload()
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if json.Unmarshal(b, &got) != nil || json.Unmarshal([]byte(expected), &want) != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected payload: %s", b)
	}
}

func TestVAPIDKeyForms(t *testing.T) {
	pair, err := GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	cfg := VAPIDConfig{Subject: testSubject, PublicKey: pair.PublicKey, PrivateKey: pair.PrivateKey}
	validated, err := ValidateVAPID(cfg)
	if err != nil || validated.PublicKeyBase64URL() != pair.PublicKey || validated.Subject() != testSubject {
		t.Fatalf("generated VAPID key validation: %v", err)
	}
	mismatched := cfg
	mismatched.PublicKey = vectorReceiverPublic
	if _, err := ValidateVAPID(mismatched); !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("key mismatch: %v", err)
	}

	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), decodeVector(t, pair.PrivateKey))
	if err != nil {
		t.Fatal(err)
	}
	for name, marshal := range map[string]func() ([]byte, error){
		"PRIVATE KEY":    func() ([]byte, error) { return x509.MarshalPKCS8PrivateKey(key) },
		"EC PRIVATE KEY": func() ([]byte, error) { return x509.MarshalECPrivateKey(key) },
	} {
		t.Run(name, func(t *testing.T) {
			der, err := marshal()
			if err != nil {
				t.Fatal(err)
			}
			pemData := pem.EncodeToMemory(&pem.Block{Type: name, Bytes: der})
			inline := VAPIDConfig{Subject: testSubject, PEM: pemData, PublicKey: pair.PublicKey}
			if _, err := ValidateVAPID(inline); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "synthetic.pem")
			if err := os.WriteFile(path, pemData, 0600); err != nil {
				t.Fatal(err)
			}
			fileKey, err := ValidateVAPID(VAPIDConfig{Subject: testSubject, PEMFile: path})
			if err != nil || fileKey.PublicKeyBase64URL() != pair.PublicKey {
				t.Fatalf("load PEM file: %v", err)
			}
			inline.PEM = bytes.Join([][]byte{pemData, pemData}, nil)
			if _, err := ValidateVAPID(inline); !errors.Is(err, ErrInvalidPEM) {
				t.Fatalf("accepted extra PEM block: %v", err)
			}
		})
	}

	now := time.Unix(1800000000, 0)
	if _, err := VAPIDHeadersAt(now, testOrigin, validated, EncodingAESGCM, &now); !errors.Is(err, ErrInvalidExpiration) {
		t.Fatalf("expiration at now: %v", err)
	}
	if _, err := VAPIDHeadersAt(now, testOrigin+"/path", validated, EncodingAESGCM, nil); !errors.Is(err, ErrInvalidEndpoint) {
		t.Fatalf("audience with path: %v", err)
	}
	earlier := now.Add(time.Hour)
	headers, err := VAPIDHeadersAt(now, testOrigin, validated, EncodingAESGCM, &earlier)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := VerifyVAPIDJWT(tokenFromHeader(headers["Authorization"]), decodeVector(t, pair.PublicKey), testOrigin, now)
	if err != nil || claims.Exp != earlier.Unix() {
		t.Fatalf("provided expiration: %v", err)
	}
	for _, invalid := range []string{"", "mailto:", "mailto: contact", "https:///lost", "https://bad_host", "http://push.example.com", testOrigin + "\n"} {
		if err := ValidateVAPIDSubject(invalid); !errors.Is(err, ErrInvalidSubject) {
			t.Errorf("accepted invalid subject %q", invalid)
		}
	}
	for _, valid := range []string{testSubject, testOrigin + "/contact?ref=webpush"} {
		if err := ValidateVAPIDSubject(valid); err != nil {
			t.Errorf("rejected valid subject: %v", err)
		}
	}
}
