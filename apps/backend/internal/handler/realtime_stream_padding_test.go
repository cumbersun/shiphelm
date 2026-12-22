package handler

import (
	"bytes"
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 中间层按"块"缓冲时，低流量的 SSE 连首帧都出不来（2026-09-10 test 实测）。
// 填充是唯一在代码侧能做的事：首帧前、每个信号帧后各跟一段注释行，把块撑满。

func TestRealtimeStreamPadsBeforeConnectedFrame(t *testing.T) {
	svcCtx := newRealtimeSlotTestCtx(t, time.Second) // 1 秒寿命，handler 会自己收尾
	recorder := httptest.NewRecorder()
	RealtimeStreamHandler(svcCtx)(recorder, realtimeRequest(t, context.Background()))

	body := recorder.Body.Bytes()
	// 首帧是 map 序列化的，键按字母序，"type" 不一定在最前——只认 data: 行的起点。
	at := bytes.Index(body, []byte("data: "))
	if at < 0 || !bytes.Contains(body[at:], []byte(`"type":"connected"`)) {
		t.Fatalf("没有首帧：%s", body)
	}
	head := body[:at]
	if !bytes.HasPrefix(head, []byte(": ")) || len(head) < svcCtx.Config.RealtimePaddingBytes() {
		t.Fatalf("首帧前的填充不足（%d 字节，要 ≥ %d）或不是注释行：%q…",
			len(head), svcCtx.Config.RealtimePaddingBytes(), string(head[:min(len(head), 20)]))
	}
	// 填充必须是合法的 SSE 注释：每行冒号开头，且不能夹带空行（空行会派发空事件）。
	for _, line := range strings.Split(strings.TrimSuffix(string(head), "\n"), "\n") {
		if !strings.HasPrefix(line, ":") {
			t.Fatalf("填充里出现非注释行：%q", line)
		}
	}
}

func TestRealtimeStreamPaddingCanBeTurnedOff(t *testing.T) {
	svcCtx := newRealtimeSlotTestCtx(t, time.Second)
	zero := 0
	svcCtx.Config.Realtime.SSE.PaddingBytes = &zero
	recorder := httptest.NewRecorder()
	RealtimeStreamHandler(svcCtx)(recorder, realtimeRequest(t, context.Background()))
	body := recorder.Body.String()
	if !strings.HasPrefix(body, "data: ") || !strings.Contains(body, `"type":"connected"`) {
		t.Fatalf("显式配 0 仍然有填充：%q…", body[:min(len(body), 40)])
	}
}

func TestWriteSSEPaddingIsASingleCommentLine(t *testing.T) {
	recorder := httptest.NewRecorder()
	if err := writeSSEPadding(recorder, 100); err != nil {
		t.Fatal(err)
	}
	out := recorder.Body.String()
	if !strings.HasPrefix(out, ": ") || !strings.HasSuffix(out, "\n") || strings.Contains(out, "\n\n") || len(out) < 100 {
		t.Fatalf("填充形状不对：%q", out)
	}
	recorder = httptest.NewRecorder()
	_ = writeSSEPadding(recorder, 0)
	if recorder.Body.Len() != 0 {
		t.Fatal("n<=0 不该写任何东西")
	}
}
