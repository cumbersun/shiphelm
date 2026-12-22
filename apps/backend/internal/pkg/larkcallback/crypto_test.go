package larkcallback

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"testing"
)

func TestDecrypt_OfficialVector(t *testing.T) {
	t.Parallel()
	// 飞书文档示例：encrypt_key="test key" → "hello world"
	plain, err := Decrypt("test key", "P37w+VZImNgPEO1RBhJ6RtKl7n6zymIbEG1pReEzghk=")
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != "hello world" {
		t.Fatalf("got %q", plain)
	}
}

func TestDecrypt_RoundTripJSON(t *testing.T) {
	t.Parallel()
	key := "callback-encrypt-key"
	want := `{"challenge":"c-1","token":"tok","type":"url_verification"}`
	cipherB64 := mustEncrypt(t, key, []byte(want))
	got, err := Decrypt(key, cipherB64)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got %q", got)
	}
}

func TestVerifySignature(t *testing.T) {
	t.Parallel()
	key := "enc-key"
	body := []byte(`{"encrypt":"abc"}`)
	ts, nonce := "1710000000", "n-1"
	h := sha256.New()
	_, _ = h.Write([]byte(ts + nonce + key))
	_, _ = h.Write(body)
	sig := hex.EncodeToString(h.Sum(nil))
	if !VerifySignature(key, ts, nonce, body, sig) {
		t.Fatal("expected match")
	}
	if VerifySignature(key, ts, nonce, body, "deadbeef") {
		t.Fatal("expected mismatch")
	}
}

func mustEncrypt(t *testing.T, encryptKey string, plain []byte) string {
	t.Helper()
	sum := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		t.Fatal(err)
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	padded := append(plain, make([]byte, pad)...)
	for i := range pad {
		padded[len(plain)+i] = byte(pad)
	}
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		t.Fatal(err)
	}
	mode := cipher.NewCBCEncrypter(block, iv)
	ct := make([]byte, len(padded))
	mode.CryptBlocks(ct, padded)
	return base64.StdEncoding.EncodeToString(append(iv, ct...))
}
