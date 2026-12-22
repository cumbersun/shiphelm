// Package servicesign implements cosignal-hmac-v2. Keep both repositories' wire format identical.
package servicesign

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

const Prefix = "/internal/v1/cosignal"
const MaxBody = 2 << 20

func digest(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }
func canonical(r *http.Request, body []byte) []byte {
	raw, _ := json.Marshal([]string{"cosignal-hmac-v2", "codrive-inner", "cosignal", r.Header.Get("X-Timestamp"), r.Header.Get("X-Nonce"), r.Method, r.URL.EscapedPath(), r.URL.RawQuery, digest(body), digest([]byte(r.Header.Get("Authorization"))), r.Header.Get("Content-Type")})
	return raw
}
func Sign(r *http.Request, body []byte, key []byte, now time.Time) error {
	if len(key) != 32 {
		return errors.New("invalid signing key")
	}
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	r.Header.Set("X-Service-Id", "cosignal")
	r.Header.Set("X-Signature-Version", "2")
	r.Header.Set("X-Timestamp", strconv.FormatInt(now.Unix(), 10))
	r.Header.Set("X-Nonce", hex.EncodeToString(nonce))
	r.Header.Set("X-Signature", base64.StdEncoding.EncodeToString(mac(key, canonical(r, body))))
	return nil
}

type Verifier struct {
	Secret []byte
	Now    func() time.Time
	Claim  func(context.Context, string, time.Duration) (bool, error)
}

func (v Verifier) Wrap(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reject := func(status int) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"service_authentication_failed"}`))
		}
		for _, name := range []string{"X-Service-Id", "X-Signature-Version", "X-Timestamp", "X-Nonce", "X-Signature", "Authorization", "Content-Type"} {
			if len(r.Header.Values(name)) > 1 {
				reject(401)
				return
			}
		}
		if r.Header.Get("X-Service-Id") != "cosignal" || r.Header.Get("X-Signature-Version") != "2" {
			reject(401)
			return
		}
		key := v.Secret
		stamp, err := strconv.ParseInt(r.Header.Get("X-Timestamp"), 10, 64)
		now := time.Now()
		if v.Now != nil {
			now = v.Now()
		}
		nonce, nonceErr := hex.DecodeString(r.Header.Get("X-Nonce"))
		if err != nil || stamp < now.Unix()-300 || stamp > now.Unix()+300 || nonceErr != nil || len(nonce) != 32 || len(key) != 32 {
			reject(401)
			return
		}
		signature, err := base64.StdEncoding.DecodeString(r.Header.Get("X-Signature"))
		if err != nil {
			reject(401)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, MaxBody+1))
		if err != nil || len(body) > MaxBody {
			reject(413)
			return
		}
		r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(body))
		if !hmac.Equal(mac(key, canonical(r, body)), signature) {
			reject(401)
			return
		}
		if v.Claim == nil {
			reject(503)
			return
		}
		// The TTL covers both sides of the permitted clock skew (including future timestamps).
		fresh, err := v.Claim(r.Context(), "cosignal:signature:"+digest([]byte("hmac-v2:"+r.Header.Get("X-Nonce"))), 601*time.Second)
		if err != nil {
			reject(503)
			return
		}
		if !fresh {
			reject(409)
			return
		}
		next(w, r)
	}
}

func mac(key, body []byte) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write(body)
	return h.Sum(nil)
}
