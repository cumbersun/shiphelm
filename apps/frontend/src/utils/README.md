# Utils

## 核心职责

存放业务无关的通用工具函数，供 `api`/`components`/`views` 等模块复用。

## 关键文件与入口

- `request.ts` — 请求工具封装（注意：Axios 实例通常也放在 `src/api/request.ts`）。
- `errorToast.ts` — 统一错误提示。
- `formScroll.ts` — 表单滚动定位。
- `authRedirect.ts` — 登录/鉴权重定向。
- `clipboard.ts` — 剪贴板工具。
- `globalErrorListeners.ts` — 全局错误监听。
- `lazyWithPreload.ts` — 路由懒加载与预加载。
- `messageErrorDedupe.ts` — 消息错误去重。
- `artifactMarkdown.ts` — 产物 Markdown 处理。
- `roleCatalogOptions.ts` — 角色目录选项。
- `spaceOwnerAccess.ts` — 空间所有者权限判断。

## 约定

- 工具函数应保持纯函数或轻副作用。
- 涉及 React 逻辑的封装优先放入 `src/hooks` 或 `src/store`。
