// Package crypto encrypts secrets stored in the database (random values,
// cluster tokens, OIDC/LDAP secrets) with AES-256-GCM.
//
// Keys come from ENCRYPTION_KEYS as "id1:base64key,id2:base64key".
// The first key encrypts new data; all keys can decrypt, so a key can be
// rotated by putting a new key first and re-encrypting in the background.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const formatVersion = "v1"

// KeyRing holds the encryption keys.
type KeyRing struct {
	primaryID string
	ciphers   map[string]cipher.AEAD
}

// ParseKeyRing reads "id1:base64key,id2:base64key". Every key must be 32 bytes.
func ParseKeyRing(spec string) (*KeyRing, error) {
	ring := &KeyRing{ciphers: map[string]cipher.AEAD{}}

	for _, entry := range strings.Split(spec, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		id, encoded, ok := strings.Cut(entry, ":")
		if !ok || id == "" || strings.Contains(id, ":") {
			return nil, errors.New("encryption key entries must look like id:base64key")
		}
		if _, dup := ring.ciphers[id]; dup {
			return nil, fmt.Errorf("encryption key id %q is listed twice", id)
		}
		key, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("encryption key %q: not valid base64", id)
		}
		if len(key) != 32 {
			return nil, fmt.Errorf("encryption key %q: must be 32 bytes, got %d", id, len(key))
		}
		aead, err := newAEAD(key)
		if err != nil {
			return nil, fmt.Errorf("encryption key %q: %w", id, err)
		}
		ring.ciphers[id] = aead
		if ring.primaryID == "" {
			ring.primaryID = id
		}
	}

	if ring.primaryID == "" {
		return nil, errors.New("no encryption key configured")
	}
	return ring, nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Encrypt returns "v1:<keyid>:<base64(nonce|ciphertext)>". context binds the
// ciphertext to where it is stored (e.g. "app/<id>/random/token"), so a value
// copied into another row will not decrypt.
func (r *KeyRing) Encrypt(plaintext []byte, context string) (string, error) {
	aead := r.ciphers[r.primaryID]
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("read random nonce: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, plaintext, []byte(context))
	return formatVersion + ":" + r.primaryID + ":" + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt reverses Encrypt. context must be the same value used to encrypt.
func (r *KeyRing) Decrypt(text string, context string) ([]byte, error) {
	parts := strings.SplitN(text, ":", 3)
	if len(parts) != 3 || parts[0] != formatVersion {
		return nil, errors.New("decrypt: unknown ciphertext format")
	}
	aead, ok := r.ciphers[parts[1]]
	if !ok {
		return nil, fmt.Errorf("decrypt: key %q is not configured", parts[1])
	}
	sealed, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil || len(sealed) < aead.NonceSize() {
		return nil, errors.New("decrypt: damaged ciphertext")
	}
	nonce, ciphertext := sealed[:aead.NonceSize()], sealed[aead.NonceSize():]
	plaintext, err := aead.Open(nil, nonce, ciphertext, []byte(context))
	if err != nil {
		return nil, errors.New("decrypt: wrong key, wrong context or tampered data")
	}
	return plaintext, nil
}
