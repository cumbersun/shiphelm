# 业务埋点使用指南

业务代码通过 `reportCollectRequest` 上报事件。应用已完成统一初始化，调用者无需加载脚本或配置采集应用。本地开发默认开启真实上报。

## 快速开始

```ts
import { reportCollectRequest } from '@/lib/analytics'

// 只上报事件，用户、页面等公共参数自动附加
reportCollectRequest('codrive_home_click')

// 带自定义业务参数，无需登记参数名
reportCollectRequest('codrive_home_click', {
    key: 'value',
    page: 'home',
    click_count: 1,
})
```

方法签名：

```ts
reportCollectRequest(
    eventName: string,
    eventParams?: Record<string, unknown>,
): void
```

可以在组件的事件处理函数、业务 Hook 或工具函数中调用。无需 `await`，返回值不代表发送成功或平台已入库。

## 在什么时候调用

保留的点击事件在点击时记录；创建需求、更新任务状态在取得实际结果后记录，用同一事件的 `result=success/fail` 区分成败。不要在组件渲染函数体中直接调用，否则重渲染会重复计数。

已有事件使用所属模块的常量。例如，在复制配置完成后，根据实际结果上报：

```ts
import { MCP_EVENTS, reportCollectRequest } from '@/lib/analytics'

async function handleCopy(config: string) {
    try {
        await navigator.clipboard.writeText(config)
    } catch {
        reportCollectRequest(MCP_EVENTS.CONFIG_COPY, {
            client: 'cursor',
            result: 'fail',
        })
        return
    }

    reportCollectRequest(MCP_EVENTS.CONFIG_COPY, {
        client: 'cursor',
        result: 'success',
    })
}
```

该示例说明触发时机；现有 MCP 复制入口已经接入，无需重复添加。同样，需求创建与任务状态更新已在统一业务入口记录结果，调用这些入口的页面不应重复上报。

## 事件名怎么写

事件名以 `codrive_` 开头，其余部分使用小写英文字母、数字和下划线，例如 `codrive_requirement_create_result`。

不符合 `^codrive_[a-z0-9_]+$` 的事件名会被忽略：

```ts
// 不会发送：缺少 codrive_ 前缀
reportCollectRequest('event_name')
```

新增事件在对应模块定义常量，并补充本文事件清单，写清触发时机和业务参数：

| 模块 | 常量 | 定义文件 |
| --- | --- | --- |
| 页面与空间 | `PAGE_EVENTS` | [page.ts](./events/page.ts) |
| 需求 | `REQUIREMENT_EVENTS` | [requirement.ts](./events/requirement.ts) |
| 任务 | `TASK_EVENTS` | [task.ts](./events/task.ts) |
| MCP | `MCP_EVENTS` | [mcp.ts](./events/mcp.ts) |
| 技能 | `SKILL_EVENTS` | [skill.ts](./events/skill.ts) |
| 工作台 | `WORKBENCH_EVENTS` | [workbench.ts](./events/workbench.ts)、[工作台事件口径](./workbench.md) |
| CmdK 全局搜索 | `COMMAND_PALETTE_EVENTS` | [commandPalette.ts](./events/commandPalette.ts) |

统一从 `@/lib/analytics` 导入所需模块常量。日常新增事件只修改对应模块；新增业务模块时，再在 `events/index.ts` 和统一入口 `index.ts` 中补充导出。事件名仍需在整个产品内唯一。

## 参数怎么传

支持自定义业务字段，无需修改公共模块或登记参数名。建议同一事件保持字段名称和类型一致，便于统计。

以下是常用命名示例，也可以使用其他业务字段：

| 用途 | 字段示例 | 示例值 |
| --- | --- | --- |
| 来源与目标 | `source`、`target` | `home`、`create_requirement` |
| 空间与项目 | `space_id`、`project_id` | 对应业务标识 |
| 业务对象 | `requirement_id`、`work_item_id`、`skill_id`、`object_id` | 对应业务标识 |
| 状态与结果 | `status`、`result`、`error_code` | `completed`、`success`、`NO_PERMISSION` |
| 耗时 | `duration_ms` | `1200` |
| 客户端与字段 | `client`、`field` | `cursor`、`status` |
| Agent 追踪 | `run_id`、`request_id`、`trace_id`、`phase`、`outcome` 等 | 对应追踪标识或状态 |

公共字段由应用维护，除 `space_id` 外不能通过业务参数覆盖，详见下节。

参数值支持布尔值、有限数字和不超过 200 个字符的字符串。以下值会被过滤：

- 对象、数组、`null`、`undefined`、`NaN`、无穷大。
- 超过 200 个字符的字符串。
- 包含 `?`、`@`、`://` 或“Bearer 后紧跟空白字符”的字符串，Bearer 不区分大小写。

例如：

```ts
// 自定义字段会正常上报；page 是业务维度，不会替代公共 page_path
reportCollectRequest('codrive_home_click', {
    source: 'home',
    key: 'value',
    page: 'home',
})
```

调用者负责避免传入需求标题、需求正文、聊天正文、邮箱、令牌、密钥、完整配置或错误正文。工作台需求标题点击是本轮明确授权的例外，仅 `codrive_requirement_title_click.req_title` 支持标题文本（最多200字符）；仅 `codrive_board_expose.lane_counts` 支持固定四泳道的非负整数对象。两项均由事件级过滤处理，不放开其他事件的对象与长文本；见 [工作台事件口径](./workbench.md)。取消参数名限制后，字段名本身不再用于过滤这些内容；值校验也不能代替业务侧检查。失败原因使用稳定的 `error_code`。

## 埋点公共属性

以下属性由应用自动附加到每条业务事件中，调用者无需重复传入。

| 属性 | 类型 | 含义与取值来源 | 示例或空值 |
| --- | --- | --- | --- |
| `product` | 字符串 | 产品标识，固定为 `codrive` | `codrive` |
| `environment` | 字符串 | 优先取 `VITE_ANALYTICS_ENV`，其次构建环境 `__APP_BUILD_ENV__`，最后取 Vite 模式 | 本地通常为 `development`；其他环境以构建配置为准 |
| `user_id` | 字符串 | 当前用户状态中的 `user.userId` | 用户标识；未登录为空字符串 |
| `user_key` | 字符串 | 当前用户的 SSO 账号 `user.user_key`，例如 `wick-fe`；未登录或缺失时为空。SDK `user_unique_id` 使用该值，账号变化时同步更新，未登录或缺失时清空 SDK 身份；事件属性 `user_id` 仍保留平台内部用户 ID | `wick-fe` |
| `is_login` | 字符串 | 当前用户标识是否存在 | 已登录为 `Y`，未登录为 `N` |
| `locale` | 字符串 | 当前国际化语言，优先使用 `i18n.resolvedLanguage`，其次 `i18n.language` | `zh-CN`、`en`，以实际语言值为准 |
| `terminal` | 字符串 | 根据 `window.aicpDesktop.isDesktop` 判断运行端 | `desktop` 或 `web` |
| `page_path` | 字符串 | 当前页面匹配的路由模板；不上传查询参数和动态路径中的具体对象标识 | `/project-space/requirements/:id/:no?`；未识别页面为 `/other` |
| `page_name` | 字符串 | 当前实现与 `page_path` 相同，是路由模板，不是页面中文标题 | `/skills` |
| `space_id` | 字符串 | 优先使用侧边栏实际选中且有权限的空间；布局尚未就绪时回退 URL 查询参数 `spaceId`。空间标识仅接受 1–80 位字母、数字、下划线、连字符 | 空间标识；没有可用空间或不合规时为空字符串。工作台不再因 URL 未携带空间而丢失属性 |

切换 SDK 唯一身份仅影响后续上报，不回写历史事件。跨切换日期的去重用户统计可能受新旧 ID 影响；SSO 账号变更也会改变 SDK 唯一身份。

`product`、`environment`、`user_id`、`user_key`、`is_login`、`locale`、`terminal`、`page_path`、`page_name` 不支持通过业务参数覆盖。`space_id` 可以按操作对象显式覆盖，但传入值仍须符合业务参数值校验。

`project_id`、`requirement_id`、`work_item_id`、`skill_id` 等是按事件传入的业务属性，不是每条事件都有的公共属性。自定义 `page` 字段也属于业务属性，与 `page_path`、`page_name` 分开记录。

例如，页面切换事件的参数可能为：

```json
{
    "product": "codrive",
    "environment": "development",
    "user_id": "user-123",
    "is_login": "Y",
    "locale": "zh-CN",
    "terminal": "web",
    "page_path": "/skills",
    "page_name": "/skills",
    "space_id": "space-123"
}
```

这些是应用附加的事件参数。SDK 自身的 `app_id=10000001`、设备与浏览器信息属于采集协议字段，不需要调用者传入。

## 怎么确认上报成功

1. 启动本地前端，打开浏览器控制台，开启调试级别日志，查找 `[埋点]` 并核对事件名和最终参数。
2. 在网络面板筛选 `snssdk.gatedata.org` 或 `/list`，执行对应操作，检查发送包中的事件及参数；应用标识为 `10000001`。SDK 将 `events[].params` 作为 JSON 字符串传输，查看具体属性时先展开或解析该字符串。
3. 在采集平台按 `product=codrive`、运行环境和事件名查询入库结果。

控制台出现日志表示事件已进入上报方法，浏览器接受发送也不等于平台已入库，最终以平台查询结果为准。

需要调整本地配置时，在 `apps/frontend/.env.local` 中设置并重启开发服务：

```env
# 可选：覆盖埋点环境名称，便于平台筛选
VITE_ANALYTICS_ENV=development

# 可选：临时关闭真实上报；不配置时默认开启
VITE_ANALYTICS_ENABLED=false
```

关闭真实上报后，开发环境仍输出调试日志。

## 常见问题

**调用了但没有事件日志或请求？**

先检查事件名是否符合命名规则、控制台是否展示调试日志，以及是否配置了 `VITE_ANALYTICS_ENABLED=false`。脚本加载失败时不会发送事件；排除网络问题后刷新页面重试。请在正常应用页面完成初始化后调用。

**事件发出去了，但某些参数不见了？**

检查值是否符合类型、长度和字符串过滤规则，以及字段是否为受保护的公共字段。自定义 `page` 支持上报，但不会改变自动附加的 `page_path` 和 `page_name`。

**为什么请求中有些业务属性没出现？**

`project_id`、`requirement_id` 等只有对应事件明确持有业务对象时才会出现，普通工作台访问不会虚构这些属性。没有可用空间时 `space_id` 仍为空。`page_name` 当前是路由模板，`locale` 取界面实际国际化状态，不根据浏览器语言或用户姓名猜测。`event_index`、会话和设备字段由 SDK 附加。

**页面访问需要每个页面自己记录吗？**

不需要。应用统一记录首次访问、路径和空间切换；仅查询参数变化不新增页面访问。需求详情、任务详情和技能详情也已有对应的打开事件。

**点击安装能当作安装成功吗？**

不能。当前安装入口事件只代表尝试唤起客户端，后台自动流转、MCP 写入和客户端真实安装完成不属于这些前端事件的统计范围。

## 目前已接入的埋点

平台采集 10 个业务事件、13 个工作台事件、3 个 CmdK 搜索事件和 3 类 Agent 事件。每条事件均附带上面的公共属性，表中仅列额外业务属性；实际平台入库结果需另行核对。

### 业务事件（10 项）

| 模块 | 事件名 | 触发时机 | 业务属性 |
| --- | --- | --- | --- |
| 页面 | `codrive_page_view` | 首次访问、切换路径或空间；等待用户及布局空间信息就绪 | 公共属性；同页仅查询参数变化不重复记录 |
| 空间 | `codrive_space_switch` | 侧边栏选择工作空间 | `space_id`、`source=sidebar` |
| 新建需求 | `codrive_requirement_create_open` | 打开新建页面或抽屉 | `source=page/drawer`、`object_id=create`；按上下文带 `space_id`、`project_id` |
| 新建需求 | `codrive_requirement_create_result` | 创建接口结束，成功或失败各记录一次 | `result=success/fail`、`space_id`、`project_id`；成功带 `requirement_id`，失败带 `error_code` |
| 需求详情 | `codrive_requirement_detail_open` | 取得需求数据并展示 | `requirement_id`、`object_id`、`project_id`，按实体覆盖 `space_id` |
| 任务详情 | `codrive_task_open` | 展示任务执行视图，含嵌入视图 | `work_item_id`、`requirement_id`、`object_id`、`project_id`，按实体覆盖 `space_id` |
| 任务状态 | `codrive_task_status_result` | 通过 usePatchWorkItemMutation 更新状态后 | `result=success/fail`、`work_item_id`、目标 `status`；成功带 `requirement_id`，失败带 `error_code` |
| MCP/技能配置 | `codrive_mcp_install_click` | 点击通过 Cursor 打开一键安装提示词 | `client=cursor`、`source=mcp_skills`；只代表尝试唤起，不是安装成功 |
| MCP 配置 | `codrive_mcp_config_copy` | 复制完整配置操作结束 | `client`、`result=success/fail`，不包含配置内容 |
| 技能预览 | `codrive_skill_preview_open` | 打开 SkillHub 详情 | 详情抽屉带 `skill_id`、`object_id`、`source=skillhub` |

结果事件示例：

```ts
import { REQUIREMENT_EVENTS, reportCollectRequest } from '@/lib/analytics'

reportCollectRequest(REQUIREMENT_EVENTS.CREATE_RESULT, {
    result: 'success',
    requirement_id: 'requirement-123',
    space_id: 'space-123',
    project_id: 'project-123',
})
```

创建需求和任务状态事件已由业务接口统一记录，调用这些接口的页面无需额外补点。未收到接口结果的请求不会产生结果事件，因此不能用它统计所有提交尝试或请求中断率。

### CmdK 全局搜索事件（3 项）

`codrive_cmdk_open`、`codrive_cmdk_search_result`、`codrive_cmdk_action_result`，按会话统计使用渗透率、有效操作率、零结果率和搜索异常率。事件属性与指标口径见 [command-palette.md](./command-palette.md)。

### Agent 事件（3 类）

Agent 仍沿用现有本地事件入口，但只将下面三类送入采集平台，其他过程事件保留给已有调试接收方。

| 事件名 | 触发时机 | 业务属性与口径 |
| --- | --- | --- |
| `codrive_agent_overlay_open` | 打开活跃 Agent 面板 | 现有入口提供的 `phase` 或 `ui_state` |
| `codrive_agent_message_sent` | 发送用户消息 | `input_kind`、`text_len` 等元信息，不含消息正文 |
| `codrive_agent_action_result` | 当前主动发送或重试后的工具返回结果 | Limen 带 `input_kind=limen`、`action_id`（工具调用标识）、`target`（工具名）、`result=success/fail`、`status` |

工具结果与当前界面工具步骤采用相同成败判断；待确认信封不算执行结果，历史消息加载不补报，同一轮同一个工具调用只记录一次。不上传工具参数、输出或确认令牌；旧链路触发的 action_result 保留其原有业务属性。

Agent 事件另带 `campaign_id`（活动标识）与 `runtime_mode`（运行模式）。这里的工具返回结果不等于整轮对话完成，也不代表后台异步任务已完成，更不能代替业务状态或审计记录。

### 从旧事件迁移

从本次代码版本开始，默认入口停止发送下列旧事件。已有平台看板、漏斗或告警需要同步调整；代码变更不会自动迁移平台配置和历史数据。

| 旧事件 | 新口径 |
| --- | --- |
| `codrive_navigation_click` | 通过 `codrive_page_view` 分析访问去向；不再统计未发生跳转的导航点击 |
| `codrive_requirement_create_submit` | 停发；仅统计有结果的创建操作 |
| `codrive_requirement_create_success`、`codrive_requirement_create_fail` | `codrive_requirement_create_result`，按 `result` 筛选 |
| `codrive_task_status_submit` | 停发；仅统计有结果的状态更新 |
| `codrive_task_status_success`、`codrive_task_status_fail` | `codrive_task_status_result`，按 `result` 筛选 |
| 其他 `codrive_agent_*` 过程事件 | 默认平台桥接不再发送；本地原事件和调试接收方保留 |

旧的自定义调用如果手动使用这些字符串，通用 `reportCollectRequest` 仍会按事件命名规则接受；需要调用方自行迁移，避免在精简后的默认入口之外继续发送旧口径。
