# 主站 Gate UI 迁移台账与试点

基线为 `24bf773dc`。WBS 4.1.1 已做静态盘点，4.1.2 和 4.1.3 以下列场景开展试点。首发范围跟随 1.1，OAuth 联调依赖 3.4。

## 源码、样式与编译图

| 引用 | 当前入口 | 迁移归属 |
| --- | --- | --- |
| `@gate/gate-ui` | `src/main.tsx` 三份全局样式，`src/App.tsx` 主题、通知、路由按钮，业务组件和测试直接引用 | 4.1.2 试点登录按钮。4.2.1 接管主题，4.2.2 接管表单与通知，4.2.3 接管弹层。业务调用按表后规则迁移。 |
| `@gate/date`、`@gate/popover` | `src/main.tsx` 全局样式和组件直接引用 | 4.1.3 验证日期筛选与浮层。4.2.2 接管日期控件，4.2.3 接管浮层。 |
| `@gate/theme` | `src/main.tsx` 颜色、间距、字体 CSS，`tailwind.config.js` 使用 preset 和变量映射 | 4.2.1 建主站 token，覆盖现有 core、text、spacing 等 utility。4.5.1 清退旧 preset 及无引用 token。 |
| Gate CSS 选择器与门户 | `src/index.css` 的 `.gui-font-face` tooltip 层级补丁及页面 CSS 的兼容规则 | 4.2.3 建统一 overlay 层级及焦点恢复。各业务批次删除对应适配，4.5.1 复核残留。 |
| 图标与字体 | `src/index.css` Switzer 字体入口、`public/fonts`，以及源码中 iconfont 和外链 | 1.3 核查授权，4.2.1 统一资源入口，4.5.1 验证产物和网络请求。 |
| Vite 优化、分包、CDN 和开发代理 | `vite.config.ts` 内的 Gate 分包、编辑器分组和按环境生成的 base，`package.json` 有 `@gate/ci-toolkit`，`scripts/ci-toolkit-xml.test.mjs` 验历史行为 | 4.5.1 清理运行和构建引用，4.5.2 迁移公开包源和锁文件，8.x 核对制品。 |
| 编辑器及传递依赖 | `package.json` 中的 `@domternal/*`、Vite 分组、`src/components/rich-text-editor`、workspace 补丁与两份锁记录 | 1.3 确认可公开构建及再分发，编辑器调用方由对应业务工作包收口，4.5.2 在空缓存 runner 验依赖全集。 |

业务引用按入口归属。登录由 4.1.2 和 3.4 接管。导航、侧栏和工作台由 4.3.1 接管。需求管理页、需求创建、需求详情及其实际使用的共享表格和单元格由 4.3.2 接管。任务相关、剩余首发业务及未分类共享调用由 4.3.3 接管。Gateway 安装和对话分别由 6.4.2 和 6.9.2 接管。若 1.1 判定调用方延期，交给 4.4 检查路由、懒加载和依赖边。测试、样式或 mock 随其被测功能走。仍被多个页面共用的基础组件在 4.2 收敛，调用方由各批次分别迁移。

以下命令从仓库根目录枚举，匹配含代码、文档、mock 和 CSS。基线中第一条 Gate 源码路径统计为 584 个，不等同于产物模块数。动态引入、CSS 选择器和锁文件引用用后续查询单独核查。

```sh
rg -l '@gate/' apps/frontend/src | wc -l
rg -n --no-heading '@gate/|@domternal/' apps/frontend/src | sort
rg -n 'gui-|--gui-|createPortal|Portal|iconfont|Switzer|gatexsecurity' apps/frontend/src
rg -n --no-heading '@gate/|@domternal/|gatexsecurity|patchedDependencies' \
  .npmrc pnpm-workspace.yaml pnpm-lock.yaml apps/frontend/package*.json \
  apps/frontend/vite.config.ts apps/frontend/tailwind.config.js apps/frontend/scripts
```

## 4.1.2 登录试点

正常入口是 `src/App.tsx` 注册的 `/login`，页面为 `src/views/LoginPage.tsx`，现有会话恢复和回跳由 `src/api/user.ts`、`src/views/loginRedirect.ts` 及其测试覆盖。试点在现有 Tailwind 3 下替换页面级 Gate 按钮和状态反馈，保持路由及会话恢复行为。GitHub 登录按钮可对接测试桩，3.4 在实际 OAuth 契约到位后完成接线。首发验证要检查页面无旧 SSO 按钮、请求或回退链接。

浏览器记录窄屏和桌面浅深主题、键盘聚焦及 Enter/Space 激活、加载防重复、失败后重试、已登录恢复和成功回跳。对照现有 `LoginPage.recovery.test.tsx` 与 `loginRedirect.test.ts`。

## 4.1.3 需求列表试点

正常入口是 `/project-space/requirements` 及别名 `/project-space/requirements-v2`，两者都懒加载 `src/views/project-space/RequirementManagementPageV5.tsx`。以该入口实际使用的 `AdvancedEntityListPage`、`requirementManagementConfig`、`requirementManagementQueryAdapter` 和需求单元格为范围，选一个筛选浮层及一个与其相邻的详情或创建抽屉。TanStack Table 的状态和数据请求沿用现有行为，首发保留 Ant Design。试点优先验证 Radix 浮层与既有抽屉、滚动容器和 Tailwind reset 可以共存。

用合成需求数据验证两条路由的筛选、清空、分页和返回列表状态，查看空结果及加载出错。用键盘打开筛选，验证焦点进入、选择、Escape 关闭及恢复到触发器。在打开抽屉后复验工具提示、遮罩、点击外部、滚动与叠层。覆盖浅深主题、长文本及窄屏。没有业务数据或 API 行为变更时，用现有测试加浏览器场景验证。

试点验收应记录浏览器、视口、主题、预期和实际结果，并运行受影响的已有测试及前端构建。当前原生按钮已在登录恢复页和需求筛选浮层接入。浮层沿用已安装清单中的 Radix Popover，列表沿用 TanStack Table，布局沿用 Tailwind 3。试点无需新增 UI 包。现有筛选字段编辑器、全局 Provider 与抽屉仍有 Gate 依赖。静态与转译检查通过，前端冻结安装下载私有依赖时连接重置，尚未验证真实浏览器场景。

## 公网安装阻断与退出顺序

在公开 npm registry 实测，主站清单中五个 `@gate/*` 包的元数据全部返回 404。按现有配置做 frozen install 时，首个失败是 `@gate/date@0.19.13` 的私源 TLS 连接重置。主站的九个 `@domternal/*` 锁定版本均可从公开 npm registry 读取版本元数据和 tarball 地址，元数据声明 MIT。其发行内容仍纳入 1.3 的授权核对。

| 包 | 可独立交付的退出步骤 |
| --- | --- |
| `@gate/date` | 在 4.2.2 从 `ManagementDatePicker.tsx` 验证单日、日期时间、范围的现有值类型、清空和时区边界。需求、任务、日历等调用者逐项迁移，4.5.1 再删除 `main.tsx` CSS 与直接依赖。 |
| `@gate/popover` | 在 4.2.3 先处理 `src/ui/RightDrawer.tsx` 的受控开关、焦点、层叠和滚动锁，普通浮层沿用现有 Radix Popover。完成所有主站入口迁移后清理全局 CSS。 |
| `@gate/gate-ui` | 4.2.1 从 `App.tsx` 的主题和通知 Provider 着手，配合 4.2.2/4.2.3 迁移其消费者。需求列表错误态已接入应用现有的 Ant Design 主题，并复用原查询重试回调。 |
| `@gate/theme` | 4.2.1 产出主站主题和 Tailwind preset 使用的 token 映射，在浅深主题和现有 Ant Design 页面取样后清理 CSS 和 preset 引用。 |
| `@gate/ci-toolkit` | 4.5.1/8.x 切换公开构建入口。当前 `apps/frontend/Dockerfile` 有 COS 上传命令，安装与 Node 脚本测试仍有依赖，先建立公开发布流程再从公开清单移除。 |

创建允许清单内的公开 workspace 后，4.5.2 在空缓存环境中用 npm 公共 registry 生成并验证 frozen lock。内部构建和公开构建各自按其实际入口验证。

## 日期组件退出台账

基线扫描发现 13 个业务模块直接引用 `@gate/date`，另有 `src/main.tsx` 全局样式。建议继续用已接入主站主题和 `zh_CN` 的 Ant Design 6 DatePicker。现有 `TaskReleaseFields.tsx` 和 `TaskManagementPanelV5.tsx` 提供单值、范围入口的本地先例。用 Day.js 在控件和既有调用方的本地 `Date` 之间转换，首轮保留页面自己的序列化和历史值解析。

| 顺序 | 直接模块 | 必须复验的合同 |
| --- | --- | --- |
| 1 单日试点 | `views/requirement-lifecycle/work-item-execution-v5/AcceptanceReportWorkspace.tsx` | `YYYY-MM-DD` 本地日历日期、空值、只读、选择后立即回填、占位文本、弹层层级。保留 `parseAcceptanceDate` 与 `formatAcceptanceDate` 的调用边界。既有代码对部分非法日期会滚动到后续月，严格拒绝属于单独行为决定。 |
| 2 单日属性 | `views/requirement-lifecycle/SidebarDateField.tsx`、`views/project-space/project-manage/detail/sidebar/projectSidebarFormFields.tsx`、`views/requirement-workflow/ManualWorkflow.tsx`、`views/TopicSubmissionDialog.tsx` | 逐页保留 `YYYY-MM-DD` 或原默认格式、立即提交与清除、编辑器自动打开及取消，验证中文、键盘焦点和抽屉 Escape。Topics 依首发清单处理。 |
| 3 管理日期原语 | `components/advanced-entity/ManagementDatePicker.tsx` | 四种单日/日期时间/范围组合。保留 `YYYY/MM/DD` 和秒，校验 null 与部分范围，映射自定义标签、open/close 回调及 `closeDropdown` ref。调用覆盖 `AdvancedFilterBuilder`、`TaskAttributeFields`、`TaskCreateAttributes`、`NotificationFilter`、`TaskDeliveryPage` 和资源日历 `ViewFormModal`。先迁一种模式，避免共享文件引入全站回归。 |
| 4 指标与日程 | `views/metrics/MetricsPage.tsx`、`views/project-space/project-manage/detail/statistics/MetricCard.tsx`、`views/project-space/resource-calendar/BoardDateRangeFilter.tsx`、`views/project-space/ProjectSpaceSprintsPage.tsx`、`views/workbench/board/WorkbenchCalendarView.tsx`、`views/workbench/board/WorkbenchCard.tsx` | 范围应区分草稿、清空和提交。指标保留首击部分范围，日历保留单双日和切换区间，卡片保留无开始日的截止日期，迭代保留阶段限制、校验和 ref 焦点。对照每页原前后端边界，不能统一改成 UTC ISO。 |
| 5 明确确认 | `views/project-space/feedback/FeedbackDateTimePicker.tsx` | `YYYY-MM-DD HH:mm:ss` 的本地时间提交。改变部分选择、点击外侧或 Escape 都不能保存，禁止透传 Escape 关闭父抽屉。保留清除、自动打开和自定义焦点。 |
| 6 退出构建 | `src/main.tsx`、`components/advanced-entity/AdvancedFilterPopover.css`、对应测试和配置 | 复核 footer 标识驱动的浮层 CSS、Gate 专用 mocks 和旧 CSS 导入。依赖树确认运行、样式和测试均退出后，检查 `@gate/date-headless` 是否仍由其他包传递引入，再切公开安装。 |

单日试点需在 UTC、Asia/Shanghai 和 America/Los_Angeles 下，用相同的日期文本运行空值、闰日、月末与 DST 切换日。浏览器验证页面原可见值、弹层、选择后的应用值和取消路径，并记录原实现的异常输入行为。范围再覆盖不齐端点、反向选择、清空和同日。用 `rg -n '@gate/date|ManagementDate(Range)?Picker' apps/frontend/src` 复查直接和间接引用。

本轮保持日期调用方及依赖清单，当前工作区的 frozen install 仍在私有日期包下载阶段失败，无法对原控件和候选控件做可复验的浏览器对照。现有 Ant Design 接入足以实现候选，但静态替换无法确认门户、手动输入及部分范围语义。
