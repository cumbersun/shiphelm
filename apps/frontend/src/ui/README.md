# UI 原语 (`src/ui`)

## 核心职责

基于开源 UI 技术栈（Tailwind CSS + Radix/shadcn + Ant Design）提供统一基础与业务组件及浮层 Compound API。组件边界与测试分层规范见模块级 [AGENTS.md](../../AGENTS.md)。

## 导出

```ts
import {
    Tag,
    Dialog,
    DangerConfirmDialog,
    ActionSheet,
    Popup,
    PopupMenu,
    SearchInput,
    CascaderSelect,
    Pagination,
    DataTable,
    DataTableToolbar,
    createDataTableColumn,
    createActionColumn,
} from '@/ui';
```

| 模块 | 说明 | 备注 |
|------|------|------|
| `Tag` | 语义标签 | 详见 `Tag.tsx` |
| `Dialog` / `ActionSheet` / `Popup` / `PopupMenu` | Radix 式浮层 Compound | 详见对应组件源码 |
| `DangerConfirmDialog` | 删除 / 危险操作确认弹窗 | 用于替换删除类 antd `Popconfirm` |
| `PageHeader` | 页面标题区 | `variant="management"` 使用 50px 标题栏；`showIcon={false}` 使用 16px/600 的纯文字标题 |
| `MetricSummaryCard` | 总结指标卡 | `variant="management"` 对齐管理列表 100px 卡片、20px 内边距、12px 圆角与 48px 图标规范 |
| `DataTable` / `DataTableToolbar` / `DataTablePagination` | 后台列表表格骨架（TanStack + 自渲染 DOM） | 详见 `data-table/` |
| `SearchInput` | 统一搜索输入框（内联 SVG 搜索图标） | 用于空间管理 / 角色管理 / SkillHub / 知识库 / AI 助手等列表工具栏 |
| `CascaderSelect` | 业务级联选择器 | 优先复用 `@/ui`；支持 `columnWidth` 与 `maxWidth` 限制多列面板宽度，设置 `maxWidth` 时面板最小宽度自动匹配触发输入框 |
| `Pagination` | 统一分页器（支持单页隐藏、切每页条数、快速跳页） | 详见类型定义 `PaginationProps` |
| `EmptyState` | 空状态 | 默认文案「暂无数据」 |
| `FileUpload` | 文件上传 | - |
| `UserSelect` / `SidebarUserSelect` | 用户选择器 | - |
| `PropertyOverflowPopover` | 属性 +N 明细预览，支持悬停、键盘及嵌入编辑触发器 | 详见 `PropertyOverflowPopover.tsx` |
| `SelectInfiniteScroll` | 下拉触底加载 | 放入 `optionsInnerContent`，让滚动监听随 Portal 内容挂载与清理；支持加载中及末页停止 |
| `AvatarStack` | 头像堆叠 | - |
| `Popover` / `DrawerPrimitives` | 基于 `@radix-ui/react-popover` 的公开浮层与抽屉原语 | 详见 `Popover.tsx`、`DrawerPrimitives.tsx` |
| `DatePicker` | 基于 `antd` + `dayjs` 的公开日期/日期区间/日期时间选择器 | 详见 `DatePicker.tsx`、`datePickerUtils.ts` |
| `theme/` | 公开浅/深色设计 token CSS 变量与 Tailwind 映射 | 详见 `theme/tokens.css`、`theme/tailwindTokens.js` |
| `RightDrawer` | 右侧抽屉 | - |
| `SaveViewDialog` | 保存视图弹窗 | - |
| `InlineLoading` / `SectionLoading` / `ManagementSkeleton` | 加载/骨架屏 | - |
| `compat/*` (`@/ui/compat`) | `@gate/gate-ui` 公开等价原语层（零 `@gate/*` 依赖，100% 覆盖全仓 48 个符号） | 上篇（#19，27 个）覆盖表单与反馈；下篇（#20，21 个）覆盖主题与浮层（`ThemeProvider`、`Modal`、`Popup`、`Tooltip`/`TooltipProps`、`HoverCard`）及选择器与导航（`Select`/`SelectProps`、`MultiSelect`/`MultiSelectProps`、`SearchSelect`、`SearchMultiSelect`/`SearchMultiSelectProps`、`AsyncSearchSelect`、`AsyncSearchMultiSelect`、`SelectItemCheckIcon`、`Selector`、`Tabs`、`Avatar`、`Pagination`/`PaginationProps`）。浮层默认遵循 `overlayZIndex.ts` 分层约定，支持 ESC 关闭与浅/深主题 CSS 变量。 |

## 约定

- 基础组件与通用业务组件统一收口在 `src/ui/`，禁止新增任何内部私有包依赖；历史存量私有包剥离跟踪见 [技术债务](../../../../docs/technical-debt.md)。
- 级联选择优先使用 `CascaderSelect`；业务线选择器启用 `autoExpandSearch`：按完整路径匹配空格分隔的关键词，保留匹配节点的祖先；父级命中时保留子树。搜索自动展开唯一分支，保留仍有效的浏览路径，清空后恢复搜索前位置，均不提交选择。通用 Cascader 默认仍为原有过滤方式，显式 `flatSearch` 继续使用平铺结果。
- 业务线多选默认显示独立复选框：父级名称及箭头只展开，复选框只选择该节点自身；父子选择互不联动，空间节点不提供复选框。叶子行可直接选择，最近选择与已选列表保留直接切换行为。`selectParentChildren` 的批量子项选择仍使用独立的全选/半选语义。
- `SearchInput` 供 `views/**` 列表搜索栏统一复用；空状态统一复用 `EmptyState`。
- 组件 API 与禁用态规则以源码类型定义为准，变更导出 API 时同步更新本文件。

## 测试

```bash
cd apps/frontend
pnpm test:ui          # 单次跑完
pnpm test:ui:watch    # watch 模式
```

- 运行器：**Vitest**（`vitest.config.ts`，`environment: 'jsdom'`）
- 范围：仅 `src/ui/**/*.{test,spec}.{ts,tsx}`；新增测试须遵循 [AGENTS.md](../../AGENTS.md) 的测试分层原则（不对 UI 组件/页面新增渲染、模拟 DOM 或源码断言类单测）。

### 属性下拉组合

- `PropertySelect.tsx`：属性单选、搜索单选与多选的菜单组合，统一搜索、选项、空态、浮层尺寸与 Esc 边界；业务值与提交时机由调用方提供。
- `usePropertySelectionDraft.ts`：本地表单或异步详情保存共用的草稿事务，包含取消恢复、去重提交、失败重试和焦点恢复；数组集合可使用 `propertySelectionEqual`。
- `PropertyFieldDismiss.tsx`：保留 Portal 内交互的属性编辑退出逻辑及清除入口。
- 迭代业务字段位于 `../components/properties/IterationEditableField.tsx`。
