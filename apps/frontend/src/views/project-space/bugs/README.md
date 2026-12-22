# Views / Project Space / Bugs

## 核心职责

BUG 管理模块（`/project-space/bugs`），覆盖 BUG 列表、抽屉/全屏详情，以及被需求详情 BUG 面板、资源日历等模块复用的创建/预览组件。

数据来源：`src/api/bugApi.ts`（详情、列表、PATCH、状态流转、提醒等）。

## 关键文件与入口

- `ProjectSpaceBugsPage.tsx` — BUG 列表页（含抽屉预览路由 `/bugs/:id`）。
- `ProjectSpaceBugDetailPage.tsx` — BUG 详情页（全屏 `/bugs/:id/detail`；也被抽屉嵌入）。
- `BugDetailPreviewDrawer.tsx` — 右侧抽屉预览详情（列表 / 需求 BUG 面板共用）。
- `BugsWorkspace.tsx` — 列表表格与工作区逻辑。
- `BugCreateModal.tsx` — 新建 BUG 弹窗（列表与 `RequirementBugPanelV5` 共用）。
- `BugInlineRichTextField.tsx` — 「预览 → 点击进富文本 → 点外部收齐内容」通用字段；描述区直接保存，复盘区通过 `onDraftChange` 同步草稿。`save()` 等待图片上传后返回最终 HTML。
- `retrospective/` — 线上问题复盘区块（REQ-4550、REQ-10092）：`retrospectiveModel.ts` 定义字段清单、生产阶段/P0P1/漏测显隐规则；`BugRetrospectiveSection.tsx` 挂在详情「文档」下方，管理草稿和统一提交；`RetrospectiveFieldRows.tsx` / `RetrospectiveReviewersRow.tsx` 负责字段与 CR 人编辑；`retrospectiveDraft.ts` 生成提交差异并校验字数。数据存 `bugs.retrospective` JSONB（可空），缺陷根因复用 `note`，解决结果复用 `resolution.reason`。
- `bugDetailPreview.ts` — 详情深链、全屏 query 参数工具。
- `bugExecutionPrompt.ts` — Bug 修复执行提示词组装，供详情「本地工具」使用。
- `bugCreateDraft.ts` — 新建表单草稿持久化。

## 路由（`App.tsx`）

| 路径 | 组件 |
|------|------|
| `/project-space/bugs` | `ProjectSpaceBugsPage` |
| `/project-space/bugs/:id` | `ProjectSpaceBugsPage`（抽屉预览） |
| `/project-space/bugs/:id/detail` | `ProjectSpaceBugDetailPage` |

## 跨模块复用

- `requirement-lifecycle/RequirementBugPanelV5.tsx` → `BugCreateModal`、`BugDetailPreviewDrawer`、`buildBugDetailFullPagePath`
- `requirement-lifecycle/work-item-execution-v5/LocalToolsHeaderButton.tsx` → Bug 详情顶栏「本地工具」
- `resource-calendar/BugDrawer.tsx` → 排期看板未完成 BUG 跳转

## 复盘提交

- 字段选择、输入和失焦均只更新本页草稿；点击「提交复盘」后，将根因、解决结果及复盘变更合并为一次 `PATCH /api/bugs/:id`。后端沿用现有通知链路，将本次变更合为一条 Lark 通知。
- 提交和折叠前收齐正在编辑的富文本，等待图片上传完成；文本超过 2000 字或上传失败时保留输入。提交失败不清空草稿，提交期间禁止重复提交；无改动或恢复原值不发送请求。
- 页面刷新得到的新数据与本地已编辑字段合并，只提交本次修改，避免覆盖未编辑字段；离开存在草稿的页面沿用未保存确认。
- `BugRetrospectiveBatchSubmit.test.tsx` 覆盖统一请求、上传等待与重试、失败保留、重复提交、字数、折叠与离开保护；`retrospectiveDraft.test.ts` 覆盖 PATCH 差异与清空语义。

## 典型业务调用链

```text
App 路由 (/project-space/bugs[:id[/detail]])
  → ProjectSpaceBugsPage / ProjectSpaceBugDetailPage
  → src/api/bugApi.ts
  → fetchWorkItem / requirementApi（执行工作项、任务创建）
  → gatewayApi（本地工具 launch）
```

