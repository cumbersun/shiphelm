# Views / Requirement Lifecycle

## 核心职责

需求生命周期核心模块，覆盖需求从创建、看板、详情、流程节点、产出文档到工作项执行的全流程前端交互。

## 关键文件与入口

- `BoardPageV5.tsx` — 需求看板页面。
- `RequirementDetailV5Layout.tsx` / `RequirementDetailSidebarV5.tsx` — 需求详情 V5 布局与侧边栏。
- `requirementDetailPreview.ts` — 需求抽屉深链解析；只有 URL 中的需求与当前预览一致时才读取任务参数，避免历史需求抽屉继承宿主任务。
- `RequirementDescriptionPanelV5.tsx` / `RequirementDocumentsPanelV5.tsx` — 需求描述与产物文档面板。
- `RequirementBugPanelV5.tsx` — 需求 Bug 面板，详见 [`../project-space/bugs/README.md`](../project-space/bugs/README.md)。
- `TaskManagementPanelV5.tsx` — 任务/工作项管理面板。
- `MindMapView.tsx` / `MindMapViewV5.tsx` — 需求思维导图视图。
- `RequirementScheduleGantt.tsx` / `RequirementSchedulePanel.tsx` — 需求排期甘特图。
- `requirementLifecycle.ts` — 需求生命周期纯函数（执行权限、冻结规则等）。
- `requirementAgentContext.ts` — 需求 Agent 上下文。
- `cursorDeeplink.ts` — 本地工具 Prompt / deeplink 组装。
- `execution-panel/` — 工作项执行面板（V4），详见 [`execution-panel/README.md`](./execution-panel/README.md)。
- `work-item-execution-v5/` — V5 工作项执行与本地工具，详见 [`work-item-execution-v5/README.md`](./work-item-execution-v5/README.md)。

## 跳过可选流程节点

V5 详情的“排期”标题旁显示圆形“是否跳过预发验证”等选项，仅列出当前流程中 `canSkip` 为真的节点。未跳过时默认不选，选中后节点从流程图隐藏，再次点击恢复；右上角更多菜单不再提供跳过/恢复入口。冻结或请求期间禁用选项，保存失败沿用需求缓存快照回滚。选项使用现有节点状态接口（`skipped` / `pending`），不改变后端权限和流转规则。

## 典型业务调用链

```text
项目空间/需求列表
  → BoardPageV5
  → RequirementDetailV5Layout
  → src/api/requirementApi.ts
  → backend 需求生命周期 API
```

工作项执行页内部流转见 `work-item-execution-v5/` README。`execution-panel/` 只保留产物编辑判断和 Skill 推荐等仍被现行页面使用的模块。
