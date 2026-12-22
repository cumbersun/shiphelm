## Skill 项目配置

### 包映射
| 域 | 包 |
|---|---|
| frontend | apps/frontend |

### 技术栈
| 项 | 值 |
|---|---|
| 框架 | React 18 + Vite |
| 状态管理 | Zustand + TanStack Query |
| 样式 | Tailwind CSS + Ant Design 6 |
| 测试 | MSW Mock；无测试脚本 |
| 包管理器 | pnpm |

### CSS 约束
| 约束 | 值 |
|------|---|
| 前缀 | N/A |
| RTL | N/A |

### 对外品牌（真源）

用户可见产品全名：**Gate Codrive**（与 `index.html` `<title>`、登录页主标题、侧栏 `Layout` 一致）。npm 包名、`gateai-aicp`、deeplink 等技术标识不改为营销全称。

### 文档路径
| 用途 | 路径 |
|------|-----|
| 产品地图索引（决策层） | .ray/docs/product/PRODUCT-MAP.md |
| 模块索引（叙事层） | .ray/docs/product/modules/{name}/index.md |
| 组件文件（规约层） | .ray/docs/product/modules/{name}/{ComponentName}.md |
| 追溯 | .ray/docs/traces/ |
| 类型合约 | .ray/docs/contracts/ |

### UI 规范（真源）

前端视觉与组件规范一律以 `docs/design/README.md` 为真源（多工具共用，Codex 从根 `AGENTS.md` 同样指向这里）。不要把规范正文复制到本文件。

- 空状态：统一用 `EmptyState`（`src/ui/EmptyState.tsx`），默认文案「暂无数据」；细则见 `docs/design/patterns/feedback-states.md` 的「空状态」。
