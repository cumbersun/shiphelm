# Frontend AGENTS.md

遵循根 [AGENTS.md](../../AGENTS.md) 与 [.codex/rules/code-rule.md](../../.codex/rules/code-rule.md)。目录索引与页面导航见 [entry.md](entry.md)。

## 硬不变量

1. **品牌与公开边界**：产品名称统一为 **ShipHelm**（禁止沿用旧品牌 `Gate Codrive`）；禁止新增任何 `@gate/*` 依赖导入、私有 npm 源配置、企业 CDN 地址或内部夹具/知识库文件。
2. **UI 收口规范**：基础与通用业务 UI 组件统一收口在 `src/ui/`（基于 Tailwind CSS + Radix/shadcn + Ant Design），维持浅/深主题、键盘导航、焦点管理与弹窗层级一致；空状态统一复用 `src/ui/EmptyState.tsx`。
   - 纯 props 映射、格式转换等无渲染逻辑可按纯函数测试；页面/组件渲染、模拟 DOM 或源码断言仍遵守下述禁止规则。
3. **API 与认证**：所有后端请求经 `src/api/` 走自托管相对路径，不硬编码环境域名；登录流对接后端 GitHub OAuth / 可选本地登录会话，禁止回落企业 SSO。
4. **测试分层原则**：
   - 前端不强制 TDD；**UI 组件、页面及交互 Hook 禁止新增渲染、模拟 DOM 或源码断言类单元测试**，仅对纯工具函数（解析/格式化/计算/数据转换）编写单元测试；
   - 存量有效测试保留，不批量删除；可见交互、布局、弹窗、登录流变更须通过真实浏览器验证，不以 JSDOM 冒充真实布局验收。

## 验证路由（按改动类型选择，在 `apps/frontend` 执行）

> **当前公开构建与静态检查边界**：
> - 本目录尚未引入 ESLint 依赖与配置文件，`package.json` 已移除原失效的 `eslint` 版 `lint` 脚本；当前静态检查统一由 `pnpm typecheck`（`tsc --noEmit`）承担。
> - `TD-02` 已在 Stage 2（`S2-4d`）关闭：所有 `@gate/*` 私有依赖与私源配置已移除，根 `pnpm-workspace.yaml` 已收敛为 `apps/frontend` + `apps/mcp-server` 并提交公开 `pnpm-lock.yaml`。在干净公开环境中可通过 `pnpm install --frozen-lockfile` 与 `NODE_OPTIONS="--max-old-space-size=4096" pnpm --filter frontend build` 完成构建（`tsc` 堆内存建议 ≥ 4 GB）。

| 改动类型 | 验证命令 | 说明 / 当前状态 |
| --- | --- | --- |
| 类型与静态检查（小改快速反馈） | `pnpm typecheck`（等价于 `pnpm exec tsc --noEmit`） | 当前静态检查入口（未引入 ESLint 配置前由 TypeScript 类型检查承担） |
| `src/ui` 与主 Vitest 套件 | `pnpm test:ui`（可传具体文件路径） | 对应 `vitest.config.ts` |
| Activity 专项测试 | `pnpm test:activity` | 对应 `vitest.activity.config.ts` |
| 任务管理专项测试 | `pnpm test:task-management` | 对应 `vitest.task-management.config.ts` |
| 其他领域专项 Vitest 套件 | `pnpm exec vitest run --config vitest.<domain>.config.ts` | 其余领域专项配置均按 `vitest.<domain>.config.ts` 命名，按需 `ls vitest.*.config.ts` 定位后传入 |
| `node:test` 业务逻辑（API/SSE/reducer/workbench） | `pnpm test:node <路径>` | 经 `scripts/run-node-tests.mjs` 运行 |
| 打包兜底（含资源/依赖变更） | `NODE_OPTIONS="--max-old-space-size=4096" pnpm build` | 提交前公开构建必跑门禁（执行 `tsc && vite build`，产出 `dist/`；已接入 `.github/workflows/pr-checks.yml`） |
