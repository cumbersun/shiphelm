# UI 原语 (`src/ui`)

## 核心职责

在 Gate UI / 设计 token 之上提供统一业务组件与浮层 Compound API。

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

| 模块 | 说明 | 文档 |
|------|------|------|
| `Tag` | 语义标签 | [tag-component.md](../../../../docs/design/ui/tag-component.md) |
| `Dialog` / `ActionSheet` / `Popup` / `PopupMenu` | Radix 式浮层 | [overlay-compound.md](../../../../docs/design/ui/overlay-compound.md) |
| `DangerConfirmDialog` | 删除 / 危险操作确认弹窗 | Figma `304:12861`；用于替换删除类 antd `Popconfirm` |
| `PageHeader` | 页面标题区 | `variant="management"` 使用 50px 标题栏；`showIcon={false}` 使用 16px/600 的纯文字标题 |
| `MetricSummaryCard` | 总结指标卡 | `variant="management"` 对齐管理列表 100px 卡片、20px 内边距、12px 圆角与 48px 图标规范 |
| `DataTable` / `DataTableToolbar` / `DataTablePagination` | 后台列表表格骨架（TanStack + 自渲染 DOM） | [data-table-foundation.md](../../../../docs/design/ui/data-table-foundation.md) |
| `SearchInput` | 统一搜索输入框（内联 SVG 搜索图标） | 用于空间管理 / 角色管理 / SkillHub / Nexus上下文引擎 / AI助手等列表工具栏 |
| `CascaderSelect` | Codrive 级联选择器（gate-ui `Select` + `@gate/popover`） | `ui-renewal`：Cascader / 级联选择优先 `@/ui`；支持 `columnWidth` 与 `maxWidth` 限制多列面板宽度，设置 `maxWidth` 时面板最小宽度自动匹配触发输入框，再考虑裸 gate-ui / antd |
| `Pagination` | 统一分页器（基于 Gate UI 二次封装，支持单页隐藏、切每页条数、快速跳页） | 详见类型定义 `PaginationProps` |
| `EmptyState` | 空状态 | 默认文案「暂无数据」 |
| `FileUpload` | 文件上传 | - |
| `UserSelect` / `SidebarUserSelect` | 用户选择器 | - |
| `PropertyOverflowPopover` | 属性 +N 明细预览，支持悬停、键盘及嵌入编辑触发器 | [detail.md](../../../../docs/design/patterns/detail.md) |
| `SelectInfiniteScroll` | Gate Select 下拉触底加载 | 放入 `optionsInnerContent`，让滚动监听随 Portal 内容挂载与清理；支持加载中及末页停止 |
| `AvatarStack` | 头像堆叠 | - |
| `RightDrawer` | 右侧抽屉 | - |
| `SaveViewDialog` | 保存视图弹窗 | - |
| `InlineLoading` / `SectionLoading` / `ManagementSkeleton` | 加载/骨架屏 | - |

## 约定

- **不要**在这里封装 `Button` 等基础控件；搜索框使用统一的 `SearchInput`，其余输入类业务直接用 `@gate/gate-ui`。
- Cascader / 级联选择属于 Codrive 业务级选择器，优先使用 `CascaderSelect`；只有未导出或类型/API 不满足时才回退裸 gate-ui / antd，并记录原因。

业务线选择器启用 `autoExpandSearch`：按完整路径匹配空格分隔的关键词，保留匹配节点的祖先；父级命中时保留子树。搜索自动展开唯一分支，保留仍有效的浏览路径，清空后恢复搜索前位置，均不提交选择。通用 Cascader 默认仍为原有过滤方式，显式 `flatSearch` 继续使用平铺结果。

业务线多选默认显示独立复选框：父级名称及箭头只展开，复选框只选择该节点自身；父子选择互不联动，空间节点不提供复选框。叶子行可直接选择，最近选择与已选列表保留直接切换行为。`selectParentChildren` 的批量子项选择仍使用独立的全选/半选语义。
- 浮层 Compound 只解决 Trigger + open 状态；尺寸、标题、动画等 props 透传 gate-ui。
- `DataTable` 不用 gate-ui `Table`（能力不足）；分页 **原样透传** gate-ui `Pagination` props（`total` = 总页数）。
- `SearchInput` 可接入 `views/**` 的统一列表搜索栏；其它基础输入仍不在 `src/ui` 做业务封装。
- 完整 API、选型与 disabled 规则见设计文档，改 API 时请同步更新文档。

## 测试

```bash
cd apps/frontend
npm run test:ui          # 单次跑完
npm run test:ui:watch    # watch 模式
```

覆盖 `Tag`、浮层 Compound（`Dialog` / `ActionSheet` / `Popup` / `PopupMenu` / `overlayShared`）、`DataTable` 全家桶。

- 运行器：**Vitest**（`vitest.config.ts`，`environment: 'jsdom'`）
- 组件断言：`@testing-library/react`
- `@gate/gate-ui` 在 `src/ui/test/setup.ts` 中统一 `vi.mock`
- 范围：仅 `src/ui/**/*.{test,spec}.{ts,tsx}`

### 属性下拉组合

- `PropertySelect.tsx`：属性单选、搜索单选与多选的菜单组合，统一搜索、选项、空态、浮层尺寸与 Esc 边界；业务值与提交时机由调用方提供。
- `usePropertySelectionDraft.ts`：本地表单或异步详情保存共用的草稿事务，包含取消恢复、去重提交、失败重试和焦点恢复；数组集合可使用 `propertySelectionEqual`。
- `PropertyFieldDismiss.tsx`：保留 Portal 内交互的属性编辑退出逻辑及清除入口。
- 迭代业务字段位于 `../components/properties/IterationEditableField.tsx`。完整接入边界见根目录 `docs/design/patterns/detail.md`。
