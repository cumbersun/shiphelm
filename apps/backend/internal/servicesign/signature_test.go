package servicesign

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSignedRequestAndReplayBoundary(t *testing.T) {
	priv := make([]byte, 32)
	_, _ = rand.Read(priv)
	seen := map[string]bool{}
	now := time.Unix(1800000000, 0)
	v := Verifier{Secret: priv, Now: func() time.Time { return now }, Claim: func(_ context.Context, n string, ttl time.Duration) (bool, error) {
		if seen[n] {
			return false, nil
		}
		seen[n] = true
		return true, nil
	}}
	create := func() *http.Request {
		r := httptest.NewRequest("POST", "http://localhost:9580/internal/v1/cosignal/oauth/token?a=1&b=2", strings.NewReader("body"))
		r.Header.Set("Authorization", "Bearer user")
		if err := Sign(r, []byte("body"), priv, now); err != nil {
			t.Fatal(err)
		}
		return r
	}
	next := v.Wrap(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	call := func(r *http.Request) int { rec := httptest.NewRecorder(); next(rec, r); return rec.Code }
	for _, change := range []func(*http.Request){func(r *http.Request) { r.Header.Set("Authorization", "Bearer other") }, func(r *http.Request) { r.URL.RawQuery = "b=2&a=1" }, func(r *http.Request) { r.Method = "GET" }, func(r *http.Request) { r.Header.Set("X-Signature-Version", "1") }, func(r *http.Request) { r.Body = http.NoBody }, func(r *http.Request) { r.URL.Path += "/other" }} {
		r := create()
		change(r)
		if call(r) != 401 {
			t.Fatal("tampered request accepted")
		}
	}
	r := create()
	copy := r.Clone(context.Background())
	copy.Body = http.NoBody
	nonce := r.Header.Get("X-Nonce")
	if call(r) != 204 {
		t.Fatal("valid signature rejected")
	}
	replay := create()
	replay.Header.Set("X-Nonce", nonce)
	replay.Header.Set("X-Signature", copy.Header.Get("X-Signature"))
	if call(replay) != 409 {
		t.Fatal("replay accepted")
	}
	r = create()
	now = now.Add(6 * time.Minute)
	if call(r) != 401 {
		t.Fatal("expired signature accepted")
	}
	v.Claim = func(context.Context, string, time.Duration) (bool, error) { return false, errors.New("redis offline") }
	next = v.Wrap(func(w http.ResponseWriter, r *http.Request) { t.Fatal("fail-open") })
	if call(create()) != 503 {
		t.Fatal("redis failure not closed")
	}
}

func TestHMACWireAndWrongSecret(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	r := httptest.NewRequest("POST", Prefix+"/oauth/token", strings.NewReader("body"))
	now := time.Now()
	if err := Sign(r, []byte("body"), key, now); err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(canonical(r, []byte("body")))
	if r.Header.Get("X-Signature") != base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
		t.Fatal("not HMAC-SHA256")
	}
	v := Verifier{Secret: []byte("11234567890123456789012345678901"), Claim: func(context.Context, string, time.Duration) (bool, error) {
		t.Fatal("invalid MAC reached replay store")
		return true, nil
	}}
	w := httptest.NewRecorder()
	v.Wrap(func(http.ResponseWriter, *http.Request) { t.Fatal("wrong secret accepted") })(w, r)
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	for _, raw := range []string{"", "bad", base64.StdEncoding.EncodeToString([]byte("short"))} {
		if _, err := ParseSecret(raw); err == nil {
			t.Fatal("invalid secret accepted")
		}
	}
	if _, err := ParseSecret(base64.StdEncoding.EncodeToString(key)); err != nil {
		t.Fatal(err)
	}
}
