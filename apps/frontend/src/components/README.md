# Components 公共组件

## 核心职责

存放跨页面复用的业务组件与容器组件，不绑定特定页面，可被 `views/**` 与 `ui/**` 共同消费。

## 关键文件与入口

- `ErrorBoundary.tsx` — 全局错误边界，兜底未捕获异常。
- `ScrollbarManager.tsx` — 全局滚动条/样式管理。
- `RichTextEditor.tsx` / `MarkdownPreviewEditor.tsx` — 富文本与 Markdown 编辑器。
- `MediaPreviewLightbox.tsx` — 图片/媒体预览 Lightbox。
- `GatewayProxyPanel.tsx` — Gateway 代理面板，用于本地网关状态展示。
- `GlobalPreviewModal/` — 全局预览弹窗组件。
- `AppShellSkeleton.tsx` — 应用骨架屏。
- `sidebar/` — 侧边栏相关组件。
- `onboarding/` — 新用户引导组件。
- `activity/` — Activity Feed / 时间线相关组件。
- `advanced-entity/` — 高级实体列表、过滤、列配置等通用组件。
- `bug/` — Bug 相关通用展示组件。
- `icons/` — 业务图标集合。

## 约定

- 组件应尽量保持业务无关；强业务逻辑下沉到 `src/views/**`。
- 与 `src/ui` 的区别：`src/ui` 提供 **UI 原语 / 设计系统组件**，`src/components` 提供 **业务通用组件**。
