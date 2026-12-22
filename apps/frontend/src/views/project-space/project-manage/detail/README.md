# Project Detail (`project-manage/detail`)

## 核心职责

项目详情抽屉与整页的唯一实现。主壳负责数据、URL、需求预览和 Tab 编排；左侧内容按 Tab 切换，右侧属性栏独立且固定展示。

## 目录结构

```text
detail/
  ProjectDetailDrawer.tsx          主壳：导航、Drawer/整页、Tab 与需求预览
  ProjectDetailDrawerModel.ts      状态、Tab、全屏参数、成员归一化
  projectDetailPermissions.ts      详情编辑权限判定
  ProjectDetailSidebar.tsx         右侧属性栏组装
  detailFormModel.ts               表单字段、选项和项目数据映射
  useProjectDetailFieldEdit.tsx    右侧字段原地编辑与保存
  components/
    ProjectDetailDrawerHeader.tsx
    ProjectDetailOverviewPanel.tsx
    detailUi.tsx                   DetailSectionTitle 等详情原语
  tabs/
    ProjectActivityTab.tsx         共享动态时间线与项目进展发布
    ProjectContextTab.tsx          概览内的项目上下文
    ProjectRequirementsTab.tsx     关联需求列表、工具栏与关联项目板块编排
    ProjectRelatedProjectsSection.tsx 关联项目查询、列表与新增关联
    ProjectMembersPanel.tsx        对接人、关注人
  sidebar/                         侧栏字段、布局、核心成员和状态图标
  gantt/                           项目排期模型与视图
  hooks/useProjectUserOptions.tsx  成员候选项
```

## Tab 约定

- `overview`：最新进展、描述、文档与项目上下文。
- `gantt` 位于概览之后，打开时加载项目排期，可展开节点和预览需求。
- `activity`：使用共享 `ActivityTimelinePanel` 展示系统事件、评论、回复和 topic；底部可切换“动态/项目进展”，项目进展通过 `/api/activity/topics` 发布。
- `related`：关联需求与关联项目；需求表格字段、分组和列设置沿用需求列表能力，关联项目通过 `/api/projects/:id/related-projects` 查询，并复用项目 PATCH 合约新增关联。
- `members`：对接人与关注人；角色种类与需求成员角色目录一致。
- 各 Tab 共用同一个 `ProjectDetailSidebar`，切换时不得卸载或替换右侧属性栏。

## 项目甘特图

- 基于 `@svar-ui/react-gantt`（免费版，Willow 主题，版本锁定 `2.8.1`）只读渲染：`gantt/projectGanttSvarAdapter.ts` 把排期数据转换为 SVAR 任务，`gantt/components/` 放图表、左列单元格与排期条模板；Willow 变量在 `projectGantt.css` 中映射到项目设计变量，暗色随设计变量切换。深色下线框参考 reui 改为约 9% 前景色的低对比细线；SVAR 时间轴网格由 canvas 绘制、只能解析 `--wx-gantt-border` 里的十六进制色，因此深色单独给出十六进制值。
- 刻度为周（`第N周 M/D - M/D`，ISO 周序号，注册了以周一为起点的 `project-week` 单位）+ 日（`15 三`）两行，一天一格、最小 48px，富余时拉伸铺满；周末日格加斜线底纹。
- 免费版不含 markers / unscheduled：今日线通过 `highlightTime` 给当天日格加类名，用 CSS 绘制竖线与表头「今日」标签；未排期行以时间轴起点为占位，模板只显示「未排期」。
- 需求行整行加深（左列 `:has` 命中，时间轴由需求条模板铺出同色底）；左列状态点与排期条同色，已排期实心、未排期空心；条宽不足时区间文字显示在条形右侧。
- 行高统一 28px（SVAR 所有行同高）；节点行以树形连接线挂在需求下（竖线对齐需求状态点，只画在节点行内），状态点、文字和排期条比需求行更弱、更细。
- 左列默认 280px，可拖动与时间轴之间的分隔条调整宽度（200–560px，且为时间轴保留至少 200px）；宽度经 `gridWidth` 保存在 React 状态中，拖拽过程中不重算日格宽度，避免 SVAR 重建打断拖拽。
- SVAR 任意 prop 变化都会整体重建，`tasks`、`columns`、`scales` 必须保持引用稳定；展开/收起通过 `open-task` 指令同步，不重建数据。抽屉宽度 ≤650px 时拦截 `resize-chart` 防止 SVAR 进入单面板紧凑模式。
- 图表高度随可见行数增长，最高填满详情页签扣除上下内边距后的内容区。超出时在图表内纵向滚动；宽度不足时在同一区域横向滚动。
- “需求/节点”和周日期表头在图表内吸顶，名称列在横向滚动时固定在左侧；表头背景与详情主题一致，覆盖滚动经过的排期条。
- 滚动区域可通过 Tab 聚焦并使用键盘滚动；需求展开、收起及点击打开详情保持原有行为。

## 板块布局规范

- 标题组件统一使用 `DetailSectionTitle` / `SectionHeaderTitle`，高度 `32px`、宽度占满所在行。
- 标题与内容使用 `gap-4`（`16px`）。
- 同级板块使用 `gap-6`（`24px`）。
- 标题自身不设置纵向 margin；不要用 `mt-*` / `mb-*` 修补板块间距。
- 折叠箭头由共享标题组件绘制并垂直居中。

## 额外逻辑

- 编辑权限以 `projectDetailPermissions.ts` 为唯一前端判定源。
- **OWNER PMO + 超级管理员**：属性栏、概览、核心成员、对接人角色增删、项目进展、关联项目等全量编辑。
- **OWNER PDO / TO / QCO**：仅可编辑对接人与关注人的人员，不可新增/删除对接人角色行，不可改属性与其他板块。
- **其余可见用户**：可发普通动态、回复动态，以及在关联项 Tab 新建/关联需求；其余编辑入口只读。

## 清理边界

- 不存在旧路径薄转发，调用方直接引用本目录的 `ProjectDetailDrawer`。
- `legacy/ProjectDetailLegacyInfoSection`、风险管理、旧动态/评论 Tab 已删除。
- 项目动态只允许在项目 Tab 做组合适配，不修改需求/Bug 共用的动态时间线、评论线程与系统事件组件逻辑。
- 新增详情板块时同步本 README；不为 UI 布局或文案写源码正则回归测试。

### REQ-14292 关联列与甘特节点

- 关联需求复用 `QueryViewDataTableHeader` 拖动列宽；宽度与可见列、列顺序统一由 `useLocalListColumns` 保存，按用户/空间/项目隔离，刷新和重新进入恢复。
- 项目排期与 MCP 项目排期片段读取需求自身实例节点，不按模板名称生成固定列表；过滤新建、外审、排期控制节点以及已跳过/软删除节点。实际自定义交付节点保留，排期边界只聚合展示节点的任务日期。通用需求节点排期接口不改变。
