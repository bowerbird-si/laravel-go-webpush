package webpush_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"github.com/bowerbird-si/laravel-go-webpush"
)

// Example generates a signing identity and encrypts a message for a synthetic browser.
func Example() {
	keys, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		panic(err)
	}
	// In an application, store the signing private key securely and publish the public key.
	fmt.Println("VAPID public key ready:", keys.PublicKey != "")

	browser, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	sub, err := webpush.NewSubscription("https://push.example.com/subscription",
		base64.RawURLEncoding.EncodeToString(browser.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(auth), webpush.EncodingAES128GCM)
	if err != nil {
		panic(err)
	}
	message := webpush.NewMessage().Title("Update").Body("Your report is ready")
	payload, err := message.Payload()
	if err != nil {
		panic(err)
	}
	padded, err := webpush.PadPayload(payload, 0, sub.ContentEncoding)
	if err != nil {
		panic(err)
	}
	sealed, err := webpush.Encrypt(padded, sub.PublicKey, sub.AuthToken, sub.ContentEncoding)
	if err != nil {
		panic(err)
	}
	fmt.Println("Encrypted body ready:", len(sealed.Body) > len(payload))
	// Output:
	// VAPID public key ready: true
	// Encrypted body ready: true
}
