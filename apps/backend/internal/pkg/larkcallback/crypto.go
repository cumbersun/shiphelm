package larkcallback

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

// Decrypt 解密飞书 Encrypt Key 加密推送。算法：AES-256-CBC，key=SHA256(encryptKey)，密文=base64(iv+ciphertext)，PKCS7。
// 见 https://open.feishu.cn/document/ukTMukTMukTM/uYDNxYjL2QTM24iN0EjN/event-subscription-configure-/encrypt-key-encryption-configuration-case
func Decrypt(encryptKey, cipherB64 string) ([]byte, error) {
	encryptKey = strings.TrimSpace(encryptKey)
	cipherB64 = strings.TrimSpace(cipherB64)
	if encryptKey == "" || cipherB64 == "" {
		return nil, errors.New("larkcallback: empty encrypt payload")
	}
	blob, err := base64.StdEncoding.DecodeString(cipherB64)
	if err != nil {
		return nil, err
	}
	if len(blob) < aes.BlockSize {
		return nil, errors.New("larkcallback: ciphertext too short")
	}
	sum := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, err
	}
	iv, data := blob[:aes.BlockSize], blob[aes.BlockSize:]
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, errors.New("larkcallback: invalid ciphertext length")
	}
	mode := cipher.NewCBCDecrypter(block, iv)
	plain := make([]byte, len(data))
	mode.CryptBlocks(plain, data)
	return pkcs7Unpad(plain)
}

// VerifySignature 校验 X-Lark-Signature = SHA256(timestamp + nonce + encryptKey + rawBody)。
func VerifySignature(encryptKey, timestamp, nonce string, rawBody []byte, signature string) bool {
	encryptKey = strings.TrimSpace(encryptKey)
	signature = strings.TrimSpace(signature)
	if encryptKey == "" || signature == "" {
		return false
	}
	h := sha256.New()
	_, _ = h.Write([]byte(timestamp))
	_, _ = h.Write([]byte(nonce))
	_, _ = h.Write([]byte(encryptKey))
	_, _ = h.Write(rawBody)
	want := hex.EncodeToString(h.Sum(nil))
	if len(want) != len(signature) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(want)), []byte(strings.ToLower(signature))) == 1
}

func pkcs7Unpad(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("larkcallback: empty plaintext")
	}
	pad := int(b[len(b)-1])
	if pad == 0 || pad > len(b) {
		return nil, errors.New("larkcallback: invalid pkcs7 padding")
	}
	for i := 0; i < pad; i++ {
		if b[len(b)-1-i] != byte(pad) {
			return nil, errors.New("larkcallback: invalid pkcs7 padding")
		}
	}
	return b[:len(b)-pad], nil
}
