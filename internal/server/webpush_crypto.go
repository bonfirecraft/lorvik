package server

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"
)

// generateVAPIDKeys creates a fresh P-256 keypair encoded as raw base64url
// strings (65-byte uncompressed public key and 32-byte private scalar) for
// RFC 8292 VAPID.
func generateVAPIDKeys() (pubB64, privB64 string, err error) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate VAPID key: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(key.Bytes()), nil
}

// signVAPID builds the Authorization header value ("vapid t=..., k=...") for a
// Web Push request to endpoint under RFC 8292.
func signVAPID(endpoint, subject, pubB64, privB64 string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("invalid push endpoint")
	}
	privBytes, err := base64.RawURLEncoding.DecodeString(privB64)
	if err != nil {
		return "", fmt.Errorf("decode VAPID private key: %w", err)
	}
	pubBytes, err := base64.RawURLEncoding.DecodeString(pubB64)
	if err != nil {
		return "", fmt.Errorf("decode VAPID public key: %w", err)
	}
	ecdhKey, err := ecdh.P256().NewPrivateKey(privBytes)
	if err != nil {
		return "", fmt.Errorf("parse VAPID private key: %w", err)
	}
	privKey, err := ecdhToECDSA(ecdhKey, pubBytes)
	if err != nil {
		return "", err
	}

	header, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "ES256"})
	claims, _ := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": subject,
	})
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, privKey, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign VAPID JWT: %w", err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	jwt := unsigned + "." + base64.RawURLEncoding.EncodeToString(sig)
	return fmt.Sprintf("vapid t=%s, k=%s", jwt, pubB64), nil
}

func ecdhToECDSA(priv *ecdh.PrivateKey, pubUncompressed []byte) (*ecdsa.PrivateKey, error) {
	if len(pubUncompressed) != 65 || pubUncompressed[0] != 0x04 {
		return nil, errors.New("invalid uncompressed P-256 public key")
	}
	ecdsaKey, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), priv.Bytes())
	if err != nil {
		return nil, fmt.Errorf("parse ECDSA private key: %w", err)
	}
	return ecdsaKey, nil
}

// encryptWebPush encrypts plaintext using RFC 8291 (aes128gcm content coding)
// with the subscriber's P-256 public key (p256dh) and 16-byte auth secret.
func encryptWebPush(plaintext []byte, p256dhB64, authB64 string) ([]byte, error) {
	uaPubBytes, err := decodeBase64URLOrStd(p256dhB64)
	if err != nil {
		return nil, fmt.Errorf("decode p256dh: %w", err)
	}
	authSecret, err := decodeBase64URLOrStd(authB64)
	if err != nil {
		return nil, fmt.Errorf("decode auth: %w", err)
	}
	if len(authSecret) != 16 {
		return nil, errors.New("auth secret must be 16 bytes")
	}
	uaPub, err := ecdh.P256().NewPublicKey(uaPubBytes)
	if err != nil {
		return nil, fmt.Errorf("parse subscriber public key: %w", err)
	}

	asPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ephemeral key: %w", err)
	}
	asPubBytes := asPriv.PublicKey().Bytes()

	ecdhSecret, err := asPriv.ECDH(uaPub)
	if err != nil {
		return nil, fmt.Errorf("ECDH: %w", err)
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}

	// RFC 8291 Section 3.3: IKM = HKDF(salt=auth_secret, secret=ecdh_secret, info="WebPush: info\0" || ua_public || as_public, L=32)
	keyInfo := make([]byte, 0, len("WebPush: info\x00")+len(uaPubBytes)+len(asPubBytes))
	keyInfo = append(keyInfo, "WebPush: info\x00"...)
	keyInfo = append(keyInfo, uaPubBytes...)
	keyInfo = append(keyInfo, asPubBytes...)
	ikm, err := hkdf.Key(sha256.New, ecdhSecret, authSecret, string(keyInfo), 32)
	if err != nil {
		return nil, fmt.Errorf("derive IKM: %w", err)
	}

	// RFC 8291 Section 3.4: CEK (16 bytes) and NONCE (12 bytes) from IKM + salt.
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, fmt.Errorf("derive CEK: %w", err)
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, fmt.Errorf("derive nonce: %w", err)
	}

	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	// Single final record: plaintext || 0x02 delimiter.
	padded := make([]byte, len(plaintext)+1)
	copy(padded, plaintext)
	padded[len(plaintext)] = 0x02
	ciphertext := aead.Seal(nil, nonce, padded, nil)

	// RFC 8188 header: salt(16) || rs(4) || idlen(1) || keyid(65) || ciphertext.
	header := make([]byte, 16+4+1+len(asPubBytes))
	copy(header[0:16], salt)
	binary.BigEndian.PutUint32(header[16:20], 4096)
	header[20] = byte(len(asPubBytes))
	copy(header[21:], asPubBytes)

	out := make([]byte, 0, len(header)+len(ciphertext))
	out = append(out, header...)
	out = append(out, ciphertext...)
	return out, nil
}

func decodeBase64URLOrStd(s string) ([]byte, error) {
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.StdEncoding.DecodeString(s)
}
