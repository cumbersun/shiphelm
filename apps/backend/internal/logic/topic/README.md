# Topic 协作 Logic 导航

## 核心职责

Topic Room（频道）、话题线程、消息流、Agent Turn 编排、Autopilot Mission、DevSession 与 HTML 产物的领域逻辑。对应 Outer API 前缀 `/api/topic/*`。

## 关键文件与入口 (Files & Entrypoints)

- [`ingest.go`](./ingest.go) — Agent 事件回灌（turn events）
- [`mission.go`](./mission.go) — Auto Mission 生命周期（checkpoint / finish / kill）
- 其余 Topic 逻辑多数在父目录 `logic/topic_*.go` 或 handler 直接调用的 `logic/*topic*` 文件中（本子包聚焦 ingest / mission 等内聚流程）

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

```text
前端 Topic Room
  → POST /api/topic/rooms/:roomId/topics
  → POST /api/topic/topics/:topicId/messages
  → GET  /api/topic/topics/:topicId/stream (SSE)
  → POST /api/topic/turns/:roundId/agent/:messageId/events (ingest)
  → Mission: /api/topic/missions/*
```

前端：`apps/frontend/src/views/topics`。Limen 长连代理：`handler/limen_proxy_handler.go`（`/api/abee/limen/*`）。上级：[`../../../entry.md`](../../../entry.md)
