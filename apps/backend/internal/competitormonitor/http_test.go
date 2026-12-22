package competitormonitor

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestReportHTTPAuthenticationValidationAndIdempotency(t *testing.T) {
	s, _, _ := testService(t)
	call := func(raw []byte, token string) int {
		req := httptest.NewRequest("POST", "/internal/v1/competitor-monitor/reports", bytes.NewReader(raw))
		req.Header.Set("X-Service-Token", token)
		w := httptest.NewRecorder()
		s.ReportHTTP(w, req)
		return w.Code
	}
	raw := fixture(t, "release-report.json")
	if code := call(raw, ""); code != 401 {
		t.Fatal(code)
	}
	if code := call(raw, "wrong"); code != 401 {
		t.Fatal(code)
	}
	if code := call(raw, "service"); code != 202 {
		t.Fatal(code)
	}
	if code := call(raw, "service"); code != 200 {
		t.Fatal(code)
	}
	if code := call([]byte(strings.Replace(string(raw), "尚未验证", "仍未验证", 1)), "service"); code != 409 {
		t.Fatal(code)
	}
	if code := call([]byte(`{"owners":[]}`), "service"); code != 422 {
		t.Fatal(code)
	}
	if code := call(bytes.Repeat([]byte(" "), MaxBody+1), "service"); code != 413 {
		t.Fatal(code)
	}
}
func TestCallbackRequiresSignatureContextAndEnqueuesOnce(t *testing.T) {
	s, _, m := testService(t)
	cfg := s.Config()
	cfg.EncryptKey = "fixture-key"
	cfg.VerificationToken = "verify"
	s.Config = func() Config { return cfg }
	ctx := httptest.NewRequest("GET", "/", nil).Context()
	s.Accept(ctx, fixture(t, "release-report.json"))
	s.Prepare(ctx)
	s.DispatchOnce(ctx)
	var job Delivery
	s.DB.Where("kind = ?", "summary").First(&job)
	payload := map[string]any{"schema": "2.0", "header": map[string]any{"event_type": "card.action.trigger", "app_id": "app", "token": "verify"}, "event": map[string]any{"context": map[string]any{"open_chat_id": "oc_test", "open_message_id": "om_summary"}, "action": map[string]any{"value": map[string]string{"action": "competitor_monitor.show_detail", "delivery_id": job.ID, "item_id": "9ace073420ac819dac3f159aa85a2718c7605a7034050f399dc46d0a71a71b49"}}}}
	raw, _ := json.Marshal(payload)
	call := func(raw []byte, signed bool, stamp string) int {
		req := httptest.NewRequest("POST", "/internal/v1/lark/competitor-monitor/card-actions", bytes.NewReader(raw))
		req.Header.Set("X-Lark-Request-Timestamp", stamp)
		req.Header.Set("X-Lark-Request-Nonce", "nonce")
		if signed {
			sum := sha256.Sum256(append([]byte(stamp+"nonce"+cfg.EncryptKey), raw...))
			req.Header.Set("X-Lark-Signature", hex.EncodeToString(sum[:]))
		}
		w := httptest.NewRecorder()
		s.CallbackHTTP(w, req)
		return w.Code
	}
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	if code := call(raw, false, stamp); code != 401 {
		t.Fatal(code)
	}
	if code := call(raw, true, "1"); code != 401 {
		t.Fatal(code)
	}
	for n := 0; n < 2; n++ {
		if code := call(raw, true, stamp); code != 200 {
			t.Fatal(code)
		}
	}
	s.DispatchOnce(ctx)
	if m.replies != 1 {
		t.Fatal(m.replies)
	}
	raw = bytes.Replace(raw, []byte("oc_test"), []byte("oc_foreign"), 1)
	if code := call(raw, true, stamp); code != 200 {
		t.Fatal(code)
	}
	var count int64
	s.DB.Model(&Delivery{}).Where("kind = ?", "detail").Count(&count)
	if count != 1 {
		t.Fatal(count)
	}
}

func TestCallbackDecryptsAuthenticatedPayload(t *testing.T) {
	s, _, _ := testService(t)
	cfg := s.Config()
	cfg.EncryptKey = "test-key"
	cfg.VerificationToken = "verify"
	s.Config = func() Config { return cfg }
	plaintext := []byte(`{"type":"url_verification","token":"verify","challenge":"challenge-123"}`)
	sum := sha256.Sum256([]byte(cfg.EncryptKey))
	block, e := aes.NewCipher(sum[:])
	if e != nil {
		t.Fatal(e)
	}
	padding := aes.BlockSize - len(plaintext)%aes.BlockSize
	plaintext = append(plaintext, bytes.Repeat([]byte{byte(padding)}, padding)...)
	iv := make([]byte, aes.BlockSize)
	encrypted := make([]byte, len(plaintext))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(encrypted, plaintext)
	raw, _ := json.Marshal(map[string]string{"encrypt": base64.StdEncoding.EncodeToString(append(iv, encrypted...))})
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature := sha256.Sum256(append([]byte(stamp+"nonce"+cfg.EncryptKey), raw...))
	req := httptest.NewRequest("POST", "/", bytes.NewReader(raw))
	req.Header.Set("X-Lark-Request-Timestamp", stamp)
	req.Header.Set("X-Lark-Request-Nonce", "nonce")
	req.Header.Set("X-Lark-Signature", hex.EncodeToString(signature[:]))
	w := httptest.NewRecorder()
	s.CallbackHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "challenge-123") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestUnavailableRequirementEntryUsesAuthenticatedContext(t *testing.T) {
	s, _, _ := testService(t)
	cfg := s.Config()
	cfg.EncryptKey = "fixture-key"
	cfg.VerificationToken = "verify"
	s.Config = func() Config { return cfg }
	for _, app := range []string{"app", "foreign-app"} {
		raw, _ := json.Marshal(map[string]any{"header": map[string]string{"event_type": "card.action.trigger", "app_id": app, "token": "verify"}, "event": map[string]any{"action": map[string]any{"value": map[string]string{"action": "competitor_monitor.requirement_entry_unavailable"}}}})
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		sum := sha256.Sum256(append([]byte(stamp+"nonce"+cfg.EncryptKey), raw...))
		req := httptest.NewRequest("POST", "/", bytes.NewReader(raw))
		req.Header.Set("X-Lark-Request-Timestamp", stamp)
		req.Header.Set("X-Lark-Request-Nonce", "nonce")
		req.Header.Set("X-Lark-Signature", hex.EncodeToString(sum[:]))
		w := httptest.NewRecorder()
		s.CallbackHTTP(w, req)
		if app == "app" {
			if w.Code != 200 || !strings.Contains(w.Body.String(), "尚未接入") {
				t.Fatal(w.Code, w.Body.String())
			}
		} else if w.Code != 401 {
			t.Fatal("foreign app accepted", w.Code)
		}
	}
}

// Credentials are read per request from the live configuration, not captured at startup.
func TestReportHTTPUsesRotatedServiceToken(t *testing.T) {
	s, _, _ := testService(t)
	live := s.Config()
	s.Config = func() Config { return live }
	raw := fixture(t, "release-report.json")
	call := func(token string) int {
		req := httptest.NewRequest("POST", "/internal/v1/competitor-monitor/reports", bytes.NewReader(raw))
		req.Header.Set("X-Service-Token", token)
		w := httptest.NewRecorder()
		s.ReportHTTP(w, req)
		return w.Code
	}
	if got := call("service"); got != 202 {
		t.Fatal(got)
	}
	live.ServiceToken = "rotated-test-token"
	if got := call("service"); got != 401 {
		t.Fatal("old token accepted", got)
	}
	if got := call(live.ServiceToken); got != 200 {
		t.Fatal("new token rejected", got)
	}
}
