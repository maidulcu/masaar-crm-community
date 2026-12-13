// Package secretbox seals secrets stored in the database (AES-256-GCM).
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
)

// Box seals and opens secrets for one purpose. Boxes for different purposes derive different
// keys from the same key material, so a value sealed for one cannot be opened as another.
type Box struct{ aead cipher.AEAD }

// New derives a key for purpose from keyMaterial (any length).
func New(purpose, keyMaterial string) (*Box, error) {
	if purpose == "" || keyMaterial == "" {
		return nil, errors.New("secretbox: purpose and key are required")
	}
	k := sha256.Sum256([]byte("masaar-secretbox:" + purpose + ":" + keyMaterial))
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Seal encrypts a secret.
func (b *Box) Seal(plain string) (string, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return "v1:" + base64.RawStdEncoding.EncodeToString(b.aead.Seal(nonce, nonce, []byte(plain), nil)), nil
}

// Open decrypts a sealed secret.
func (b *Box) Open(sealed string) (string, error) {
	raw, ok := strings.CutPrefix(sealed, "v1:")
	if !ok {
		return "", errors.New("secretbox: unknown format")
	}
	data, err := base64.RawStdEncoding.DecodeString(raw)
	if err != nil || len(data) < b.aead.NonceSize() {
		return "", errors.New("secretbox: corrupt value")
	}
	plain, err := b.aead.Open(nil, data[:b.aead.NonceSize()], data[b.aead.NonceSize():], nil)
	if err != nil {
		return "", errors.New("secretbox: cannot decrypt (was the key changed?)")
	}
	return string(plain), nil
}
