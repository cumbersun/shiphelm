# Store

## 核心职责

基于 Zustand 的全局状态管理，按业务域拆分 Store，供跨组件/跨页面共享状态。

## 关键文件与入口

- `useCurrentUserStore.ts` — 当前登录用户、权限、空间上下文。
- `useAppStore.ts` — 应用级通用状态。
- `useAicpStore.ts` — AICP 平台级状态。
- `useTopicStore.ts` — 旧 Topic 会话状态。产物预览抽屉删除后已无页面引用。
- `useOnboardingStore.ts` — 新用户引导状态。
- `useAdminManagementStore.ts` — 后台管理状态。
- `selectedProjectSpaceId.ts` — 当前选中项目空间 ID。
- `sidebarCollapsePref.ts` / `sidebarGroupCollapsePref.ts` — 侧边栏折叠偏好。

## 约定

- 每个 Store 文件以 `useXxxStore.ts` 命名，默认导出 `useXxxStore` Hook。
- 局部/页面状态优先使用 React 内置状态；跨页面共享状态才放入 Zustand。
