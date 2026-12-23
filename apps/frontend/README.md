# Frontend

React + TypeScript 前端应用。

## 工程导航

- 完整前端导航地图：[entry.md](./entry.md)
- 模块规则与 UI 规范：[AGENTS.md](./AGENTS.md)、[src/ui/README.md](./src/ui/README.md)

## 目录结构

```
frontend/
├── public/             # 公共资源
└── src/
    ├── api/            # API 接口封装
    ├── components/     # 公共组件
    ├── ui/             # UI 原语（Tag、浮层 Compound、DataTable 等）
    ├── views/          # 页面视图
    ├── router/         # 路由工具/配置
    ├── stores/         # 状态管理（兼容目录）
    ├── store/          # Zustand 全局状态
    ├── hooks/          # 自定义 Hooks
    ├── utils/          # 工具函数
    ├── types/          # TypeScript 类型
    └── styles/         # 全局样式
```

## 主入口文件

- `index.html` - HTML 入口
- `src/main.tsx` - React 渲染入口
- `src/App.tsx` - 应用根组件与路由
- `src/views/navigation.tsx` - 侧边栏导航结构
- `package.json` - 依赖配置
- `vite.config.ts` - 构建配置
- `tsconfig.json` - TypeScript 配置

浮层 Compound（`Dialog` / `ActionSheet` / `Popup` / `PopupMenu`）与 `Tag` 等 UI 原语约定见：

- [AGENTS.md](./AGENTS.md)
- [src/ui/README.md](./src/ui/README.md)
