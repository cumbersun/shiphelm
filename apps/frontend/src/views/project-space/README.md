# Views / Project Space

## 核心职责

项目空间模块，提供项目、需求、视图、资源日历等围绕项目空间的综合管理界面。

## 关键文件与入口

- `ProjectSpaceLayout.tsx` — 项目空间布局与嵌套路由出口。
- `project-manage/` — 项目列表、新建项目与项目详情的唯一实现目录，详见 [`project-manage/README.md`](./project-manage/README.md)。
- `RequirementManagementPageV5.tsx` — 需求管理页。
- `ProjectSpaceManagementPage.tsx` — 项目空间管理页。
- `ProjectSpaceKnowledgeBasesPage.tsx` — 项目知识库页。
- `ProjectSpaceSkillsPage.tsx` — 项目空间 Skill 页。
- `ProjectSpaceTemplatesPage.tsx` — 项目空间模板页。
- `ProjectSpaceSprintsPage.tsx` — 迭代/Sprint 页。
- `ViewManagementPage.tsx` / `QueryViewDetailPage.tsx` — 视图管理与查询视图详情。
- `ProjectSpaceProjectDetailPage.tsx` — 项目详情整页路由外壳，直接引用 `project-manage/detail/ProjectDetailDrawer.tsx`。
- `ProjectSpaceContext.tsx` — 项目上下文展示能力；详情四个 Tab 仅切换左侧内容，右侧属性栏固定展示。
- `QueryViewQuickFilters.tsx` — 视图快速筛选。
- `detail-sidebar/` — 详情侧栏原语（`index.tsx`、`icons.tsx`）。
- `bugs/` — BUG 管理，详见 [`bugs/README.md`](./bugs/README.md)。
- `resource-calendar/` — 资源日历，详见 [`resource-calendar/README.md`](./resource-calendar/README.md)。
- `space-skill/` — 空间 Skill 管理 Tab，详见 [`space-skill/README.md`](./space-skill/README.md)。

## 典型业务调用链

```text
ProjectSpaceLayout
  → 本层 *Page 组件
  → src/api/projectMaterialsApi.ts / requirementApi.ts / queryApi.ts
  → backend Outer API
```

子模块（project-manage、bugs、resource-calendar、space-skill）内部调用链见各子 README。

## 视图管理

分组组头遇到仅返回原值的 identity 字典时，继续使用字段选项的显示名称，避免需求完成/终止状态显示英文编码。

列表使用 `components/advanced-entity/ViewManagementTable.tsx` 与 `viewManagementTree.ts` 展示两级目录及收藏继承；`useViewManagementData.ts` 管理目录与列表缓存。详情的工具栏、分享、颜色、列菜单和固定清单分别位于 `QueryViewToolbarActions.tsx`、`QueryViewSharePopover.tsx`、`QueryViewAppearancePopover.tsx`、`QueryViewColumnMenu.tsx` 与 `QueryViewFixedItemsDialog.tsx`。

视图查询引擎字段能力、筛选与分组口径见后端 [queryengine/README.md](../../../../backend/internal/queryengine/README.md) 及 [queryengine/AGENTS.md](../../../../backend/internal/queryengine/AGENTS.md)。`entityViewManagementPage.test.ts` 的旧布局源码断言已由 `viewManagement.interaction.test.tsx` 的实际组件交互测试及 `viewManagementTree.test.ts` 替代。

### 视图跨空间数据源

新建数据源使用可搜索的“空间 → 工作项类型”级联多选，支持多个空间的同类型工作项，`management.sourceSpaceIds` 独立保存；表单不再显示所属空间、可见空间，权限继承一级文件夹。切换数据源重置初始筛选配置并在源空间加载选项。详情搜索、游标、分组、固定清单和 BUG/任务详情上下文使用数据源；编辑可切换同类型来源并校验原有配置；另存为保留完整来源。旧视图缺失该字段时由 `getViewSourceSpaces` 保留原多空间范围。复制保留来源与权限，不继承收藏。

### 原型整体复核

管理表遵循八列表头并使用独立收藏列，移除多余筛选和置顶入口；管理员目录关联入口位于表头菜单。新建默认无数据源，未选时禁止提交及范围配置，选中源后自动加入并锁定可见空间；所属空间不随可见空间变化。信息弹窗移除描述和范围，保留创建者标识、成员/团队选择和列表编辑数据范围。`viewMemberModel` 转换成员/团队标识并生成读写权限，适配器与详情草稿均保留团队类型。完整差异与验证见 `docs/verification/view-management-prototype-review-2026-10-21.md`。

### 视图详情原型复核

详情标题包含类型说明、收藏和行内描述，查找默认收起，表头末尾 `+` 管理显示列；列操作支持排序/冻结标识、恢复默认及固定名称列保护。快捷筛选始终显示“全部”，新建名称选填，默认取筛选值（16 字），无有效条件时禁止保存；页签直接显示删除入口。另存为使用 `QueryViewSaveAsDialog`，只填写名称并继承当前草稿配置和原权限。

底部统一显示总数及来源/可见空间；分组总数汇总顶层分组计数。需求终止开关由 `management.showTerminated` 保存，旧视图缺失时保持原范围。固定清单使用源空间和 Query Schema 字段查找，移出只改清单；查询失败显示重试，避免误报空数据。手动保存/重置保留；分组上限在 2026-10-22 更新为三级。验证记录：`docs/verification/view-detail-prototype-review-2026-10-21.md`。

### 最新原型（2026-10-22）

视图行最后一列直接删除；目录菜单统一“新建”，一级行创建子目录、二级行创建同级目录。管理员在 `ViewFolderDialog` 切换一级/二级，保留已填名称，一级仍选择真实业务线；PMO 无层级切换。表头仅在没有一级目录时保留首次关联业务线的入口。副本仍只支持二级目录，权限和收藏规则保持不变。

分组上限更新为三级，`MAX_ENTITY_GROUP_LEVELS` 与查询配置规范化同源。视图专用 Schema 加载 `viewGrouping=true`，`ViewFieldPicker` 按需求/关联任务/BUG/项目分层，生产实体原字段清单保持不变，关联字段不混入筛选或显示列。`viewGroupFieldModel` 统一作用域名称，组头展示字段名和组合值标签。`useQueryViewTitle` 负责详情和重命名后浏览器标题，离开恢复“视图管理”。

详情传 `groupMode=combination`，分组叶子传 `groupPath`。人员字段由后端按人展开，多人工作项进入每位成员的组，人员为空时归入「未设置」。首层为人员字段时，页脚取相同筛选范围下搜索接口的去重总数。任务范围是需求下 `work_items` 的任务及经办人，不把没有需求关联的独立任务混入；BUG、项目字段复用其 Query Schema。三级字段仍用原 `groupBy` 数组保存。

### 字段面板简化（2026-10-23）

外层选定数据源后，筛选/排序/分组均由 `ViewFieldPicker` 直接展示该类型字段，移除内部类型/聚合分类页签及原生字段的类型后缀；搜索、类型图标、重复字段禁用和选择后收起保持。`view_*__` 关联分组字段不再提供为新选项，旧配置仍保留显示与查询兼容。前后端 Schema 与已有 groupBy 数据不改写。
