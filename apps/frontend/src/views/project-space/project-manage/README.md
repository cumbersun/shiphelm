# Project Manage

## 核心职责

项目空间中的项目管理子模块，统一承载项目列表、新建项目和项目详情。新实现的唯一归属目录是 `project-manage/`，调用方直接引用实际子目录，不再通过 `project-space` 根目录或本目录顶层转发文件兼容旧路径。

## 目录结构

```text
project-manage/
  table/                  项目列表、分组、列配置与分页
  create/                 新建项目抽屉、标签与创建映射
  detail/                 项目详情抽屉/整页、四个 Tab 与固定右侧属性栏
  projectRoleCatalog.ts   新建与详情共用的核心成员固定角色
```

## 实现入口

- 列表：`table/ProjectSpaceProjectsPage.tsx`
- 新建：`create/ProjectCreateDrawer.tsx`
- 详情：`detail/ProjectDetailDrawer.tsx`
- 路由：`App.tsx` 直接懒加载列表入口；详情整页、查询视图和工作台直接引用详情入口。
- 模型：列表模型放在 `table/`，详情模型放在 `detail/`；测试与实现同目录。

## 依赖边界

```text
table/ProjectSpaceProjectsPage
  → create/ProjectCreateDrawer
  → detail/ProjectDetailDrawer
  → advanced-entity、src/ui
  → ../../legacyEntityQueryAdapter（现有项目列表查询适配）

create/ProjectCreateDrawer
detail/sidebar/ProjectCoreMemberEditor
  → ../projectRoleCatalog（项目管理内部共享角色目录）
```

- `project-space` 根目录不再保留 `ProjectDetailDrawer*`、`ProjectBusinessLineSelect` 或角色目录副本。
- 不保留仅 re-export 的 `ProjectSpaceProjectsPage`、`ProjectCreateDrawer`、`ProjectSpaceProjectsPageModel` 门面文件。
- 已删除的旧详情信息卡、风险面板、旧动态/评论面板和一次性拆分脚本不得重新作为兼容代码接回。

## UI 与交互约束

- 新建项目复用新建需求的抽屉、输入框、富文本和侧栏字段交互；创建接口使用 `projectLevel`、小写 `projectType` 枚举和字符串 `ownerUserId`，标签随创建请求提交。
- 项目详情四个 Tab 只切换左侧内容，右侧属性栏始终保持；“动态”Tab 组合复用共享 `ActivityTimelinePanel`，普通动态写 comment，项目进展写 topic，不改需求/Bug 动态组件逻辑。
- 项目字段以详情改版契约为准：`healthStatus`、`projectLevel`、`progressDescription`、`relatedProjectIds/relatedProjects`、`requirementCount`、`tags`；旧 `priority` 不再作为项目等级。
- 核心成员角色请求值为 `PMO/PDO/TO/QCO`，新建和详情编辑均允许同一角色选择多个成员。
- 详情板块标题统一高 `32px`；标题与内容间距 `16px`；板块之间间距 `24px`；纵向间距使用父级 `flex gap`，不在标题上叠加 margin。
- 属性、标签、业务线与核心成员在右侧原地编辑；成员 Tab 只管理对接人与关注人。
- 空状态统一使用 `src/ui/EmptyState.tsx`。

## 测试约定

- 仅对 **纯函数 / 模型映射**（如 `*Model.ts`、`*FormModel.ts`、权限判定 helper）保留同目录单测。
- **禁止**用 `readFileSync` 读源码再 `assert.match` 的「视觉 / 布局 / 文案」回归测试；UI 与交互靠 build 与人工验收。
