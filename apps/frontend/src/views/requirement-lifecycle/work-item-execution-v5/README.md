# Views / Requirement Lifecycle / Work Item Execution V5

## 核心职责

V5 工作项执行页与顶栏「本地工具」：独立执行视图、质量审查工作区、Multica 入口、LocalTools 菜单与 Bug/需求共用的 Gateway launch。

## 关键文件与入口

- `WorkItemExecutionPageV5.tsx` — 工作项执行独立页路由入口。
- `WorkItemExecutionViewV5.tsx` — 执行页主布局与权限门禁。
- `LocalToolsHeaderButton.tsx` — 顶栏「本地工具」Popover（需求/Bug 详情共用）。
- `MulticaToolController.tsx` — Multica 平台级联菜单（功能开关控制显隐）。
- `WorkItemExecutionSidebarV5.tsx` — 执行页右侧属性栏。
- `WorkItemExecutionDescriptionPanel.tsx` / `WorkItemExecutionDocumentsPanel.tsx` — 描述与产物面板。
- `RequirementInfoReviewWorkspace.tsx` / `RequirementQualityReviewWorkspace.tsx` — 信息/质量审查工作区。
- `requirementInfoReviewModel.ts` / `workItemRequirementStage.ts` — 审查与阶段纯函数。
- `index.ts` — 模块导出。

## 典型业务调用链

```text
App 路由 board/:id/work-items/:workItemId
  → WorkItemExecutionPageV5 → WorkItemExecutionViewV5
  → LocalToolsHeaderButton → gatewayApi + requirementApi
  → resolveWorkItemExecuteState（requirementLifecycle.ts）
```

上级：[`../README.md`](../README.md)
