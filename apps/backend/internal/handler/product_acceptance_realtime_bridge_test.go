package handler

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/realtimehub"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

type acceptanceRealtimeRequirements struct{ model.RequirementsModel }

func (acceptanceRealtimeRequirements) FindOne(_ context.Context, id string) (*model.Requirements, error) {
	if id == "dependency" {
		return nil, errors.New("private-source-dependency-detail")
	}
	if id != "readable" && id != "forbidden" && id != "deleted" {
		return nil, model.ErrNotFound
	}
	creator := "other-user"
	if id == "readable" {
		creator = "reader"
	}
	return &model.Requirements{Id: id, Status: "ACTIVE", Extra: "{}", CreatedBy: sql.NullString{String: creator, Valid: true}, DeletedAt: sql.NullTime{Time: time.Now(), Valid: id == "deleted"}}, nil
}

// HTTP/SSE and both Redis bridges are real production components. Identity and
// requirement storage are boundary substitutes; no JWT/SSO or deployed Redis
// claim is made. Published frames follow the producer's five-field contract.
func TestAcceptanceRealtimeRedisBridgeFiltersPrivateAndUnreadableObjects(t *testing.T) {
	redisServer := miniredis.RunT(t)
	bridgeCtx, stopBridge := context.WithCancel(context.Background())
	defer stopBridge()
	services := make([]*svc.ServiceContext, 2)
	for i := range services {
		services[i] = newRealtimeSlotTestCtx(t, 0)
		services[i].RequirementsModel = acceptanceRealtimeRequirements{}
		zero := 0
		services[i].Config.Realtime.SSE.PaddingBytes = &zero
		client := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
		defer func() {
			stopBridge()
			_ = client.Close()
		}()
		services[i].RealtimeHub.StartRedisBridge(bridgeCtx, client)
	}
	deadline := time.Now().Add(2 * time.Second)
	for redisServer.PubSubNumPat() != 2 {
		if time.Now().After(deadline) {
			t.Fatal("both Redis bridges did not subscribe")
		}
		time.Sleep(time.Millisecond)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		index := 0
		if r.URL.Path == "/replica-b" {
			index = 1
		}
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "reader")
		RealtimeStreamHandler(services[index])(w, r.WithContext(ctx))
	}))
	defer server.Close()
	requested := "requirement:readable,requirement:forbidden,requirement:deleted,requirement:dependency,requirement:missing,product_acceptance_selection:hidden,mission:visible"
	type stream struct {
		frames   <-chan map[string]any
		failures <-chan error
		close    func()
	}
	open := func(path string) stream {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path+"?objects="+url.QueryEscape(requested), nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		response, err := server.Client().Do(request)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if response.StatusCode != 200 || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
			response.Body.Close()
			cancel()
			t.Fatalf("not an SSE stream: %d", response.StatusCode)
		}
		frames := make(chan map[string]any, 8)
		failures := make(chan error, 1)
		go func() {
			scanner := bufio.NewScanner(response.Body)
			for scanner.Scan() {
				line := scanner.Text()
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				var frame map[string]any
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &frame); err != nil {
					failures <- err
					return
				}
				select {
				case frames <- frame:
				case <-ctx.Done():
					return
				}
			}
			if err := scanner.Err(); err != nil && ctx.Err() == nil {
				failures <- err
			}
		}()
		return stream{frames, failures, func() { cancel(); response.Body.Close() }}
	}
	a, b := open("/replica-a"), open("/replica-b")
	defer a.close()
	defer b.close()
	next := func(s stream) map[string]any {
		t.Helper()
		select {
		case frame := <-s.frames:
			return frame
		case err := <-s.failures:
			t.Fatal(err)
		case <-time.After(2 * time.Second):
			t.Fatal("SSE frame missing")
		}
		return nil
	}
	for _, s := range []stream{a, b} {
		frame := next(s)
		if frame["type"] != "connected" || !reflect.DeepEqual(frame["objects"], []any{"requirement:readable"}) {
			t.Fatalf("wrong visibility projection: %v", frame)
		}
		denied, ok := frame["denied"].([]any)
		if !ok || len(denied) != 6 {
			t.Fatalf("denials missing: %v", frame)
		}
		body, _ := json.Marshal(frame)
		if strings.Contains(string(body), "private-source-dependency-detail") {
			t.Fatal("source dependency error leaked to stream")
		}
	}
	publisher := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	defer publisher.Close()
	publish := func(kind, id, body string) {
		t.Helper()
		if err := publisher.Publish(context.Background(), realtimehub.ChannelPrefix+kind+":"+id, body).Err(); err != nil {
			t.Fatal(err)
		}
	}
	// All injected private/denied frames precede the valid frame on one Redis
	// connection. If either bridge subscribes them, the next HTTP frame fails.
	for _, target := range []struct{ kind, id string }{
		{"product_acceptance_selection", "hidden"}, {"mission", "visible"}, {"requirement", "forbidden"}, {"requirement", "deleted"}, {"requirement", "dependency"}, {"requirement", "missing"},
	} {
		publish(target.kind, target.id, `{"private":"private-frozen-marker"}`)
	}
	for revision := 1; revision <= 2; revision++ {
		frame := fmt.Sprintf(`{"event":"requirement.updated","object_type":"requirement","object_id":"readable","changed_at":"2026-11-02T03:00:0%dZ","source":"human"}`, revision)
		publish("requirement", "readable", frame)
		for _, s := range []stream{a, b} {
			got := next(s)
			var want map[string]any
			if err := json.Unmarshal([]byte(frame), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("private frame or altered signal reached SSE: %v", got)
			}
		}
	}
}
