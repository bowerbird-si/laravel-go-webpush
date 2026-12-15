package webpush

import (
	"bytes"
	"crypto/ecdh"
	"strings"
	"testing"
	"time"
)

const (
	vectorReceiverPublic  = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"
	vectorReceiverPrivate = "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"
	vectorSenderPublic    = "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"
	vectorSenderPrivate   = "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"
	vectorAuth            = "BTBZMqHH6r4Tts7J_aSIgg"
	vectorSalt            = "DGv6ra1nlYgDCS1FRnbzlw"
	vectorHeader          = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"
	vectorCiphertext      = "8pfeW0KbunFT06SuDKoJH9Ql87S1QUrdirN6GcG7sFz1y1sqLgVi1VhjVkHsUoEsbI_0LpXMuGvnzQ"
	testSubject           = "mailto:notifications@example.com"
	testOrigin            = "https://push.example.com"
)

func decodeVector(t testing.TB, text string) []byte {
	t.Helper()
	data, err := base64URL.DecodeString(text)
	if err != nil {
		t.Fatal("invalid Base64URL fixture")
	}
	return data
}

func vectorKey(t testing.TB, text string) *ecdh.PrivateKey {
	t.Helper()
	key, err := ecdh.P256().NewPrivateKey(decodeVector(t, text))
	if err != nil {
		t.Fatal("invalid private key fixture")
	}
	return key
}

func TestRFC8291AppendixA(t *testing.T) {
	plain := []byte("When I grow up, I want to be a watermelon")
	padded, err := PadPayload(plain, 0, EncodingAES128GCM)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := DeterministicEncrypt(padded, vectorReceiverPublic, vectorAuth, EncodingAES128GCM,
		vectorKey(t, vectorSenderPrivate), decodeVector(t, vectorSalt))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(sealed.ContentCodingHeader, decodeVector(t, vectorHeader)) ||
		!bytes.Equal(sealed.CipherText, decodeVector(t, vectorCiphertext)) {
		t.Fatalf("RFC 8291 bytes differ: header %s, ciphertext %s",
			base64URL.EncodeToString(sealed.ContentCodingHeader), base64URL.EncodeToString(sealed.CipherText))
	}
	publishedBody := append(decodeVector(t, vectorHeader), decodeVector(t, vectorCiphertext)...)
	if !bytes.Equal(sealed.Body, publishedBody) {
		t.Fatal("wire body differs from RFC 8291")
	}
	decoded, err := Decrypt(publishedBody, vectorKey(t, vectorReceiverPrivate), vectorAuth, EncodingAES128GCM, nil, nil)
	if err != nil || !bytes.Equal(plain, decoded) {
		t.Fatalf("RFC 8291 decryption failed: %v", err)
	}
}

func TestRFC8292PublishedJWT(t *testing.T) {
	// RFC 8292 Figure 1 supplies the signed JWT and public point.
	const token = "eyJ0eXAiOiJKV1QiLCJhbGciOiJFUzI1NiJ9." +
		"eyJhdWQiOiJodHRwczovL3B1c2guZXhhbXBsZS5uZXQiLCJleHAiOjE0NTM1MjM3NjgsInN1YiI6Im1haWx0bzpwdXNoQGV4YW1wbGUuY29tIn0." +
		"i3CYb7t4xfxCDquptFOepC9GAu_HLGkMlMuCGSK2rpiUfnK9ojFwDXb1JrErtmysazNjjvW2L9OkSSHzvoD1oA"
	const public = "BA1Hxzyi1RUM1b5wjxsn7nGxAszw2u61m164i3MrAIxHF6YK5h4SDYic-dRuU_RCPCfA5aq9ojSwk5Y2EmClBPs"
	const audience = "https://push.example.net"
	const expiration = 1453523768
	claims, err := VerifyVAPIDJWT(token, decodeVector(t, public), audience, time.Unix(expiration-3600, 0))
	if err != nil || claims.Aud != audience || claims.Exp != expiration || !strings.HasPrefix(claims.Sub, "mailto:") {
		t.Fatalf("published JWT verification failed: %v", err)
	}
}

func tokenFromHeader(header string) string {
	if rest, ok := strings.CutPrefix(header, "vapid t="); ok {
		token, _, _ := strings.Cut(rest, ", k=")
		return token
	}
	return strings.TrimPrefix(header, "WebPush ")
}

func TestVAPIDHeadersRoundTrip(t *testing.T) {
	vapid, err := ValidateVAPID(VAPIDConfig{Subject: testSubject, PublicKey: vectorSenderPublic, PrivateKey: vectorSenderPrivate})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0)
	exp := now.Add(48 * time.Hour)
	for _, encoding := range []ContentEncoding{EncodingAES128GCM, EncodingAESGCM} {
		t.Run(string(encoding), func(t *testing.T) {
			headers, err := VAPIDHeadersAt(now, testOrigin, vapid, encoding, &exp)
			if err != nil {
				t.Fatal(err)
			}
			public := vapid.PublicKeyBase64URL()
			if encoding == EncodingAESGCM && headers["Crypto-Key"] != "p256ecdsa="+public {
				t.Fatal("legacy public key header missing")
			}
			if encoding == EncodingAES128GCM && !strings.HasSuffix(headers["Authorization"], ", k="+public) {
				t.Fatal("VAPID public key parameter missing")
			}
			token := tokenFromHeader(headers["Authorization"])
			claims, err := VerifyVAPIDJWT(token, decodeVector(t, public), testOrigin, now)
			if err != nil || claims != (VAPIDClaims{testOrigin, now.Add(DefaultVAPIDExpiration).Unix(), testSubject}) {
				t.Fatalf("signing round trip failed: %v", err)
			}
			if _, err := VerifyVAPIDJWT(token, decodeVector(t, public), testOrigin, time.Unix(claims.Exp, 0)); err == nil {
				t.Fatal("accepted expired JWT")
			}
			if _, err := VerifyVAPIDJWT(token, decodeVector(t, public), testOrigin, now.Add(-13*time.Hour)); err == nil {
				t.Fatal("accepted JWT more than 24 hours in the future")
			}
			if _, err := VerifyVAPIDJWT(token, decodeVector(t, public), testOrigin+":123", now); err == nil {
				t.Fatal("accepted JWT for a different origin")
			}
		})
	}
}
