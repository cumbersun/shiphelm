# Views / Codrive Agent

## 核心职责

Codrive AI 助手模块，提供需求页面上的 AI 浮层、会话列表、消息流、Chips 推荐、动作确认与结果展示。

## 关键文件与入口

- `CodriveAgentHost.tsx` — Agent 宿主组件，负责浮层生命周期与路由绑定。
- `AgentOverlay.tsx` — Agent 浮层容器与尺寸/拖拽管理。
- `AgentComposer.tsx` / `AgentComposerWithUserLookup.tsx` — 用户输入编辑器与@提及。
- `AgentMessageList.tsx` / `AgentMessageItem.tsx` — 消息列表与单条消息渲染。
- `AgentChips.tsx` — 推荐 Chips 展示。
- `AgentContextBar.tsx` — 当前页面上下文栏。
- `AgentQueuePanel.tsx` — 任务队列面板。
- `MissionPanel.tsx` / `MissionBriefModal.tsx` — Mission 任务与简报弹窗。
- `ConfirmBlock.tsx` / `ActionResultBlock.tsx` — 用户确认块与动作结果块。
- `context/` — 页面上下文采集（`collectPageContext.ts`、需求访问记录等）。
- `store/` — Agent 局部状态。
- `runtime/` — Agent 运行时逻辑。
- `sse/` — Server-Sent Events 实时消息。
- `hooks/` — Agent 专用 Hooks。

## 典型业务调用链

```text
CodriveAgentHost
  → LimenAgentOverlay / LimenThreadStreamProvider
  → Backend /api/abee/limen/*
  → Limen
```

ISH 工具名使用 `mcp_codrive_*` 后，写结果缓存失效仍与原 `codrive.*`、Limen `mcp__<server>__*` 名称共用归一化入口。确认占位与错误不视为写成功；保留原工具调用 ID、参数与回执判断，避免短名切换后列表不自动刷新。
