package webhook

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
)

const encryptedSecretPrefix = "v1:"

func EncryptSecret(secret string, key string) (string, error) {
	secret = strings.TrimSpace(secret)
	key = strings.TrimSpace(key)
	if secret == "" {
		return "", nil
	}
	if key == "" {
		return "", fmt.Errorf("webhook secret encryption key is required")
	}
	block, err := aes.NewCipher(secretKey(key))
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	raw := append(nonce, gcm.Seal(nil, nonce, []byte(secret), nil)...)
	return encryptedSecretPrefix + base64.StdEncoding.EncodeToString(raw), nil
}

func DecryptSecret(ciphertext string, key string) (string, error) {
	ciphertext = strings.TrimSpace(ciphertext)
	key = strings.TrimSpace(key)
	if ciphertext == "" {
		return "", nil
	}
	if key == "" {
		return "", fmt.Errorf("webhook secret encryption key is required")
	}
	if !strings.HasPrefix(ciphertext, encryptedSecretPrefix) {
		return "", fmt.Errorf("unsupported webhook secret ciphertext")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, encryptedSecretPrefix))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(secretKey(key))
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", fmt.Errorf("webhook secret ciphertext is too short")
	}
	nonce := raw[:gcm.NonceSize()]
	body := raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, body, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func secretKey(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}
