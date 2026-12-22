# Hooks

## 核心职责

存放业务无关或跨页面复用的自定义 React Hooks。

## 关键文件与入口

- `useResizable.ts` — 可拖拽调整尺寸 Hook，用于面板/侧边栏宽度调整。
- `useRequirementArtifactContent.ts` — 需求产物内容读取与处理 Hook。
- `useGatewayProxyModel.ts` — Gateway 代理状态模型 Hook。

## 约定

- 单个 Hook 聚焦单一职责，文件名与 Hook 名一致。
- 与 `src/store` 的关系：Hooks 可以消费 Zustand Store，但 Store 本身不放在这里。
