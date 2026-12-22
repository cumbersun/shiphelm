# Views / Project Space / Resource Calendar

## 核心职责

资源日历模块（`/project-space/resource-calendar`）围绕「排期视图」提供两类页面：

- **视图列表页**：全部视图 / 我创建的 Tab、关键词搜索、新建 / 编辑 / 删除排期视图、进入看板详情。
- **排期看板详情页**：按视图的人员范围 + 日期范围展示排期网格，支持人员筛选、快捷日期区间、显示已完成任务、紧凑 / 宽松密度、需求条展开任务明细、悬停需求卡片、需求预览抽屉与 BUG 抽屉。

数据来源：`src/api/scheduleCalendarApi.ts`（`useScheduleViewsQuery` / `useScheduleViewQuery` / `useScheduleDataQuery` / 视图增删改 mutations）。

## 目录结构

```
resource-calendar/
├── index.tsx                  # 模块出口：仅再导出 ProjectSpaceResourceCalendarPage（路由层 App.tsx 引用）
├── ViewListPage.tsx           # 视图列表页（入口组件，含表格骨架屏）
├── viewListColumns.tsx        # 视图列表表格列定义构建
├── ResourceCalendarBoard.tsx  # 排期看板详情页
├── ScheduleBoardGrid.tsx      # 看板排期网格（表头日期行/人员行/空状态行）
├── ViewFormModal.tsx          # 新建/编辑排期视图表单弹窗 + 删除确认弹窗
├── PeopleGroupSelect.tsx      # 成员/群组多选器（协作者、可见成员、人员范围、看板人员筛选共用）
├── BoardDateRangeFilter.tsx   # 看板日期范围筛选触发器与快捷区间
├── SchedulePersonRow.tsx      # 看板单人员行（含共享 BoardTrackBackdrop 背景层）
├── ScheduleDemandHover.tsx    # 排期条悬停状态图标 / 详情卡片 / 定位浮层
├── BugDrawer.tsx              # 人员未完成 BUG 明细抽屉
├── UnscheduledDemandsModal.tsx # 人员未排期需求明细弹窗
├── types.ts                   # 共享常量与类型
├── utils.ts                   # 纯工具函数（编码、筛选快照、区间裁剪、lane 打包、状态文案等）
├── utils.test.ts              # utils.ts 单元测试（node:test）
├── resourceCalendarListSpacing.test.ts  # 列表页与视图管理排版一致性回归测试（node:test）
└── README.md
```

## 关键文件与依赖关系

| 文件 | 职责 | 主要依赖 |
|---|---|---|
| `index.tsx` | 统一出口，路由层唯一入口 | `ViewListPage.tsx` |
| `ViewListPage.tsx` | 列表页 + 路由分发（`viewId` 存在时渲染看板） | `ResourceCalendarBoard`、`ViewFormModal`、`viewListColumns`、`utils`、`types` |
| `viewListColumns.tsx` | 列表表格列定义构建 | `utils`、`types` |
| `ResourceCalendarBoard.tsx` | 看板网格、筛选、悬停、抽屉 | `ScheduleBoardGrid`、`ScheduleDemandHover`、`BugDrawer`、`PeopleGroupSelect`、`BoardDateRangeFilter`、`utils` |
| `ScheduleBoardGrid.tsx` | 看板网格（表头/人员行/空行） | `SchedulePersonRow`、`utils` |
| `ViewFormModal.tsx` | 表单 / 删除弹窗 | `PeopleGroupSelect`、`types` |
| `PeopleGroupSelect.tsx` | 成员/群组选择 | `utils`（`userToOption` / `groupToOption`）、`@/ui` `InlineLoading` |
| `SchedulePersonRow.tsx` | 人员行 + 需求/任务条 | `utils`（排期定位）、`types` |
| `ScheduleDemandHover.tsx` | 悬停卡片与浮层 | `utils`、`types` |
| `BugDrawer.tsx` | BUG 明细抽屉 | `utils`（BUG 排序/状态）、`@/ui` |
| `UnscheduledDemandsModal.tsx` | 未排期需求明细弹窗 | `@gate/gate-ui` Modal + `@/ui` DataTable、`utils` |
| `utils.ts` | 纯函数工具（无业务状态） | `@/types/bug`（`BUG_STATUS_LABEL`） |

## 加载态约定

- 视图列表表格使用 `DataTable loadingVariant="skeleton"` 骨架屏（见 `docs/design/patterns/feedback-states.md` 的加载规范）。
- 看板详情首屏使用 `SectionLoading`；人员排期空数据加载使用 `SectionLoading`；人员/群组下拉加载使用 `InlineLoading`。
- 不使用 antd `Spin`。

## 典型业务调用链

```text
App 路由 (/project-space/resource-calendar[:viewId])
  → resource-calendar/index.tsx
    → ViewListPage（列表/新建/编辑/删除视图）
    → ResourceCalendarBoard（看板详情）
      → src/api/scheduleCalendarApi.ts（视图 & 排期数据）
      → requirementDetailPreview / RequirementDetailPreviewDrawer（需求预览）
      → src/api/bugs 路由跳转（BUG 详情）
```

## 额外逻辑

- **人员搜索范围**：将当前看板已显示的全部人员补入成员搜索候选，包括通过群组带入、没有排期的成员；与接口候选按用户 ID 去重，仍按搜索词匹配，不将群组成员自动标记为单独选中。
- **未排期统计口径**：资源日历主列表按 `planned_end_at` 区间交叉过滤已排期任务；「未排期 (N)」单独统计时，需求纳入范围为 `created_at` 落在看板日期内，**或**该人员名下存在已排期且已完成、且排期与看板区间交叉的任务；**已终止（`TERMINATED`）与已完成（`DONE`/`COMPLETED`）需求不参与未排期统计**；**AI 审查任务（`work_item_type = review`）不参与未排期列表与计数**；计数仅含 `planned_end_at` 为空的任务，弹窗可同屏展示已完成排期节点作对照。打开未排期弹窗或关闭需求/任务抽屉时会 `refetch` 排期数据，弹窗通过 `userId` 绑定最新 `schedulePeople`。

## 测试

- `utils.test.ts` 覆盖编码、时间格式化、筛选快照、区间裁剪、lane 打包、状态文案等纯函数边界；运行方式同其他 node:test：
  `node --import tsx --test src/views/project-space/resource-calendar/utils.test.ts`
- `resourceCalendarListSpacing.test.ts` 覆盖视图列表页与视图管理页的紧凑管理壳 / 32px 控件 / 表格排版一致性回归（由 `project-space/projectSpaceListSpacing.test.ts` 中资源日历相关断言拆分而来）：
  `node --import tsx --test src/views/project-space/resource-calendar/resourceCalendarListSpacing.test.ts`
- `ResourceCalendarBoard.test.tsx` 使用真实看板与人员选择器、Mock 查询接口，覆盖无排期群组成员搜索与选择、候选去重与取消选择、看板刷新后候选更新：
  `pnpm exec vitest run --config vitest.config.ts src/views/project-space/resource-calendar/ResourceCalendarBoard.test.tsx`
