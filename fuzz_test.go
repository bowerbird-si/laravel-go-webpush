package webpush

import (
	"bytes"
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
