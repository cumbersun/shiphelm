# API 层

## 核心职责

统一封装与后端 `Outer API` 的交互，按业务域拆分文件，同时提供 TanStack Query Hooks、Axios 实例配置与类型化接口请求。

## 关键文件与入口

- `request.ts` — Axios 实例创建、请求/响应拦截、错误处理与鉴权注入。
- `spaceApi.ts` — 空间相关接口（空间列表、成员、业务线等）。
- `requirementApi.ts` — 需求生命周期接口（创建、更新、状态、节点、产出等）。
- `projectMaterialsApi.ts` — 项目、项目空间、视图管理、资源日历等接口。
- `workbenchApi.ts` — 工作台与个人任务接口。
- `bugApi.ts` — Bug 相关接口。
- `agentApi.ts` — AI Agent 相关接口；Abee 对话经后端 Limen 接口。
- `skillManagementApi.ts` — 技能管理接口。
- `topicApi.ts` — Topic Room 与会话接口。
- `user.ts` — 用户、登录、权限相关接口。
- `bridgeClient.ts` / `devBridgeClient.ts` — 已下线 Topic 的兼容客户端，连接始终不可用；待后续移除旧页面时一并清理。
- `desktopReleaseApi.ts` — 桌面端发布相关接口。

## 典型业务调用链

```text
页面/组件
  → api/*.ts (queryKey + axios 请求)
  → request.ts (Axios 拦截/鉴权)
  → backend Outer API
  → 返回类型化结果
```

## 约定

- 每个 API 文件对应一个业务域，导出 `useXxxQuery` / `useXxxMutation` 等 TanStack Query Hooks。
- API 类型定义放在 `src/types` 或在 `src/api` 内联（如 `codriveAgentTypes.ts`）。
- 测试文件与实现文件同名，后缀 `.test.ts`。
