# ShipHelm Frontend 导航

> 本目录是 ShipHelm Web 前端工程，基于 Vite + React 18 + TypeScript + Ant Design 6 + Tailwind CSS 构建。

Agent 检索入口：本文件 → [`src/views/README.md`](./src/views/README.md) → 各业务模块 README → 源码。

---

## 1. 工程入口

| 入口 | 文件 | 说明 |
|---|---|---|
| 构建入口 | [`index.html`](./index.html) | Vite HTML 模板 |
| 应用根组件 | [`src/App.tsx`](./src/App.tsx) | `BrowserRouter`、路由、`ConfigProvider`、全局 Suspense/ErrorBoundary |
| 主入口 | [`src/main.tsx`](./src/main.tsx) | React 渲染入口 |
| 路由导航 | [`src/views/navigation.tsx`](./src/views/navigation.tsx) | 侧边栏导航结构与占位路由配置 |

## 2. 业务模块速览

| 模块 | README |
|---|---|
| 页面视图（总索引） | [`src/views/README.md`](./src/views/README.md) |
| 需求创建 | [`src/views/requirement-create/README.md`](./src/views/requirement-create/README.md) |
| 需求生命周期 | [`src/views/requirement-lifecycle/README.md`](./src/views/requirement-lifecycle/README.md) |
| 项目空间 | [`src/views/project-space/README.md`](./src/views/project-space/README.md) |
| Codrive Agent | [`src/views/codrive-agent/README.md`](./src/views/codrive-agent/README.md) |
| 主题会话 | [`src/views/topics/README.md`](./src/views/topics/README.md) |
| 工作台 | [`src/views/workbench/README.md`](./src/views/workbench/README.md) |
| 管理后台 | [`src/views/admin/README.md`](./src/views/admin/README.md) |
| 管理指标 | [`src/views/metrics/README.md`](./src/views/metrics/README.md) |
| Activity 预览 | [`src/views/activity-preview/README.md`](./src/views/activity-preview/README.md) |
| Agent MCP 凭证 | [`src/views/agent-mcp/README.md`](./src/views/agent-mcp/README.md) |

## 3. 通用基础设施

| 模块 | README |
|---|---|
| 源码根 | [`src/README.md`](./src/README.md) |
| API 层 | [`src/api/README.md`](./src/api/README.md) |
| UI 原语 | [`src/ui/README.md`](./src/ui/README.md) |
| 状态管理 | [`src/store/README.md`](./src/store/README.md) |
| 路由 | [`src/router/README.md`](./src/router/README.md) |
| 类型 | [`src/types/README.md`](./src/types/README.md) |
| 工具函数 | [`src/utils/README.md`](./src/utils/README.md) |
| 自定义 Hooks | [`src/hooks/README.md`](./src/hooks/README.md) |
| 公共组件 | [`src/components/README.md`](./src/components/README.md) |

## 4. 快速命令

```bash
pnpm install
pnpm dev
pnpm exec tsc --noEmit
pnpm lint
pnpm test:ui
pnpm test:activity
pnpm test:node <路径>
pnpm test:task-management
```

`pnpm build` 当前会先运行 `scripts/sync-product-knowledge.mjs`；该钩子依赖的内部知识库内容在 Stage 2 移除前，不能作为干净公开环境的构建验收命令。

---

> UI 组件规范以 [src/ui/README.md](./src/ui/README.md) 及模块级 [AGENTS.md](./AGENTS.md) 为准。
