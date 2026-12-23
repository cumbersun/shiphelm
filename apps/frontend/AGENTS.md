# Frontend AGENTS.md

遵循根 [AGENTS.md](../../AGENTS.md) 与 [.codex/rules/code-rule.md](../../.codex/rules/code-rule.md)。目录索引与页面导航见 [entry.md](entry.md)。

## 硬不变量

1. **品牌与公开边界**：产品名称统一为 **ShipHelm**（禁止沿用旧品牌 `Gate Codrive`）；禁止新增任何 `@gate/*` 依赖导入、私有 npm 源配置、企业 CDN 地址或内部夹具/知识库文件。
2. **UI 收口与替换规范**：基础组件与 `@gate/*` 兼容替换统一收口在 `src/ui/`（基于 Tailwind CSS + Radix/shadcn + 保留的 Ant Design），维持浅/深主题、键盘导航、焦点管理与弹窗层级一致；空状态统一复用 `src/ui/EmptyState.tsx`。
   - `src/ui/compat/` 中纯 props 映射、格式转换等无渲染逻辑可按纯函数测试；页面/组件渲染、模拟 DOM 或源码断言仍遵守下述禁止规则。`EmptyState.tsx` 在 Stage 2 移除 `@gate/gate-ui` 前仍是过渡适配层。
3. **API 与认证**：所有后端请求经 `src/api/` 走自托管相对路径，不硬编码环境域名；登录流对接后端 GitHub OAuth / 可选本地登录会话，禁止回落企业 SSO。
4. **测试分层原则**：
   - 前端不强制 TDD；**UI 组件、页面及交互 Hook 禁止新增渲染、模拟 DOM 或源码断言类单元测试**，仅对纯工具函数（解析/格式化/计算/数据转换）编写单元测试；
   - 存量有效测试保留，不批量删除；可见交互、布局、弹窗、登录流变更须通过真实浏览器验证，不以 JSDOM 冒充真实布局验收。

## 验证路由（按改动类型选择，在 `apps/frontend` 执行）

| 改动类型 | 验证命令 |
| --- | --- |
| 类型检查（小改快速反馈） | `pnpm exec tsc --noEmit` |
| 打包兜底（提交前必跑，含资源/依赖变更） | `pnpm build` |
| `src/ui` 与 Vitest 覆盖模块 | `pnpm test:ui`（可传具体文件路径） |
| Activity 测试 | `pnpm test:activity` |
| `node:test` 业务逻辑（API/SSE/reducer/workbench） | `pnpm test:node <路径>` |
| 任务管理独立用例 | `pnpm test:task-management` |
| Lint | `pnpm lint` |
