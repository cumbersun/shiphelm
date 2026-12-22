package handler

import (
	"fmt"
	"net/http"
	"time"

	topiclogic "gateai_aicp/apps/backend/internal/logic/topic"
	"gateai_aicp/apps/backend/internal/svc"
)

// TopicStreamHandler 浏览器 SSE：订阅某 topic 的实时事件（消息流/工具调用/编排进度）。
// 注意：本路由必须在「无 timeout、无 audit 缓冲」的路由组注册，否则长连会被中间件掐断。
func TopicStreamHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s := topiclogic.New(svcCtx)
		if !s.Enabled() {
			http.Error(w, "topic disabled", http.StatusServiceUnavailable)
			return
		}
		topicID := topicParam(r, "topicId")
		if err := s.VerifyTopicAccess(r.Context(), topicUserID(r), topicID); err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		h.Set("Connection", "keep-alive")
		h.Set("X-Accel-Buffering", "no") // 关闭 nginx 缓冲
		w.WriteHeader(http.StatusOK)

		sub := svcCtx.TopicHub.Subscribe(topicID)
		defer svcCtx.TopicHub.Unsubscribe(topicID, sub)

		writeFrame(w, []byte(fmt.Sprintf(`{"type":"connected","topicId":%q,"at":%d}`, topicID, time.Now().UnixMilli())))
		flusher.Flush()

		ping := time.NewTicker(25 * time.Second)
		defer ping.Stop()

		ctx := r.Context()
		for {
			select {
			case <-ctx.Done():
				return
			case frame, ok := <-sub.C():
				if !ok {
					return
				}
				writeFrame(w, frame)
				flusher.Flush()
			case <-ping.C:
				writeFrame(w, []byte(fmt.Sprintf(`{"type":"ping","at":%d}`, time.Now().UnixMilli())))
				flusher.Flush()
			}
		}
	}
}

func writeFrame(w http.ResponseWriter, frame []byte) {
	_, _ = w.Write([]byte("data: "))
	_, _ = w.Write(frame)
	_, _ = w.Write([]byte("\n\n"))
}
