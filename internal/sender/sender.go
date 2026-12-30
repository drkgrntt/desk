// Package sender seals who a feedback sender is into an opaque token. A host app
// seals one with the project's secret; only desk and that app can make or read
// it, and no personal data is visible in a URL or cookie.
package sender

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

// ErrBadToken covers every reason a token is refused.
var ErrBadToken = errors.New("bad or expired token")

// Purposes keep a short link token from being used as a long-lived cookie.
const (
	PurposeEnter   = "enter"
	PurposeSession = "session"
)

// Identity is who is sending.
type Identity struct {
	Email   string    `json:"email"`
	Name    string    `json:"name,omitempty"`
	Page    string    `json:"page,omitempty"`
	Expires time.Time `json:"exp"`
}

func gcm(secret string) (cipher.AEAD, error) {
	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Seal makes a token.
func Seal(secret, purpose string, id Identity) (string, error) {
	aead, err := gcm(secret)
	if err != nil {
		return "", err
	}
	plain, err := json.Marshal(id)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(aead.Seal(nonce, nonce, plain, []byte(purpose))), nil
}

// Open reads a token made with the same secret and purpose that has not expired.
func Open(secret, purpose, token string, now time.Time) (Identity, error) {
	var id Identity
	aead, err := gcm(secret)
	if err != nil {
		return id, err
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) < aead.NonceSize() {
		return id, ErrBadToken
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], []byte(purpose))
	if err != nil || json.Unmarshal(plain, &id) != nil {
		return Identity{}, ErrBadToken
	}
	id.Email = strings.ToLower(strings.TrimSpace(id.Email))
	if id.Email == "" || !now.Before(id.Expires) {
		return Identity{}, ErrBadToken
	}
	return id, nil
}
