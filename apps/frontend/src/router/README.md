# Router

## 核心职责

前端路由相关配置与工具。当前项目主路由直接声明在 `src/App.tsx` 与 `src/views/navigation.tsx` 中；本目录用于存放路由相关的辅助类型、工具与扩展。

## 关键文件与入口

- `README.md` — 路由模块说明。
- 路由入口：`src/App.tsx` 使用 `react-router-dom` 的 `BrowserRouter` 与 `Routes` 注册页面级路由。
- 导航结构：`src/views/navigation.tsx` 定义侧边栏菜单、占位路由与权限映射。

## 典型业务调用链

```textnsrc/views/navigation.tsx (SidebarNavItem[])  → AicpLayout (src/views/Layout.tsx)  → App.tsx (BrowserRouter + Routes + lazy)  → 对应 views/**/Page.tsx
```

## 约定

- 页面级路由在 `App.tsx` 集中声明，使用 `lazy`/`lazyWithPreload` 做代码分割。
- 侧边栏导航配置与路由元信息集中在 `src/views/navigation.tsx`。
