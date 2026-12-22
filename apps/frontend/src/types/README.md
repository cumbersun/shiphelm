# Types

## 核心职责

全局 TypeScript 类型定义，补充并约束 `api`/`views`/`components` 等模块使用的业务类型。

## 关键文件与入口

- `api.ts` — 通用 API 类型（分页、响应结构等）。
- `requirementWorkflow.ts` — 需求工作流、阶段、节点类型。
- `requirementList.ts` — 需求列表与筛选类型。
- `requirementRichText.ts` — 需求富文本/产物类型。
- `requirementArtifact.ts` — 需求产物相关类型。
- `bug.ts` — Bug 类型。
- `adminManagement.ts` — 后台管理类型。
- `mcp.ts` — MCP Server/Skill 类型。
- `desktop.d.ts` — 桌面端类型声明。

## 约定

- 类型文件按业务域命名，与 `src/api` 的文件一一对应。
- 组件级 Props 类型可 inline 或就近放在组件文件内，不必全部放到这里。
