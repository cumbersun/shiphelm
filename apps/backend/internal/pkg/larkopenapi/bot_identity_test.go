package larkopenapi

import (
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
)

func TestCurrentBotIdentityIsAppScopedAndSharesConcurrentReads(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/open-apis/bot/v3/info" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		calls.Add(1)
		_, _ = w.Write([]byte(`{"code":0,"bot":{"open_id":"ou_bot","app_name":"Abee"}}`))
	})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := c.CurrentBotOpenID(t.Context())
			if err != nil || id != "ou_bot" {
				t.Errorf("id=%s err=%v", id, err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("identity reads amplified: %d", calls.Load())
	}
	other := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"bot":{"open_id":"ou_other"}}`))
	})
	if id, err := other.CurrentBotOpenID(t.Context()); err != nil || id != "ou_other" {
		t.Fatalf("cross-app identity: %s %v", id, err)
	}
}

func TestCurrentBotIdentityDoesNotTurnFailureIntoHumanIdentity(t *testing.T) {
	for _, body := range []string{`{"code":99991672}`, `{"code":0,"bot":{}}`, `{"code":0,"bot":{"open_id":"cli_app"}}`} {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) })
		if id, err := c.CurrentBotOpenID(t.Context()); err == nil || id != "" {
			t.Fatalf("unproven identity accepted: %s %v", id, err)
		}
	}
}
