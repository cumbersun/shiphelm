package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/realtimehub"
	"gateai_aicp/apps/backend/internal/svc"
)

// 名额泄漏的三条守卫（2026-09-10 test 实测：5 次之后该用户永久 429，直到 pod 重启）。
//
// 根因：名额在 handler 早期占下、靠 defer 归还，而长连 handler 只在 ctx.Done 时返回。
// 网关攥着上游连接不放、或客户端断了服务端没感知，ctx.Done 永远不来，名额永不归还。
// 这里不用 sqlmock：裸 svcCtx 下可见性校验回 "database not configured"，
// 对象进 denied、handler 照常写头进长连——正好是我们要测的那段。

func newRealtimeSlotTestCtx(t *testing.T, lifetime time.Duration) *svc.ServiceContext {
	t.Helper()
	svcCtx := &svc.ServiceContext{RealtimeHub: realtimehub.NewHub()}
	// 显式打开 SSE：2026-09-16 起 Enabled 缺省为 false（fail-closed，见 config.go 那段注释），
	// 测的就是 SSE 的行为，得自己把它打开，不能靠默认值——靠默认值的话，
	// 哪天默认值再变，这些用例会以"首帧没出来"这种看不懂的方式红掉。
	enabled := true
	svcCtx.Config.Realtime.SSE.Enabled = &enabled
	svcCtx.Config.Realtime.SSE.MaxConnectionSeconds = int(lifetime / time.Second)
	if lifetime > 0 && lifetime < time.Second {
		// 测试要的是"很快到期"，配置只有秒粒度：直接用最小值 1 秒。
		svcCtx.Config.Realtime.SSE.MaxConnectionSeconds = 1
	}
	return svcCtx
}

func realtimeRequest(t *testing.T, ctx context.Context) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/realtime/stream?objects=requirement:req-1", nil)
	return req.WithContext(context.WithValue(ctx, ctxkey.UserIDKey, "user-1"))
}

// 到寿命上限：服务端主动收尾、发 reconnect 帧、名额归还——之后同一用户能再连。
func TestRealtimeStreamReleasesSlotAtMaxLifetime(t *testing.T) {
	svcCtx := newRealtimeSlotTestCtx(t, time.Second)
	svcCtx.Config.Realtime.SSE.MaxConnectionsPerUser = 1
	recorder := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		defer close(done)
		// 用一个不会取消的 ctx：模拟"客户端断了但服务端永远收不到 ctx.Done"。
		RealtimeStreamHandler(svcCtx)(recorder, realtimeRequest(t, context.Background()))
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("到了寿命上限 handler 还没返回：名额会一直占着")
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `"type":"connected"`) || !strings.Contains(body, `"type":"reconnect"`) {
		t.Fatalf("收尾前没告诉前端这是计划内断开：%s", body)
	}
	// 名额真的还回来了：再连一次不该 429。
	if !svcCtx.RealtimeHub.AcquireUserSlot("user-1", 1) {
		t.Fatal("寿命到期后名额没归还，同一用户再也连不上")
	}
}

// 429 这条路不能消耗名额：占不到名额就返回，本来就没什么可归还的——
// 但如果实现改成"先占再判"，每次被拒都会漏一个。
func TestRealtimeStreamRejectedRequestDoesNotConsumeSlot(t *testing.T) {
	svcCtx := newRealtimeSlotTestCtx(t, 0)
	svcCtx.Config.Realtime.SSE.MaxConnectionsPerUser = 1
	if !svcCtx.RealtimeHub.AcquireUserSlot("user-1", 1) {
		t.Fatal("预置名额失败")
	}
	recorder := httptest.NewRecorder()
	RealtimeStreamHandler(svcCtx)(recorder, realtimeRequest(t, context.Background()))
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("want 429, got %d", recorder.Code)
	}
	svcCtx.RealtimeHub.ReleaseUserSlot("user-1")
	if !svcCtx.RealtimeHub.AcquireUserSlot("user-1", 1) {
		t.Fatal("被拒的那次请求把名额吃掉了")
	}
}

// 写失败 = 对端不在了，必须立刻归还名额，不能等 ctx.Done（它可能永远不来）。
//
// 用首帧的写失败来测：裸 svcCtx 下对象被 denied、没有订阅，长连里不会有业务帧可写；
// 而首帧、业务帧、ping 三处走的是同一个 writeSSEFrame，任一处的错误处理坏了这里都会红。
type brokenWriter struct {
	*httptest.ResponseRecorder
}

func (w *brokenWriter) Write(p []byte) (int, error) {
	return 0, errors.New("broken pipe")
}

func TestRealtimeStreamReleasesSlotWhenWriteFails(t *testing.T) {
	svcCtx := newRealtimeSlotTestCtx(t, 0)
	svcCtx.Config.Realtime.SSE.MaxConnectionsPerUser = 1
	writer := &brokenWriter{ResponseRecorder: httptest.NewRecorder()}

	done := make(chan struct{})
	go func() {
		defer close(done)
		RealtimeStreamHandler(svcCtx)(writer, realtimeRequest(t, context.Background()))
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("写失败之后 handler 没有结束：对端早不在了，名额还占着")
	}
	if !svcCtx.RealtimeHub.AcquireUserSlot("user-1", 1) {
		t.Fatal("写失败后名额没归还")
	}
}
