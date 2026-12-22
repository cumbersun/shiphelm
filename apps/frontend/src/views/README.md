# Views 导航

## 核心职责

页面视图目录，按产品业务模块分子目录。每个子目录对应独立页面/功能域，含页面组件、业务模型与测试。

## 关键文件与入口

- `Layout.tsx` — 应用整体布局（侧边栏 + 主内容区）。
- `navigation.tsx` — 侧边栏导航结构与菜单配置。
- `LoginPage.tsx` — 登录页。
- `Board.tsx` / `BoardV5.tsx` — 需求看板路由包装（实现见 `requirement-lifecycle/`）。
- `requirement-create/` — 创建需求，详见 [`requirement-create/README.md`](./requirement-create/README.md)。
- `requirement-lifecycle/` — 需求生命周期，详见 [`requirement-lifecycle/README.md`](./requirement-lifecycle/README.md)。
- `project-space/` — 项目空间，详见 [`project-space/README.md`](./project-space/README.md)。
- `codrive-agent/` — Codrive AI 助手浮层，详见 [`codrive-agent/README.md`](./codrive-agent/README.md)。
- `topics/` — 仍被指标、产物预览复用的 Markdown 渲染，详见 [`topics/README.md`](./topics/README.md)。
- `workbench/` — 个人工作台，详见 [`workbench/README.md`](./workbench/README.md)。
- `admin/` — 管理后台，详见 [`admin/README.md`](./admin/README.md)。
- `metrics/` — 指标看板，详见 [`metrics/README.md`](./metrics/README.md)。
- `activity-preview/` — Activity 预览（DEV），详见 [`activity-preview/README.md`](./activity-preview/README.md)。
- `dashboard/` — 数据看板首页，详见 [`dashboard/README.md`](./dashboard/README.md)。
- `agent-mcp/` — Agent MCP 凭证页，详见 [`agent-mcp/README.md`](./agent-mcp/README.md)。

## 典型业务调用链

```text
App.tsx 路由
  → views/*Page 或 Layout 子路由
  → src/api/*.ts
  → backend Outer API
```

上级：[`../../entry.md`](../../entry.md)
