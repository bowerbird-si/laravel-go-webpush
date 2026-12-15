package webpush

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
)

const (
	// MaxPayloadLength matches minishlink/web-push Encryption::MAX_PAYLOAD_LENGTH.
	MaxPayloadLength = 4078
	// MaxCompatibilityPayloadLength matches minishlink/web-push Encryption::MAX_COMPATIBILITY_PAYLOAD_LENGTH.
	MaxCompatibilityPayloadLength = 2820
	// RecordSize is the RFC 8291 record size from minishlink/web-push Encryption::getContentCodingHeader.
	RecordSize uint32 = 4096

	saltLength         = 16
	codingHeaderLength = 86
)

// EncryptedPayload contains the output of minishlink/web-push Encryption::encrypt and its wire framing.
type EncryptedPayload struct {
	// CipherText holds the encrypted record and tag from minishlink/web-push Encryption::encrypt.
	CipherText []byte
	// Salt is the per-message salt from minishlink/web-push Encryption::encrypt.
	Salt []byte
	// LocalPublicKey is the ephemeral public key from minishlink/web-push Encryption::encrypt.
	LocalPublicKey []byte
	// ContentCodingHeader holds the framing from minishlink/web-push Encryption::getContentCodingHeader.
	ContentCodingHeader []byte
	// Body joins the header and ciphertext as in minishlink/web-push WebPush.
	Body []byte
}

// PadPayload applies delimiter or prefix padding as in minishlink/web-push Encryption::padPayload.
func PadPayload(payload []byte, maxLengthToPad int, encoding ContentEncoding) ([]byte, error) {
	if len(payload) > MaxPayloadLength {
		return nil, ErrPayloadTooLarge
	}
	if maxLengthToPad < 0 || maxLengthToPad > MaxPayloadLength {
		return nil, ErrInvalidPadding
	}
	switch encoding {
	case EncodingAESGCM:
		padLen := max(0, maxLengthToPad-len(payload))
		padded := make([]byte, 2+padLen+len(payload))
		binary.BigEndian.PutUint16(padded, uint16(padLen))
		copy(padded[2+padLen:], payload)
		return padded, nil
	case EncodingAES128GCM:
		padded := make([]byte, max(len(payload)+1, maxLengthToPad))
		copy(padded, payload)
		padded[len(payload)] = 2
		return padded, nil
	default:
		return nil, ErrUnsupportedContentEncoding
	}
}

// UnserializePublicKey splits an uncompressed 65-byte SEC1 P-256 public key into
// 32-byte X and Y coordinates, as in minishlink/web-push Utils::unserializePublicKey.
// Only valid uncompressed P-256 points (0x04 || X || Y) are accepted.
func UnserializePublicKey(raw []byte) (x, y []byte, err error) {
	if len(raw) != VAPIDPublicKeyLength || raw[0] != 0x04 {
		return nil, nil, ErrInvalidPublicKey
	}
	if _, err := ecdh.P256().NewPublicKey(raw); err != nil {
		return nil, nil, ErrInvalidPublicKey
	}
	return bytes.Clone(raw[1:33]), bytes.Clone(raw[33:65]), nil
}

// SerializePublicKey encodes P-256 X and Y coordinates into an uncompressed 65-byte
// SEC1 public key (0x04 || X || Y), as in minishlink/web-push Utils::serializePublicKey.
func SerializePublicKey(x, y []byte) ([]byte, error) {
	if len(x) == 0 || len(x) > 32 || len(y) == 0 || len(y) > 32 {
		return nil, ErrInvalidPublicKey
	}
	out := make([]byte, VAPIDPublicKeyLength)
	out[0] = 0x04
	copy(out[1+(32-len(x)):33], x)
	copy(out[33+(32-len(y)):65], y)
	if _, err := ecdh.P256().NewPublicKey(out); err != nil {
		return nil, ErrInvalidPublicKey
	}
	return out, nil
}

// ContentCodingHeader builds the wire header from minishlink/web-push Encryption::getContentCodingHeader.
func ContentCodingHeader(salt, localPublicKey []byte, encoding ContentEncoding) ([]byte, error) {
	switch encoding {
	case EncodingAESGCM:
		return []byte{}, nil
	case EncodingAES128GCM:
		if len(salt) != saltLength {
			return nil, errInvalidSalt
		}
		if len(localPublicKey) != VAPIDPublicKeyLength {
			return nil, ErrInvalidPublicKey
		}
		header := make([]byte, codingHeaderLength)
		copy(header, salt)
		binary.BigEndian.PutUint32(header[16:20], RecordSize)
		header[20] = VAPIDPublicKeyLength
		copy(header[21:], localPublicKey)
		return header, nil
	default:
		return nil, ErrUnsupportedContentEncoding
	}
}

// Encrypt encrypts padded plaintext with fresh randomness, as in minishlink/web-push Encryption::encrypt.
func Encrypt(paddedPayload []byte, userPublicKey, userAuthToken string, encoding ContentEncoding) (EncryptedPayload, error) {
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return EncryptedPayload{}, ErrInvalidPrivateKey
	}
	salt := make([]byte, saltLength)
	rand.Read(salt)
	return DeterministicEncrypt(paddedPayload, userPublicKey, userAuthToken, encoding, private, salt)
}

// DeterministicEncrypt accepts fixed inputs like minishlink/web-push Encryption::deterministicEncrypt.
// Production callers should use Encrypt to generate a fresh key and salt for each message.
func DeterministicEncrypt(paddedPayload []byte, userPublicKey, userAuthToken string, encoding ContentEncoding, localPrivateKey *ecdh.PrivateKey, salt []byte) (EncryptedPayload, error) {
	if !encoding.IsValid() {
		return EncryptedPayload{}, ErrUnsupportedContentEncoding
	}
	if len(paddedPayload) > maxPaddedLength(encoding) {
		return EncryptedPayload{}, ErrPayloadTooLarge
	}
	if localPrivateKey == nil || localPrivateKey.Curve() != ecdh.P256() {
		return EncryptedPayload{}, ErrInvalidPrivateKey
	}
	if len(salt) != saltLength {
		return EncryptedPayload{}, errInvalidSalt
	}
	user, auth, err := subscriptionKeys(userPublicKey, userAuthToken)
	if err != nil {
		return EncryptedPayload{}, err
	}
	defer clear(auth)
	local := localPrivateKey.PublicKey().Bytes()
	header, err := ContentCodingHeader(salt, local, encoding)
	if err != nil {
		return EncryptedPayload{}, err
	}
	gcm, nonce, err := recordCipher(localPrivateKey, user, auth, salt, user.Bytes(), local, encoding)
	if err != nil {
		return EncryptedPayload{}, err
	}
	defer clear(nonce)
	ciphertext := gcm.Seal(nil, nonce, paddedPayload, nil)
	return EncryptedPayload{
		CipherText: ciphertext, Salt: bytes.Clone(salt), LocalPublicKey: local,
		ContentCodingHeader: header, Body: bytes.Join([][]byte{header, ciphertext}, nil),
	}, nil
}

// ValidateSubscriptionKeys checks the P-256 point and auth secret used by
// minishlink/web-push Encryption::encrypt. Two empty strings allow a payloadless subscription.
func ValidateSubscriptionKeys(publicKey, authToken string) error {
	if publicKey == "" && authToken == "" {
		return nil
	}
	_, secret, err := subscriptionKeys(publicKey, authToken)
	clear(secret)
	return err
}

func subscriptionKeys(rawPublic, rawAuth string) (*ecdh.PublicKey, []byte, error) {
	if len(rawPublic) > 88 {
		return nil, nil, ErrInvalidPublicKey
	}
	public, err := decodeBase64Flex(rawPublic)
	if err != nil {
		return nil, nil, ErrInvalidPublicKey
	}
	key, err := ecdh.P256().NewPublicKey(public)
	if err != nil {
		return nil, nil, ErrInvalidPublicKey
	}
	auth, err := decodeAuthToken(rawAuth)
	return key, auth, err
}

func decodeAuthToken(raw string) ([]byte, error) {
	if len(raw) > 24 {
		return nil, ErrInvalidAuthToken
	}
	auth, err := decodeBase64Flex(raw)
	if err != nil || len(auth) != 16 {
		clear(auth)
		return nil, ErrInvalidAuthToken
	}
	return auth, nil
}

func maxPaddedLength(encoding ContentEncoding) int {
	if encoding == EncodingAESGCM {
		return MaxPayloadLength + 2
	}
	return MaxPayloadLength + 1
}

func recordCipher(private *ecdh.PrivateKey, remote *ecdh.PublicKey, auth, salt, user, local []byte, encoding ContentEncoding) (cipher.AEAD, []byte, error) {
	sharedSecret, err := private.ECDH(remote)
	if err != nil {
		return nil, nil, ErrInvalidPublicKey
	}
	defer clear(sharedSecret)

	info := "WebPush: info\x00" + string(user) + string(local)
	context := ""
	if encoding == EncodingAESGCM {
		info = "Content-Encoding: auth\x00"
		context = "P-256\x00\x00\x41" + string(user) + "\x00\x41" + string(local)
	}
	ikm, err := hkdf.Key(sha256.New, sharedSecret, auth, info, 32)
	if err != nil {
		return nil, nil, err
	}
	defer clear(ikm)
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, nil, err
	}
	defer clear(prk)
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: "+string(encoding)+"\x00"+context, 16)
	if err != nil {
		return nil, nil, err
	}
	defer clear(cek)
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00"+context, gcm.NonceSize())
	return gcm, nonce, err
}

// Decrypt verifies and reverses the single-record formats in minishlink/web-push Encryption::encrypt.
func Decrypt(body []byte, userPrivateKey *ecdh.PrivateKey, userAuthToken string, encoding ContentEncoding, salt, localPublicKey []byte) ([]byte, error) {
	if !encoding.IsValid() {
		return nil, ErrUnsupportedContentEncoding
	}
	if userPrivateKey == nil || userPrivateKey.Curve() != ecdh.P256() {
		return nil, ErrDecryptionFailed
	}
	if encoding == EncodingAES128GCM {
		if len(body) < codingHeaderLength || body[20] != VAPIDPublicKeyLength {
			return nil, ErrDecryptionFailed
		}
		recordSize := binary.BigEndian.Uint32(body[16:20])
		if uint64(recordSize) <= uint64(len(body)-codingHeaderLength) {
			return nil, ErrDecryptionFailed
		}
		salt, localPublicKey, body = body[:16], body[21:codingHeaderLength], body[codingHeaderLength:]
	}
	if len(salt) != saltLength || len(body) <= 16 || len(body) > maxPaddedLength(encoding)+16 {
		return nil, ErrDecryptionFailed
	}
	local, err := ecdh.P256().NewPublicKey(localPublicKey)
	if err != nil {
		return nil, ErrDecryptionFailed
	}
	auth, err := decodeAuthToken(userAuthToken)
	if err != nil {
		return nil, ErrDecryptionFailed
	}
	defer clear(auth)
	gcm, nonce, err := recordCipher(userPrivateKey, local, auth, salt, userPrivateKey.PublicKey().Bytes(), localPublicKey, encoding)
	if err != nil {
		return nil, ErrDecryptionFailed
	}
	defer clear(nonce)
	padded, err := gcm.Open(nil, nonce, body, nil)
	if err != nil {
		return nil, ErrDecryptionFailed
	}
	defer clear(padded)
	return unpadPayload(padded, encoding)
}

func unpadPayload(padded []byte, encoding ContentEncoding) ([]byte, error) {
	if encoding == EncodingAES128GCM {
		unpadded := bytes.TrimRight(padded, "\x00")
		if len(unpadded) == 0 || unpadded[len(unpadded)-1] != 2 {
			return nil, ErrDecryptionFailed
		}
		return bytes.Clone(unpadded[:len(unpadded)-1]), nil
	}
	if len(padded) < 2 {
		return nil, ErrDecryptionFailed
	}
	offset := 2 + int(binary.BigEndian.Uint16(padded))
	if offset > len(padded) || len(bytes.Trim(padded[2:offset], "\x00")) != 0 {
		return nil, ErrDecryptionFailed
	}
	return bytes.Clone(padded[offset:]), nil
}
