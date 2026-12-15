package webpush

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"
)

func FuzzValidateEndpoint(f *testing.F) {
	f.Fuzz(func(t *testing.T, raw string) {
		u, err := ValidateEndpoint(raw)
		if err != nil {
			if !errors.Is(err, ErrInvalidEndpoint) && !errors.Is(err, ErrEndpointBlocked) {
				t.Fatal("unexpected endpoint error")
			}
			return
		}
		if u.Scheme != "https" || u.User != nil || u.Fragment != "" || len(raw) > MaxEndpointLength {
			t.Fatal("invalid endpoint accepted")
		}
		origin, err := EndpointOrigin(raw)
		if err != nil || !validAudience(origin) {
			t.Fatal("accepted endpoint did not produce an origin")
		}
	})
}

func FuzzDecryptAndEncrypt(f *testing.F) {
	f.Fuzz(func(t *testing.T, body, payload []byte, public, auth, encoding string, target int) {
		if len(body) > 8192 || len(payload) > 8192 || len(public) > 256 || len(auth) > 256 {
			return
		}
		enc := ContentEncoding(encoding)
		user := vectorKey(t, vectorReceiverPrivate)
		local := vectorKey(t, vectorSenderPrivate)
		salt := decodeVector(t, vectorSalt)
		_, _ = Decrypt(body, user, auth, enc, salt, local.PublicKey().Bytes())
		padded, err := PadPayload(payload, target, enc)
		if err != nil {
			return
		}
		sealed, err := DeterministicEncrypt(padded, public, auth, enc, local, salt)
		if err != nil {
			return
		}
		if key, err := decodeBase64Flex(public); err == nil && bytes.Equal(key, user.PublicKey().Bytes()) {
			plain, err := Decrypt(sealed.Body, user, auth, enc, sealed.Salt, sealed.LocalPublicKey)
			if err != nil || !bytes.Equal(plain, payload) {
				t.Fatal("encryption round trip failed")
			}
		}
	})
}

func FuzzVAPIDParseAndSign(f *testing.F) {
	vapid, err := ValidateVAPID(VAPIDConfig{Subject: testSubject, PublicKey: vectorSenderPublic, PrivateKey: vectorSenderPrivate})
	if err != nil {
		f.Fatal(err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(vapid.key)
	if err != nil {
		f.Fatal(err)
	}
	sec1, err := x509.MarshalECPrivateKey(vapid.key)
	if err != nil {
		f.Fatal(err)
	}
	for _, block := range []pem.Block{{Type: "PRIVATE KEY", Bytes: pkcs8}, {Type: "EC PRIVATE KEY", Bytes: sec1}} {
		f.Add(pem.EncodeToMemory(&block), "", testSubject, testOrigin, "")
	}
	f.Fuzz(func(t *testing.T, pemData []byte, private, subject, audience, token string) {
		if len(pemData)+len(private)+len(subject)+len(audience)+len(token) > 16384 {
			return
		}
		public := decodeVector(t, vectorReceiverPublic)
		now := time.Unix(1800000000, 0)
		_, _ = VerifyVAPIDJWT(token, public, audience, now)
		vapid, err := ValidateVAPID(VAPIDConfig{Subject: subject, PublicKey: vectorSenderPublic, PrivateKey: private, PEM: pemData})
		if err != nil {
			return
		}
		headers, err := VAPIDHeadersAt(now, audience, vapid, EncodingAES128GCM, nil)
		if err != nil {
			return
		}
		signed := tokenFromHeader(headers["Authorization"])
		claims, err := VerifyVAPIDJWT(signed, decodeVector(t, vapid.PublicKeyBase64URL()), audience, now)
		if err != nil || claims.Sub != subject || claims.Exp != now.Add(DefaultVAPIDExpiration).Unix() {
			t.Fatal("generated JWT failed verification")
		}
		if strings.Contains(vapid.String(), signed) {
			t.Fatal("formatted credentials leaked JWT")
		}
	})
}

func FuzzSubscriptionAndHeaders(f *testing.F) {
	client := testClient(f)
	f.Fuzz(func(t *testing.T, document []byte, encoding, topic, urgency, ct, title, navigate string) {
		if len(document)+len(encoding)+len(topic)+len(urgency)+len(ct)+len(title)+len(navigate) > 16384 {
			return
		}
		enc, encErr := ParseContentEncoding(encoding)
		urg, urgErr := ParseUrgency(urgency)
		opts := SendOptions{Urgency: urg, Topic: topic, ContentType: ct}
		_ = ValidateTopic(topic)
		_ = ValidateContentType(ct)
		_, _ = NewMessage().Title(title).WithOptions(opts).Payload()
		_, _ = NewDeclarativeMessage().Title(title).Navigate(navigate).WithOptions(opts).Payload()
		sub, err := SubscriptionFromJSON(document)
		if err != nil || encErr != nil || urgErr != nil {
			return
		}
		sub.ContentEncoding = enc
		req, err := client.PrepareRequest(t.Context(), sub, nil, &opts, nil)
		if err == nil && (req.Header.Get("Topic") != topic || req.Header.Get("Urgency") != string(urg) || req.URL.Scheme != "https") {
			t.Fatal("request headers differ from validated options")
		}
	})
}

func FuzzPublicKeySerialization(f *testing.F) {
	public := decodeVector(f, vectorReceiverPublic)
	f.Add(public, public[1:33], public[33:])
	f.Fuzz(func(t *testing.T, raw, x, y []byte) {
		if px, py, err := UnserializePublicKey(raw); err == nil {
			if serialized, err := SerializePublicKey(px, py); err != nil || !bytes.Equal(serialized, raw) {
				t.Fatal("public key changed on round trip")
			}
		}
		if serialized, err := SerializePublicKey(x, y); err == nil {
			px, py, err := UnserializePublicKey(serialized)
			if err != nil || !bytes.HasSuffix(px, x) || !bytes.HasSuffix(py, y) {
				t.Fatal("serialized public key did not preserve coordinates")
			}
		}
	})
}

func signTestJWT(t testing.TB, key *ecdsa.PrivateKey, header, claims string) string {
	t.Helper()
	input := base64URL.EncodeToString([]byte(header)) + "." + base64URL.EncodeToString([]byte(claims))
	hash := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, key, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	var signature [64]byte
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return input + "." + base64URL.EncodeToString(signature[:])
}

func FuzzUnpadPayloadAndAuthenticatedJWT(f *testing.F) {
	vapid, err := ValidateVAPID(testVAPIDConfig())
	if err != nil {
		f.Fatal(err)
	}
	now := time.Unix(1800000000, 0)
	f.Fuzz(func(t *testing.T, padded []byte, legacy bool, header, claims string) {
		if len(padded) > 8192 || len(header)+len(claims) > 4096 {
			return
		}
		encoding := EncodingAES128GCM
		if legacy {
			encoding = EncodingAESGCM
		}
		if plain, err := unpadPayload(padded, encoding); err == nil {
			roundTrip, err := PadPayload(plain, 0, encoding)
			if err == nil {
				actual, err := unpadPayload(roundTrip, encoding)
				if err != nil || !bytes.Equal(actual, plain) {
					t.Fatal("padding round trip changed plaintext")
				}
			}
		}
		token := signTestJWT(t, vapid.key, header, claims)
		if parsed, err := VerifyVAPIDJWT(token, vapid.rawPublicKey, testOrigin, now); err == nil {
			if parsed.Aud != testOrigin || parsed.Exp <= now.Unix() || parsed.Exp > now.Add(MaxVAPIDExpiration).Unix() ||
				parsed.Sub != "" && ValidateVAPIDSubject(parsed.Sub) != nil {
				t.Fatal("accepted invalid authenticated claims")
			}
		}
	})
}
