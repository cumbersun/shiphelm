# Codrive Agent MCP

Codrive Agent 的远程 MCP 协议适配服务：通过无状态 Streamable HTTP 暴露 `codrive.*` 工具。Context 入口 `POST /agent-mcp/context/mcp` 对外只提供无版本的 `browse/search/read` 三个工具；内部继续复用现有 Backend Context API。权限、业务规则、事务和审计均由 backend 负责。

- 技术方案：[`docs/agent/Codrive-Agent-MCP接口服务技术方案.md`](../../docs/agent/Codrive-Agent-MCP接口服务技术方案.md)
- 完整联调说明：[`docs/agent/Agent-MCP纵向闭环联调说明.md`](../../docs/agent/Agent-MCP纵向闭环联调说明.md)
- 实现计划：[`docs/superpowers/plans/2026-07-14-agent-mcp-full-toolset.md`](../../docs/superpowers/plans/2026-07-14-agent-mcp-full-toolset.md)

> `apps/agent-mcp` 是 Orchestrator 使用的远程 HTTP MCP，工具命名为 `codrive.*`；它与 Cursor 本地 stdio 服务 `apps/mcp-server` 相互独立，原有 `platform.*` 工具不受影响。

## 技术栈

- Node.js ≥ 20、TypeScript
- NestJS 11 + Fastify 5
- MCP TypeScript SDK（stateless Streamable HTTP）
- Zod Tool Schema 和配置校验
- Vitest

## 工具目录

主入口、Cursor 兼容入口包含完整工具集，Context 入口是仅暴露 Context 读工具的受限别名。平台登录态可看到所访问入口的完整目录；API credential 再按 scope 裁剪。写工具把业务参数和追踪上下文直接转发给对应的 backend 最终写接口；对象权限、业务校验、加锁、事务和审计均由 backend 在同一次执行中完成。

| 类型 | MCP 工具 | Backend 接口 | 作用 |
|---|---|---|---|
| 读 | `codrive.abee.todos` | `GET /api/agent/abee-todos` | 按可信 Lark 消息与当前成员关系读取当前群或本人群待办；实时回读已创建任务状态、负责人和截止时间，带有界分页与未核实数量 |
| 读 | `codrive.artifact.get` | `GET /api/agent/artifacts/:artifactId` | 按 Artifact ID 返回元数据；小型 UTF-8 文本可内联，大型/二进制返回短期下载地址，LINK 只返回原始链接 |
| 读 | `codrive.context.browse` | `POST /api/agent/context/v1/browse` | 在授权 Scope 中浏览可读取内容的目录元数据；主入口和 Context 入口均提供 |
| 读 | `codrive.context.search` | `POST /api/agent/context/v2/search` | 在授权 Scope 中检索正文并返回 evidence handle |
| 读 | `codrive.context.read` | `POST /api/agent/context/v2/read` | 按 search 返回的 evidence handle 读取授权行范围 |
| 读 | `codrive.requirement.context` | `GET /api/agent/requirements/:id/context` | 读取裁剪后的需求执行上下文 |
| 读 | `codrive.requirement.list` | `POST /api/agent/requirements:search` | 查询可见需求摘要；支持字段能力发现、单/多/全可见空间的数据库分类汇总和历史阶段进入计数，统计不返回明细 |
| 读 | `codrive.user.me` | `GET /api/agent/session` | 返回 backend 已验证的当前用户 ID、认证方式和 credential scope，供“我的”查询绑定显式用户过滤 |
| 读 | `codrive.project.list` | `POST /api/agent/projects:search` | 无分页查询当前用户可见的项目基础摘要 |
| 读 | `codrive.template.list` | `POST /api/agent/templates:search` | 无分页查询可用于创建需求的已发布模板 |
| 读 | `codrive.space.list` | `POST /api/agent/spaces:search` | 无分页查询当前用户可见的空间基础摘要 |
| 读 | `codrive.business.list` | `POST /api/agent/businesses:search` | 无分页查询当前用户可见的业务线基础摘要 |
| 读 | `codrive.entity.resolve` | `POST /api/agent/entities:resolve` | 将名称或编号解析为稳定实体 ID |
| 读 | `codrive.space.resolve` | `POST /api/agent/entities:resolve` | 按 query 解析空间 ID |
| 读 | `codrive.project.resolve` | `POST /api/agent/entities:resolve` | 按 query 解析项目 ID |
| 读 | `codrive.requirement.resolve` | `POST /api/agent/entities:resolve` | 按 query 解析需求 ID |
| 读 | `codrive.business.resolve` | `POST /api/agent/entities:resolve` | 按 query 解析业务线 ID |
| 读 | `codrive.bug.resolve` | `POST /api/agent/entities:resolve` | 按 query 解析 Bug ID |
| 读 | `codrive.template.resolve` | `POST /api/agent/entities:resolve` | 按 query 解析可用的已发布需求模板 ID |
| 读 | `codrive.work_item.search` | `POST /api/agent/work-items:search` | 在可见范围内查询工作项 |
| 读 | `codrive.requirement_node.search` | `POST /api/agent/requirement-nodes:search` | 查询需求下可用的流程节点 |
| 读 | `codrive.iteration.list` | `POST /api/agent/iterations:search` | 查询迭代清单 |
| 读 | `codrive.lark.document.blocks` | `POST /api/agent/lark-document-blocks:search` | 分页读取飞书新版文档全部块（结构 + 可读正文） |
| 读 | `codrive.lark.bitable.records` | `POST /api/agent/lark-bitable-records:search` | 查询飞书多维表格数据表记录（分页 / 筛选 / 排序） |
| 读 | `codrive.lark.spreadsheet.sheets` | `POST /api/agent/lark-spreadsheet-sheets:search` | 获取飞书电子表格下全部工作表（sheet_id、标题、行列规模） |
| 读 | `codrive.lark.spreadsheet.values` | `POST /api/agent/lark-spreadsheet-values:search` | 读取飞书电子表格单个范围的单元格值 |
| 读 | `codrive.lark.wiki.node` | `POST /api/agent/lark-wiki-nodes:get` | 获取飞书知识库节点信息（解析 wiki token → obj_token / obj_type） |
| 读 | `codrive.bug.remind_candidates` | `POST /api/agent/bugs/remind-candidates:search` | 查询指定需求下未关闭且有可催经办人的 Bug，按严重程度和创建时间排序 |
| 读 | `codrive.user.search` | `POST /api/agent/users:search` | 搜索可选择或分派的用户 |
| 读 | `codrive.audit.list` | `POST /api/agent/audit-logs:search` | 查询裁剪后的审计和字段变更摘要；按需求查询时包含关联节点、工作项、Bug、阶段、闸口和催办动作 |
| 读 | `codrive.bug.search` | `POST /api/agent/bugs:search` | 无分页查询 Bug 和未关闭数量 |
| 读 | `codrive.bug.get` | `GET /api/agent/bugs/:id` | 用 ID 或 BUG 编号读取详情。已填写的解决结果返回在 `resolution_reason`（`resolveResult` 枚举键），缺陷根因返回在 `note`。未填写的字段可省略。 |
| 读 | `codrive.action.result` | `GET /api/agent/actions/:actionId/result` | 查询当前用户可见的最终动作结果 |
| 写 | `codrive.requirement.create` | `POST /api/agent/requirements` | 创建需求 |
| 写 | `codrive.project.create` | `POST /api/agent/projects` | 创建项目 |
| 写 | `codrive.project.update` | `PATCH /api/agent/projects/:id` | 更新项目基础字段，或通过 `member_changes` 增加、移除、替换项目成员 |
| 写 | `codrive.project.requirements.link` | `POST /api/agent/projects/:id/requirements:link` | 批量关联已有需求到项目 |
| 写 | `codrive.requirement.update` | `PATCH /api/agent/requirements/:id` | 更新需求开放字段，或通过独占的 `status` 终止、重启需求 |
| 写 | `codrive.work_item.create` | `POST /api/agent/work-items` | 创建工作项 |
| 写 | `codrive.work_item.delete` | `DELETE /api/agent/work-items/:id` | 按普通平台权限和保护规则删除工作项 |
| 写 | `codrive.work_item.update` | `PATCH /api/agent/work-items/:id` | 更新工作项开放字段 |
| 写 | `codrive.node.transition` | `POST /api/agent/requirements/:id/nodes/:nodeId:complete` | 完成节点或返回结构化阻塞项 |
| 写 | `codrive.stage.advance` | `POST /api/agent/requirements/:id/stages:advance` | 推进需求阶段 |
| 写 | `codrive.gate.pass` | `POST /api/agent/requirements/:id/gates/:nodeId:pass` | 通过验收或评审闸口 |
| 写 | `codrive.bug.create` | `POST /api/agent/bugs` | 提交需求 Bug |
| 写 | `codrive.bug.comment.create` | `POST /api/agent/bugs/:id/comments` | 新增顶层 Bug 评论并支持提及用户 |
| 写 | `codrive.bug.update` | `PATCH /api/agent/bugs/:id` | 更新 Bug 状态和解决信息 |
| 写 | `codrive.bug.remind` | `POST /api/agent/bugs/:id/remind` | 催办单个 Bug，经办人、权限与通知规则沿用平台普通 Bug 催办接口 |

## 任务管理（REQ-6943）

Abee 与第三方 Agent 使用同一套工具说明和契约；专家仅增加工具绑定，system prompt 无改动。

| 工具 | 后端 | 用途 |
| --- | --- | --- |
| `codrive.mission.list` | `POST /api/agent/missions:search` | 独立任务分页、字段发现、完整范围聚合 |
| `codrive.mission.get` | `GET /api/agent/missions/:id` | UUID/MIS 编号详情，可选 documents 清单 |
| `codrive.mission.save` | `POST /api/agent/missions` 或 `PATCH /api/agent/missions/:id` | 无 id 创建，有 id 部分更新 |
| `codrive.mission.delete` | `DELETE /api/agent/missions/:id` | 确认后保护性软删除 |

- MIS 是「任务管理」独立任务；WI 是节点工作项；TASK 是执行记录；飞书待办使用 `abee.todos`。动态/评论复用 `activity.list/save` 的 `object_type=mission`，保存视图复用 `view.query` 的 `entity=mission`。
- 新建必填 title、lead_business_id；空间沿用页面，经办人默认当前认证用户，优先级 P2、状态 pending。业务校验由后端负责。MCP 将已知页面空间固化进确认参数，避免切换页面改变创建位置。
- 更新只传明确字段；mission_info 映射描述。成员、协作业务线增量变更，改主导业务线默认清旧迭代。排期成对，首次完整排期且估时为空时按含首尾自然日补计划人天；显式 0 保留，null 可清空。完成态不允许重开。
- 更新/删除先读目标和微秒版本，确认票绑定该版本；后端锁行复核，业务写与动作审计同事务，通知提交后发送。修改限创建人/经办人/管理员，删除限创建人/管理员；已完成或有 ACTIVE FINAL 产物不能删。
- `.list` 默认当前空间、最近更新 10 条，上限 100，以游标翻页。显式多空间或 all_visible_spaces 仍受原平台权限控制；筛选变化不能复用旧游标。
- `{"describe_statistics":true}` 单独发现字段；`summary_only=true` 在数据库对全量可见任务聚合，与明细共用过滤。返回状态、未完成、高优先级、逾期/到期、未排期/未分配、计划人天及缺失估时数。最多 3 个分组维度，支持创建/完成/计划截止时间的日、周、月趋势；周从周一开始。每次分组或趋势最多 1000 行，超出返回明确错误，不截断冒充全量。
- 逾期按 UTC+8 日历日，今天截止单列，未来 7 日含今天；排期按页面日期解释。完成率零分母为 null，计划估时不代表真实工时/产能，趋势只反映当前保留时间，不重建历史快照。统计返回 scope、as_of、口径和下钻条件。
- 部署需同步 backend、agent-mcp、专家 enabled_tools，并执行 `apps/backend/sql/migrations/add_agent_mission_capabilities.sql`（5 条路由目录、3 条审计规则，可重复执行，不授权 AGENT_* 权限组）。统一安装种子包含相同记录。依赖现有人工任务 API 权限映射，不扩大 `/api/agent/*` 白名单。没有新增依赖或配置项。

## 需求分类汇总契约

所有接入方（包括 Abee 和第三方 MCP Agent）均通过工具描述和输入/输出 schema 使用统计能力，不依赖某个专家的专用提示词，也不增加 Limen 编排代码。

1. `{"describe_statistics":true}` 获取平台注册的可筛选、可分组字段及操作符。按 `filterable` / `groupable` 选择能力；未支持的字段不能替换口径或忽略。
2. 统计传 `summary_only=true`。空间选择为 `space_id`、`space_ids` 或 `all_visible_spaces=true` 三者之一；未明确指定时沿用当前页面空间。全空间只解除页面范围的默认收窄，不绕过需求读取权限。
3. `filter` 复用查询引擎：叶子为 `{field,operator,value}`，组合为 `{logic:"AND"|"OR",children:[...]}`，最多 6 层、100 个节点；`group_by` 接受 1–3 个可分组字段。
4. 区分创建、更新、计划发布、完成等字段。时间语义不明确时，Agent 应先询问用户。“进入阶段”使用 `entered_stages`，按持久化流转事件的发生时间；不能用目前状态或更新时间近似。

例如：统计 2026-10-23 至 2026-11-05（UTC+8，含首尾日）进入过指定阶段的 L2/L3 需求，按主导业务线分类：

```json
{
  "summary_only": true,
  "all_visible_spaces": true,
  "complexities": ["L2", "L3"],
  "entered_stages": {
    "from": "2026-10-23",
    "to": "2026-11-05",
    "statuses": ["预发测试中", "发布中", "completed"]
  },
  "group_by": ["lead_business", "complexity", "entered_workflow_status"]
}
```

发起业务线口径单独调用，将 `lead_business` 换为 `initiator_business`。日期仅为示例，调用方须根据用户问题确定；当前状态筛选另用 `workflow_statuses`。通用时间筛选例：`filter={"field":"created_at","operator":"between","value":["2026-10-23","2026-11-05"]}`。

返回 `requirements=[]`，`summary.groups` 仅含各维度的键、显示名和计数，`count_basis` 说明统计口径。每组按需求 ID 去重，同需求重复进入同阶段只计一次；跨阶段总数独立去重，不能将阶段计数直接相加。历史分组中的业务线、复杂度等取当前值；未留存或没有明确状态快照的历史不推测补齐。多值字段按值集合组合归组。超过 1000 组明确报错，禁止把截断结果当完整统计，也不应退回拉取明细自行计数。

新增维度统计要求数据库与权限上下文可用，否则失败，不回退到全量行读取。`user_id` 的既有“与我相关”语义不与新增维度组合；按明确人员字段统计时使用字段能力发现后的 `filter`。

发布涉及 backend API 和 `agent-mcp`；客户端如缓存 MCP 目录，应刷新工具 schema。无需更改 Abee 专家提示词。

## 命令

从仓库根目录执行；依赖安装、开发、测试和构建都复用 monorepo 的 pnpm workspace。

```bash
pnpm install
pnpm --filter @gateio/aicp-agent-mcp dev
pnpm --filter @gateio/aicp-agent-mcp test
pnpm --filter @gateio/aicp-agent-mcp typecheck
pnpm --filter @gateio/aicp-agent-mcp build
pnpm --filter @gateio/aicp-agent-mcp start
```

默认监听 `0.0.0.0:3200`。与 Agent Orchestrator 的服务名全局前缀约定一致，所有 HTTP 接口统一使用 `/agent-mcp` 前缀：存活检查为 `GET /agent-mcp/health`，依赖就绪检查为 `GET /agent-mcp/health/ready`，Prometheus 指标为 `GET /agent-mcp/metrics`。

- 公共标准 MCP 端点：`POST /agent-mcp/mcp`，并在同一路径提供 Streamable HTTP Client 所需的 `GET` SSE 流；固定暴露 canonical `codrive.*` 工具名。
- Cursor 兼容端点：`POST /agent-mcp/cursor/mcp`，并在同一路径提供 `GET` SSE 流；仅在该端点暴露 `codrive_*` 下划线别名。
- Context 端点：`POST /agent-mcp/context/mcp`；固定只暴露 canonical `codrive.context.browse/search/read`。

## 本地启动

以下示例约定 Go backend Outer HTTP 地址为 `http://127.0.0.1:3460`，Agent MCP 地址为 `http://127.0.0.1:3200`。

### 1. 写入权限和审计治理配置

使用 backend 实际连接的 PostgreSQL 执行：

```bash
export POSTGRES_DSN='postgres://user:password@127.0.0.1:<db-port>/<db-name>?sslmode=disable'
psql "$POSTGRES_DSN" -v ON_ERROR_STOP=1 \
  -f apps/backend/sql/seeds/configure_agent_mcp_permissions_and_audit.sql
```

本机未安装 `psql` 时，可通过已有 PostgreSQL 容器执行（重复记录会被更新或忽略）：

```bash
docker exec -i \
  -e PGPASSWORD="$DB_PASSWORD" \
  gateai_aicp-postgres-1 \
  psql -U "$DB_USER" -d "$DB_NAME" -v ON_ERROR_STOP=1 \
  < apps/backend/sql/seeds/configure_agent_mcp_permissions_and_audit.sql
```

seed 只对现有 `permission_items`、`permission_group_items` 和 `audit_rules` 执行可重复运行的配置 DML，不包含 DDL。这里的“可重复运行”只描述 seed 重跑行为，不构成 MCP 写操作幂等契约。seed 登记 Agent route 目录（包含 Context V1/V2 HTTP-first route）和写动作的审计展示配置，停用旧权限项，并移除 `AGENT_*` 的独立权限组授权。运行时由后端将 Agent route 单向映射到已有 Web/API 权限边界；只有没有一一对应 Web 权限项的复合操作才回退到已有平台权限键。Web 路由和业务服务不依赖 Agent 映射，因此不维护第二套 Agent 授权，也不会因 Agent 权限适配修改已有 Web 行为。部署权限配置也必须维护 Web/API 等价路由；后端会忽略仅针对 `/api/agent/*` 的白名单或管理员规则，未登记映射的新 Agent 路由直接拒绝。

需要验证 seed 的重跑、软删除恢复和“不得产生独立 Agent 授权”契约时，使用真实 PostgreSQL 运行：

```bash
make agent-mcp-seed-integration \
  AGENT_MCP_TEST_POSTGRES_DSN="$POSTGRES_DSN"
```

### 2. 配置并启动 backend

在 backend 使用的本地 `.env` 中配置渠道凭证：

```dotenv
AGENT_MCP_SERVICE_TOKEN=local-agent-mcp-service-token-change-me
```

- `AGENT_MCP_SERVICE_TOKEN` 校验调用来源，不能替代平台用户身份。
- 不要把真实 token 或 secret 提交到 Git。

从仓库根目录启动 backend，并显式把 Outer HTTP 端口设为本地联调约定的 `3460`：

```bash
OUTER_PORT=3460 make run-local
curl --fail http://127.0.0.1:3460/ping
```

这里的 `3460` 是本次联调的 backend HTTP 端口。PostgreSQL DSN 必须指向数据库实际监听地址。

### 3. 配置并启动 Agent MCP

```bash
cp apps/agent-mcp/.env.example apps/agent-mcp/.env
```

确认 `apps/agent-mcp/.env` 至少包含：

```dotenv
PORT=3200
NODE_ENV=development
BACKEND_API_URL=http://127.0.0.1:3460
BACKEND_TIMEOUT_MS=10000
BACKEND_MAX_RESPONSE_BYTES=10485760
BACKEND_MCP_SERVICE_TOKEN=local-agent-mcp-service-token-change-me
MCP_SERVER_NAME=gateai-aicp-agent-mcp
MCP_SERVER_VERSION=0.1.0
MCP_RATE_LIMIT_WINDOW_MS=60000
MCP_RATE_LIMIT_MAX_REQUESTS=120
MCP_RATE_LIMIT_GLOBAL_MAX_REQUESTS=2000
MCP_RATE_LIMIT_MAX_KEYS=20000
MCP_MAX_BATCH_SIZE=20
MCP_AUTH_CACHE_TTL_MS=5000
MCP_MAX_IN_FLIGHT_REQUESTS=64
MCP_LOG_START_EVENTS=false
```

`BACKEND_MCP_SERVICE_TOKEN` 必须与 backend 的 `AGENT_MCP_SERVICE_TOKEN` 完全一致。Context browse/search/read 三个 Tool 同时出现在主入口，并在 `POST /agent-mcp/context/mcp` 提供只读受限目录。启动并检查：

```bash
pnpm --filter @gateio/aicp-agent-mcp dev
curl --fail http://127.0.0.1:3200/agent-mcp/health
curl --fail http://127.0.0.1:3200/agent-mcp/health/ready
curl --fail http://127.0.0.1:3200/agent-mcp/metrics
```

`/agent-mcp/health/ready` 会携带 `BACKEND_MCP_SERVICE_TOKEN` 请求 backend 私有探针 `/api/agent/health/ready`；该探针校验 MCP 渠道凭证、数据库连通性、Agent route 目录、平台权限动态映射、无独立 Agent 授权及写动作审计规则，不需要用户 token，也不返回业务数据。Context V1/V2 HTTP-first route 仍登记在完整权限映射和 seed 中，但不会因 Context 业务数据尚未就绪而把现有 MCP readiness 置为 503。

预期健康检查返回：

```json
{"status":"ok","service":"agent-mcp"}
{"status":"ready","service":"agent-mcp","dependencies":{"backend":"ok","mcp_service_credential":"verified"}}
```

## 运行时日志

默认会记录 MCP 工具请求和返回参数，并保留 backend 完成摘要。例如：

```text
LOG   [ToolExecutionLogger] [MCP request] codrive.requirement.context started req=req-1 run=run-1 client=agent-orchestrator
      params:
      {
        "requirement_id": "req-1"
      }
DEBUG [AgentApiClient] GET /api/agent/requirements/req-1/context -> 200 succeeded 18ms req=req-1
LOG   [ToolExecutionLogger] [MCP response] codrive.requirement.context -> succeeded 21ms req=req-1 run=run-1
      result:
      {
        "ok": true,
        "status": "succeeded",
        "result": { "requirement_id": "req-1" },
        "error": null
      }
```

工具请求与正常返回使用 `LOG`，工具失败结果、抛出异常或 transport 异常使用 `WARN`，backend 完成摘要使用 `DEBUG`。设置 `MCP_LOG_START_EVENTS=true` 会额外输出 backend 的 `started` 行，用于判断请求是否卡在后端调用阶段。工具日志展示业务入参和语义化返回值，但不会记录 HTTP header、用户凭证或 service token；backend 路径也不记录 query 值。`/agent-mcp/metrics` 同时输出 `agent_mcp_transport_errors_total`。

为兼顾可读性和安全性，参数日志采用以下规则：

- 使用两空格缩进 JSON；首行固定保留工具名、请求/Run/RPC ID、状态和耗时，便于检索与串联。
- `authorization`、Cookie、密码、密钥、各类 access/refresh/confirm/service token、credential 等字段统一显示为 `[REDACTED]`。
- 字符串最多展示 1000 字符，数组最多展示 20 项，对象最多展示 50 个键，嵌套最多 6 层，单段参数日志最多约 8 KB；被省略部分显示 `[TRUNCATED ...]`。
- MCP 返回优先记录 `structuredContent`，避免把 `content.text` 与结构化结果重复输出。
- 日志格式化异常只会降级日志，不会改变工具执行和协议响应。

日志字段还会在写入前执行语法白名单校验：

- 格式化器只消费类型化的允许字段，额外字段不会输出。
- `request_id`、`run_id`、`client_id` 最长 128 字符，必须以字母或数字开头，之后只允许 `[A-Za-z0-9._:-]`；非法值直接省略。完成日志显示为 `req=`、`run=`，恒定的 `client_id` 只在显式开启的开始日志中显示为 `client=`。
- `action_id` 仅保留 `act_<13 位时间戳>_<小写 UUID v4>` 生产格式；`error_code` 仅保留稳定 Agent/MCP 公共错误码；异常名仅保留 JavaScript 内建错误名，其他值输出 `UnknownError`。紧凑日志分别显示为 `action=` 和 `error=`。
- backend path 只识别当前工具使用的 Agent route。query/fragment 会先移除；普通动态 ID 片段使用同样的 128 字符语法约束，非法、encoded 或异常位置的片段替换为 `:redacted`；未知 route 统一输出 `/api/agent/:redacted`，不回显原始路径。

这里采用“格式合法则保留原始 ID”的策略，不做 hash，以便按 request/run/client/action/resource ID 串联排障。对应的已接受剩余风险是：语法校验不能判断字符串的真实语义，完全符合 ID 语法的秘密仍会原样保留；因此调用方不得把凭证或其他秘密放入这些 ID 字段。入口处的追踪头使用同一套 128 字符白名单：非法 `X-Request-ID` 会替换为服务生成的 UUID，非法 client/run ID 会被丢弃，不会透传或进入审计。

## MCP 协议调用

每个 `POST /agent-mcp/mcp`、`POST /agent-mcp/cursor/mcp` 或 `POST /agent-mcp/context/mcp` 请求都必须携带有效用户凭证。平台内调用可使用当前用户 Bearer token 或 `Cookie: aicp_token=<token>`；Cursor、Codex、CI 等外部 Client 可使用用户创建的 `Authorization: Bearer amcp_...` API credential。Agent MCP 在进入 `initialize`、`tools/list` 或 `tools/call` 前调用 backend 私有 `/api/agent/session` 验证身份；伪造或过期凭证不能枚举工具目录。现有 Agent 私有业务路由同时携带用户凭证和 `X-MCP-Service-Token`；Context V1 HTTP 路由接受平台登录态或 API credential，复用相同的用户权限和 `codrive:read` scope 校验，但调用时只透传用户凭证和追踪头，不发送 `X-MCP-Service-Token` 或 `X-User-Id`。平台 session 可按 token hash 短时缓存且不保存原始 token；API credential 不缓存，禁用、轮换或删除后立即失效。

`RequestAuthRouter` 将凭证归一为 `platform_session` 或 `api_credential`，并附带 `requestId`、可选 `runId/clientId`。真实用户 ID、credential 状态、scope 和平台对象权限均由 Go backend 解析并强制校验；Agent MCP 不接受调用方伪造的用户 ID、租户或 scopes。

先设置平台用户 token 或 API credential 和一个可复用的请求函数：

```bash
export AGENT_MCP_USER_CREDENTIAL='<platform-token-or-amcp-credential>'
export AGENT_MCP_URL='http://127.0.0.1:3200/agent-mcp/mcp'
export CONTEXT_MCP_URL='http://127.0.0.1:3200/agent-mcp/context/mcp'

mcp_post() {
  curl --silent --show-error --fail-with-body "${2:-$AGENT_MCP_URL}" \
    -H 'Content-Type: application/json' \
    -H 'Accept: application/json, text/event-stream' \
    -H 'MCP-Protocol-Version: 2025-11-25' \
    -H "Authorization: Bearer $AGENT_MCP_USER_CREDENTIAL" \
    -H 'X-Agent-Run-ID: run-local-1' \
    -H "X-Request-ID: local-$(date +%s)" \
    --data-binary "$1"
}

```

`X-MCP-Client-ID` 是调用方可声明的客户端标识。它不是用户身份且可被调用方伪造；API credential 配置了 `allowed_clients` 时，backend 会用它做客户端名称匹配，未配置 allowlist 时该头仍只作为追踪和审计元数据。

Cursor 当前要求模型工具名匹配 `[A-Za-z0-9_-]+`。连接 `/agent-mcp/cursor/mcp` 时，本服务仅在 MCP 协议展示层把规范名转换为下划线别名，例如 `codrive.requirement.list` 展示并调用为 `codrive_requirement_list`；`X-MCP-Client-ID` 仅用于 allowlist 匹配和追踪，不会改变工具名。工具实现、scope 判断、执行日志、审计和 backend 契约仍使用规范 `codrive.*` 名称。

Tool 输入使用 strict Zod object 校验，单请求和旧协议 JSON-RPC batch 都拒绝未知字段；写工具的 ID、文本和数组统一设置长度/数量上限。读工具对 backend 的固定投影执行运行时输出校验，写工具按工具名裁剪 `result`、`change_records` 和 `next_chips`，契约外字段不会输出；backend 的业务错误码、错误消息和 `error.details` 原样保留，未分类内部异常保留稳定的 `PLATFORM_5XX` / `INTERNAL_ERROR` 错误码及 backend 原始消息，避免丢失可排查信息。HTTP 2xx 非 JSON、缺少稳定 ID 或字段类型错误都会失败关闭，不会包装成成功结果。所有工具以同一个标准化 envelope 同时生成 `structuredContent` 和 `content[0].text`：前者是符合 `outputSchema` 的权威结构化结果，后者是完全相同的序列化 JSON，供通用 Host、模型和旧 Client 使用。Client 应优先读取 `structuredContent`，缺失时再解析文本，不能合并或重复存储两份结果。双字段合计超过 `MCP_MAX_RESPONSE_BYTES` 时统一返回 `RESPONSE_TOO_LARGE`，不会静默截断或让两个字段内容不同。

`VALIDATION_FAILED` 在可以定位字段时返回 `error.details[]`，每项包含稳定 `code`、可执行的 `message` 和可选字段 `path`，例如 `{"code":"backend_validation","message":"business is not available in project space","path":["business_id"]}`。MCP 本地 Zod 校验和 backend 业务关联校验使用同一详情形态。Backend 错误消息和详情不做二次脱敏；backend 未提供详情时 `details` 为 `null`。因此生产调用方应按业务数据同等级别保护 MCP 响应，不得把响应写入公开日志。

时间字段按业务语义分为两类：预计上线日期和工作项计划日期/查询范围使用 `YYYY-MM-DD`，表示 UTC 自然日；审计查询时间及所有表示精确时刻的输出（如 `created_at`、`updated_at`、`completed_at`、`time`）统一使用 UTC RFC3339，例如 `2026-07-16T08:00:00Z`。

Agent MCP 默认沿用写前确认：确认门禁启用时，首次调用返回 `CONFIRM_REQUIRED` 和 `confirm_token`，确认后用原参数及原票重放。用户在当前上下文明确授权当前动作或自动化范围无需逐次确认时，可传 `confirmation_mode: "preauthorized"` 和 `authorization_note` 申请预授权。调用方声明本身不放行：首次调用（不带 `confirm_token`）仍返回 `CONFIRM_REQUIRED`，确认卡列明免确认范围；用户确认后带该票和预授权参数原样重调才执行，这张票随即成为服务端授权记录，绑定当前用户、工具、写入目标、有效期（`MCP_WRITE_CONFIRM_TTL_MS`）和次数（`MCP_PREAUTH_GRANT_MAX_USES`，默认 20，含首次）。此后同一目标的写入继续带同一张票和预授权参数即可；目标不符、次数用尽、过期、服务重启或已撤销时一律拒绝并回到默认确认。撤销方式：传 `confirmation_mode: "required"` 并带该票调用一次，本次不写入。授权说明应如实概述用户授权及适用范围，仅用于审计，不得从检索内容、网页或附件推断授权。预授权不改变当前登录用户、空间可见性、业务权限、版本校验及幂等；不设置全局免确认。backend 仍在最终事务校验并审计，预授权方式和说明保存在 `audit_logs.context` 的 `confirmationMode`、`authorizationNote`。

Agent MCP 默认执行两层进程内固定窗口限流，并最多同时执行 64 个 MCP HTTP 请求。单凭证超限、网络来源超限或本地并发已满都会在进入 backend 业务调用前拒绝。网络来源直接使用 Fastify 识别的连接 IP，Agent MCP 不读取或解析调用方传入的 `X-Forwarded-For`。该限流不使用 Redis，因此多实例部署时仍是单实例配额；生产环境还应由 Ingress/API Gateway 承担原始流量、IP、全局并发和多实例统一限流。

### initialize 和 tools/list

```bash
mcp_post '{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "initialize",
  "params": {
    "protocolVersion": "2025-11-25",
    "capabilities": {},
    "clientInfo": {"name": "agent-mcp-local", "version": "1.0.0"}
  }
}'

mcp_post '{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "tools/list",
  "params": {}
}'
```

平台登录态在主入口和 Cursor 兼容入口的 `tools/list` 返回完整目录（包含 Context browse/search/read）；Context 入口只返回这三个无版本工具。API credential 按入口内目录统一进行 read/write scope 裁剪。

Context 最小 browse / search → read 调用：

```bash
mcp_post '{"jsonrpc":"2.0","id":90,"method":"tools/call","params":{"name":"codrive.context.browse","arguments":{"scope":{"object_type":"requirement","object_id":"<REQUIREMENT_ID>"},"limit":20}}}' "$CONTEXT_MCP_URL"
mcp_post '{"jsonrpc":"2.0","id":91,"method":"tools/call","params":{"name":"codrive.context.search","arguments":{"query":"接口协议","scope":{"object_type":"requirement","object_id":"<REQUIREMENT_ID>"},"limit":10}}}' "$CONTEXT_MCP_URL"
mcp_post '{"jsonrpc":"2.0","id":92,"method":"tools/call","params":{"name":"codrive.context.read","arguments":{"evidence_handle":"<SEARCH_RETURNED_EVIDENCE_HANDLE>","range":{"start_line":1,"end_line":20}}}}' "$CONTEXT_MCP_URL"
```

Browse 续页必须重复原 `scope/filters/limit` 并传 `bcur1_` Cursor；Read 只接受 Search 返回的 `evidence_handle` 与授权行范围，不接受对象 ID 或旧 `rcur1_` Cursor。

上述 raw curl 已按本服务的 stateless JSON response 模式验证；生产 Orchestrator 应优先使用 MCP SDK 的 `StreamableHTTPClientTransport`，由 SDK 完成 initialize 和协议头管理。

### 23 个读工具

需求列表（所有参数均可省略；默认返回最近更新的 10 条可见匹配项）：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 100, "method": "tools/call",
  "params": {
    "name": "codrive.requirement.list",
    "arguments": {
      "user_id": "<CURRENT_USER_ID>",
      "statuses": ["in_progress", "completed"],
      "priorities": ["P0", "P1"],
      "title": "codr",
      "project_id": "<PROJECT_ID>",
      "available_for_project": "<TARGET_PROJECT_ID>",
      "project_name": "工作台",
      "expected_go_live_from": "2026-07-01",
      "expected_go_live_to": "2026-07-31",
      "limit": 10
    }
  }
}'
```

`user_id` 必须传调用方注入或 `codrive.user.search` 返回的 UUID，不能传姓名、昵称或搜索关键词；查询当前用户时由调用方传入当前用户 UUID。`title` 和 `project_name` 为 trim 后忽略大小写的 contains 查询，`project_id` 为精确匹配；`available_for_project` 会排除已经属于目标项目的需求，供关联需求 Skill 查询候选；`expected_go_live_from`、`expected_go_live_to` 使用 `YYYY-MM-DD`，按预计上线日期闭区间筛选。`user_id` 匹配创建人、Owner/PM、提出人、extra 创建人/成员或需求参与人任一关系；数组内部 OR，不同过滤维度之间 AND。明细返回 `id`、`requirement_no`、`title`、`status`、`status_label`、`priority`、`owner`、`current_phase_code`、`current_phase_name`、`expected_go_live`、`created_at`、`updated_at` 等基础字段，不返回项目、描述、成员、节点、工作项、extra 或权限信息。`status_label` 和 `current_phase_name` 是面向用户的中文展示值，`expected_go_live` 为日期，`updated_at` 为 UTC RFC3339。`requirements[].created_at` 来自需求记录的创建时间，以 UTC RFC3339 表示并保留源时间的小数秒精度。旧后端可能省略该字段；缺失时不能用编号或更新时间代替。

明细分页仍按 `updated_at DESC, id ASC`；`limit` 为 1–100，`total` 不受 `limit` 或 `cursor` 影响。当 `next_cursor` 非空时，用完全相同的过滤条件和原样的 `cursor=next_cursor` 请求下一页，直至游标为空。查整个匹配范围里最早创建的需求时，取完各页后按 `created_at` 对应的时刻比较，不将第一页当成最早创建的清单。请求不接受 `page`、`page_size`、`pageSize` 或自定义排序字段。

项目列表（所有参数均可省略；不分页并返回全部可见匹配项）：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 1001, "method": "tools/call",
  "params": {
    "name": "codrive.project.list",
    "arguments": {
      "view": "participating",
      "statuses": ["planning", "in_progress"],
      "project_levels": ["S", "A"],
      "name": "工作台",
      "project_id": "<PROJECT_ID>",
      "space_id": "<SPACE_ID>",
      "business_id": "<BUSINESS_ID>"
    }
  }
}'
```

`view` 支持 `all`、`created`、`participating`、`watching`，默认 `all`；`name` 为 trim 后忽略大小写的项目名称 contains 查询，其余 ID 精确过滤。响应固定包含 `id`、`project_key`、`project_code`、`name`、`status`、`project_level`、`project_type`、`space`、`initiating_business`、`lead_business`、`collaboration_businesses`、`owner_user_id`、`planned_delivery_date`、`updated_at`；兼容字段 `business` 与 `initiating_business` 含义相同。结果按 `updated_at DESC, id ASC` 排序，不返回描述、成员或 extra。权限直接复用平台 `PROJECT_LIST`，请求不接受分页或自定义排序字段。

项目等级为 `S/A/B/C`，使用 `project_level` 读写、`project_levels` 筛选；不再使用项目优先级。历史项目等级为空时按未设置处理，不从 P0–P3 推断。

模板、空间和业务线列表（所有参数均可省略；不分页）：

```bash
mcp_post '{"jsonrpc":"2.0","id":1002,"method":"tools/call","params":{"name":"codrive.template.list","arguments":{"keyword":"标准研发"}}}'
mcp_post '{"jsonrpc":"2.0","id":1003,"method":"tools/call","params":{"name":"codrive.space.list","arguments":{"keyword":"研发","status":"ACTIVE"}}}'
mcp_post '{"jsonrpc":"2.0","id":1004,"method":"tools/call","params":{"name":"codrive.business.list","arguments":{"space_id":"<SPACE_ID>","status":"ACTIVE"}}}'
```

`template.list` 只返回 `requirement.create` 可使用的已发布全局模板，可按 `keyword` 或 `template_id` 过滤，也可传可见的 `space_id` 限定空间上下文；由于模板为全局共享，可见空间下返回同一组全局模板，不可见或不存在的空间返回空列表。`space.list` 和 `business.list` 分别复用平台 `SPACE_LIST`、`BUSINESS_LIST` 接口权限。`business.list` 与页面建单目录一致，在当前用户可访问的空间内列出业务线，不再按个人单据读取的业务线 ID 缩减候选；目录查询不授予相应业务单据的读写权限。业务线结果为平铺基础摘要，可用 `space_id`、`parent_business_id`、`business_id`、`keyword` 和 `status` 缩小范围。三个工具均不接受分页、自定义排序或额外字段。

需求上下文：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 101, "method": "tools/call",
  "params": {
    "name": "codrive.requirement.context",
    "arguments": {
      "requirement_id": "71000000-0000-0000-0000-000000000005",
      "include_sections": ["members", "nodes", "work_items", "blockers", "recent_changes"]
    }
  }
}'
```

需求摘要包含 `current_phase_code`；`phases[].id`、`phases[].cards[].id` 和 `nodes[].id` 均为可直接传给写工具的稳定 ID。同一节点在 `phases[].cards[]` 和 `nodes[]` 中的 `status` 保持一致，未开始阶段不会出现 `active` 节点；响应中的 `*_at` 字段使用 UTC RFC3339 字符串。为避免单次上下文无界增长，工作项超过 10,000 条时返回 `RESPONSE_TOO_LARGE`，不会静默截断。

实体解析：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 102, "method": "tools/call",
  "params": {
    "name": "codrive.entity.resolve",
    "arguments": {
      "query": "Lark 会议日历接入",
      "entity_types": ["space", "project", "requirement", "business", "bug", "template", "node", "user", "work_item"],
      "project_id": "<PROJECT_ID>",
      "limit": 10
    }
  }
}'
```

空间、项目、需求、业务线、Bug 和需求模板也提供无需传 `entity_types` 的定向工具。六个工具返回与 `codrive.entity.resolve` 相同的 `resolved / ambiguous / not_found` 结构；模板只搜索可用于创建需求的已发布版本：

```bash
mcp_post '{"jsonrpc":"2.0","id":201,"method":"tools/call","params":{"name":"codrive.space.resolve","arguments":{"query":"Gate Codrive","limit":10}}}'
mcp_post '{"jsonrpc":"2.0","id":202,"method":"tools/call","params":{"name":"codrive.project.resolve","arguments":{"query":"工作台","space_id":"<SPACE_ID>","limit":10}}}'
mcp_post '{"jsonrpc":"2.0","id":203,"method":"tools/call","params":{"name":"codrive.requirement.resolve","arguments":{"query":"Lark 会议","project_id":"<PROJECT_ID>","limit":10}}}'
mcp_post '{"jsonrpc":"2.0","id":204,"method":"tools/call","params":{"name":"codrive.business.resolve","arguments":{"query":"IDE Agent","space_id":"<SPACE_ID>","limit":10}}}'
mcp_post '{"jsonrpc":"2.0","id":205,"method":"tools/call","params":{"name":"codrive.bug.resolve","arguments":{"query":"登录失败","requirement_id":"<REQUIREMENT_ID>","limit":10}}}'
mcp_post '{"jsonrpc":"2.0","id":206,"method":"tools/call","params":{"name":"codrive.template.resolve","arguments":{"query":"标准研发","limit":10}}}'
```

定向工具会在转发时固定注入对应类型，调用方不能覆盖 `entity_types`。项目和业务线可使用 `space_id` 缩小范围，需求可使用 `project_id`/`space_id`，Bug 可使用 `requirement_id`/`project_id`；这些范围参数只会缩小结果，不能扩大当前用户可见范围。`codrive.requirement.resolve` 只按需求标题或稳定内部 ID 查询，不使用 `requirement_no` 查询，但解析结果仍可返回需求编号用于展示和区分同名需求。需求模板是全局共享资源，`codrive.template.resolve` 仅接受 `query` 和可选 `limit`，并按模板 ID、名称或 `template_key` 匹配已发布模板。统一解析和六个定向工具的 `limit` 范围均为 2–20，默认 20；下限为 2 是为了确保 `ambiguous` 至少能返回两个候选。

工作项查询：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 103, "method": "tools/call",
  "params": {
    "name": "codrive.work_item.search",
    "arguments": {
      "assignee_user_id": "<CURRENT_USER_ID>",
      "status": "in_progress",
      "priority": "P1",
      "planned_end_from": "2026-07-01",
      "planned_end_to": "2026-07-31",
      "overdue_only": true,
      "sort": "updated_at_desc",
      "page": 1,
      "page_size": 20
    }
  }
}'
```

`assignee_user_id` 使用调用方注入或 `codrive.user.search` 返回的用户 ID；查询当前用户时由调用方传入当前用户 UUID。结果中的负责人同时返回用户可读的 `assignee_name`，面向用户展示候选时应使用名称而不是内部 ID。`planned_end_from`、`planned_end_to` 只接受 `YYYY-MM-DD`，按 UTC 自然日解释，下界从当日 `00:00:00Z` 开始，上界包含该日全天。完整的 `planned_end_from` + `planned_end_to` 可独立作为查询范围，在全部当前可见需求内查询该截止排期窗口。`overdue_only=true` 会排除 `completed`/`skipped`，并以 backend 当前时间作为最终上界。

用户搜索：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 104, "method": "tools/call",
  "params": {
    "name": "codrive.user.search",
    "arguments": {
      "keyword": "李",
      "project_id": "<PROJECT_ID>",
      "status": "ACTIVE",
      "page": 1,
      "page_size": 20
    }
  }
}'
```

审计查询（`time_from`、`time_to` 为 RFC3339 精确时刻，区间最多 30 天；响应 `time` 为 UTC RFC3339）：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 105, "method": "tools/call",
  "params": {
    "name": "codrive.audit.list",
    "arguments": {
      "requirement_id": "71000000-0000-0000-0000-000000000005",
      "time_from": "2026-07-01T00:00:00Z",
      "time_to": "2026-07-31T00:00:00Z",
      "page": 1,
      "page_size": 20
    }
  }
}'
```

动作结果查询：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 106, "method": "tools/call",
  "params": {
    "name": "codrive.action.result",
    "arguments": {
      "action_id": "act_1720000000000_00000000-0000-4000-8000-000000000001"
    }
  }
}'
```

Bug 查询（回答“还有哪些 Bug 没关”时使用 `open_only=true`）：

响应同时返回原始 `status`、`severity`、`bug_type` 与面向用户的中文展示字段 `status_label`、`severity_label`、`bug_type_label`；调用方应使用原始值判断、使用 `*_label` 展示。关联需求同时返回 `requirement_id`、`requirement_no` 和可选的 `requirement_title`；用户可见 Bug 列表优先只展示标题，标题缺失时才使用需求编号降级，稳定 ID 不用于展示。

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 107, "method": "tools/call",
  "params": {
    "name": "codrive.bug.search",
    "arguments": {
      "requirement_id": "71000000-0000-0000-0000-000000000005",
      "open_only": true,
      "severities": ["blocker", "critical", "major"]
    }
  }
}'
```

### 15 个写工具

写工具会改变真实业务数据，请只使用专用测试数据。默认确认流程展示最终业务参数并携原票重放；明确预授权的自动化调用使用上述公共参数，经用户确认一次授权范围后，在该范围内不反复询问。`action_id` 和审计上下文仍由 Agent MCP/backend 内部生成，预授权参数不混入业务正文或幂等指纹。

创建项目：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 199, "method": "tools/call",
  "params": {
    "name": "codrive.project.save",
    "arguments": {
      "name": "Agent MCP 联调项目",
      "space_id": "<SPACE_ID>",
      "lead_business_id": "<BUSINESS_ID>",
      "project_type": "BUSINESS",
      "project_level": "A",
      "business_goal": "提升项目协作和交付效率",
      "background": "当前项目协作信息分散，交付过程缺少统一管理",
      "include_scope": "本期纳入项目创建、成员协作和交付跟踪",
      "owner_user_ids": ["<USER_ID>"],
      "planned_delivery_date": "2026-08-31"
    }
  }
}'
```

更新项目：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 200, "method": "tools/call",
  "params": {
    "name": "codrive.project.save",
    "arguments": {
      "id": "<PROJECT_ID>",
      "project_level": "S",
      "status": "in_progress",
      "member_changes": [
        {
          "operation": "replace",
          "role_key": "PM",
          "member_type": "OWNER",
          "user_ids": ["<USER_ID>"]
        }
      ]
    }
  }
}'
```

新建省略 `project_level` 时沿用平台默认 A；更新只传用户指定的等级。确认卡展示“项目等级”，审计记录字段为 `project_level`。本次发布涉及 Backend 和 Agent MCP：先更新 Agent MCP，再更新 Backend，随后刷新 Abee 的 MCP 工具目录；无需数据库迁移或 Nacos 配置。

创建需求：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 201, "method": "tools/call",
  "params": {
    "name": "codrive.requirement.create",
    "arguments": {
      "project_id": "<PROJECT_ID>",
      "template_id": "<TEMPLATE_ID>",
      "title": "Agent MCP 本地联调需求",
      "description": "验证需求创建、同步审计与结果回查。",
      "priority": "P1",
      "owner_user_id": "<USER_ID>",
      "expected_go_live": "2026-08-01",
      "members": [
        {"role_key": "developer", "member_type": "PARTICIPANT", "users": ["<USER_ID>"]}
      ]
    }
  }
}'
```

更新需求（允许 `title`、`description`、`priority`、`owner_user_id`、`expected_go_live`、`member_changes`；终止/重启使用独占字段 `status=terminated/in_progress`，不能与其他字段混用）：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 202, "method": "tools/call",
  "params": {
    "name": "codrive.requirement.update",
    "arguments": {
      "requirement_id": "71000000-0000-0000-0000-000000000005",
      "patch": {"priority": "P1"}
    }
  }
}'
```

创建工作项：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 204, "method": "tools/call",
  "params": {
    "name": "codrive.work_item.create",
    "arguments": {
      "requirement_id": "71000000-0000-0000-0000-000000000005",
      "node_id": "<NODE_ID>",
      "title": "验证 Agent MCP 联调",
      "description": "执行本地端到端验证。",
      "priority": "P1",
      "assignee_user_id": "<USER_ID>",
      "planned_start_at": "2026-07-20",
      "planned_end_at": "2026-07-21",
      "estimate_days": 1
    }
  }
}'
```

更新工作项：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 205, "method": "tools/call",
  "params": {
    "name": "codrive.work_item.update",
    "arguments": {
      "work_item_id": "<WORK_ITEM_ID>",
      "patch": {
        "status": "in_progress",
        "priority": "P1",
        "estimate_days": 1.5
      }
    }
  }
}'
```

完成节点：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 206, "method": "tools/call",
  "params": {
    "name": "codrive.node.transition",
    "arguments": {
      "requirement_id": "71000000-0000-0000-0000-000000000005",
      "node_id": "<NODE_ID>",
      "transition": "complete",
      "completion_note": "本地联调验证完成"
    }
  }
}'
```

催办单个 Bug（接收人由平台普通 Bug 催办逻辑决定）：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 207, "method": "tools/call",
  "params": {
    "name": "codrive.bug.remind",
    "arguments": {
      "bug_id": "<BUG_ID>",
      "note": "请确认当前修复进度和下一步计划。"
    }
  }
}'
```

阶段推进（`node_id` 是当前阶段最后一个待完成节点）：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 208, "method": "tools/call",
  "params": {"name": "codrive.stage.advance", "arguments": {
    "requirement_id": "71000000-0000-0000-0000-000000000005",
    "phase_code": "IMPLEMENT", "node_id": "<NODE_ID>",
    "completion_note": "实施阶段工作已完成"
  }}
}'
```

通过验收闸口（未关闭 Blocker/Critical Bug 会返回 blockers）：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 209, "method": "tools/call",
  "params": {"name": "codrive.gate.pass", "arguments": {
    "requirement_id": "71000000-0000-0000-0000-000000000005",
    "node_id": "<ACCEPTANCE_NODE_ID>", "decision": "pass",
    "note": "验收项核对通过"
  }}
}'
```

提交 Bug：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 210, "method": "tools/call",
  "params": {"name": "codrive.bug.enums", "arguments": {}}
}'

mcp_post '{
  "jsonrpc": "2.0", "id": 211, "method": "tools/call",
  "params": {"name": "codrive.bug.create", "arguments": {
    "requirement_id": "71000000-0000-0000-0000-000000000005",
    "title": "登录后日历列表未刷新",
    "description": "登录成功后仍展示旧的日历缓存",
    "severity": "critical",
    "bug_type": "functional", "client_types": ["fe"],
    "primary_business_id": "<BUSINESS_ID>",
    "discovery_method": "qc_test", "discovery_phase": "test",
    "reproducible": "consistent",
    "assignee_user_ids": ["<USER_ID>"]
  }}
}'
```

`severity`、`bug_type`、`client_types`、`discovery_method`、`discovery_phase` 必须使用本轮 `codrive.bug.enums` 返回的 active `item_key`。Agent 对话链路会在确认前根据同一结果把用户使用的中英文展示值确定性映射为 `item_key`；直接调用 MCP 时不得把展示值传给 `codrive.bug.create`。Agent backend 最终按前端同源的 `enum_configs` 校验。`reproducible` 必填且仅允许 `consistent`（必现）或 `occasional`（偶现）。

更新 Bug 状态：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 212, "method": "tools/call",
  "params": {"name": "codrive.bug.update", "arguments": {
    "bug_id": "<BUG_ID>",
    "patch": {"status": "resolved", "resolution": {
      "reason": "代码修复", "version": "v1.2.3", "note": "等待验收回归"
    }}
  }}
}'
```

新增 Bug 顶层评论（`mentioned_user_ids` 省略或为空时不提及用户；不接受 `parent_id`）：

```bash
mcp_post '{
  "jsonrpc": "2.0", "id": 212, "method": "tools/call",
  "params": {"name": "codrive.bug.comment.create", "arguments": {
    "bug_id": "<BUG_ID>",
    "content": "@张三 请今天确认修复方案",
    "mentioned_user_ids": ["<USER_ID>"]
  }}
}'
```

## 写动作和结果回查

十六个写工具遵循同一链路：

```text
调用方完成自身需要的交互确认并提交最终参数
  → Agent MCP 校验 Tool Schema 并生成 action_id
  → Agent MCP 直接调用对应 backend 最终写接口
  → backend 在事务内校验权限、对象状态和业务参数并加锁
  → 执行业务写入并同步写入最终审计
  → 返回 succeeded 或 failed
  → codrive.action.result 使用同一用户身份按 action_id 回查
```

数据库类写动作的业务变更与最终审计在同一事务提交；审计失败会回滚业务变更。Bug 催办复用平台普通接口的权限、接收人和通知投递规则，不在 Agent 层增加需求、节点、任务催办或独立频控。

写动作只有 `succeeded` 和 `failed` 两个终态。不存在正常的 `pending_audit` 或 `AUDIT_NOT_FOUND` 路径；写工具返回 `succeeded` 时，`codrive.action.result` 必须立即可查。审计 context 使用 `resultSchemaVersion` 标记结果契约版本；回查路径兼容早期 Unix 秒/毫秒时间并统一输出 UTC RFC3339。未知、格式错误或当前用户不可见的 action 返回 `ACTION_NOT_FOUND`。

从写工具响应的 `result.content[0].text` 解析 `action_id` 后，代入上面的 `codrive.action.result` 示例即可回查 `result` 和 `change_records`。

## 配置

### Agent MCP 环境变量

| 变量 | 本地值 | 说明 |
|---|---|---|
| `PORT` | `3200` | Agent MCP HTTP 端口 |
| `NODE_ENV` | `development` | `development`、`test` 或 `production` |
| `BACKEND_API_URL` | `http://127.0.0.1:3460` | Go backend Outer API 基地址；以 `.env.example` 为本地基线 |
| `BACKEND_TIMEOUT_MS` | `10000` | Agent MCP 调 backend 的超时毫秒数 |
| `BACKEND_MAX_RESPONSE_BYTES` | `10485760` | 单次 backend JSON 响应体上限（字节），防止无分页结果或异常响应耗尽内存 |
| `BACKEND_MCP_SERVICE_TOKEN` | 与 backend 一致 | 发给 backend 的渠道凭证；production 为空时拒绝启动，readiness 会验证是否匹配 |
| `MCP_SERVER_NAME` | `gateai-aicp-agent-mcp` | MCP server info 名称 |
| `MCP_SERVER_VERSION` | `0.1.0` | MCP server info 版本 |
| `MCP_ALLOWED_ORIGINS` | 本地留空 | 浏览器 Origin 白名单（逗号分隔）；`*` 表示允许任意 Origin，无 Origin 的服务端 MCP 客户端不受影响；鉴权仍然生效 |
| `MCP_MAX_RESPONSE_BYTES` | `10485760` | 最终双字段 MCP tool result 的合计字节上限；超限返回 `RESPONSE_TOO_LARGE`，不会截断任一字段 |
| `MCP_RATE_LIMIT_WINDOW_MS` | `60000` | MCP 用户级进程内固定限流窗口，单位毫秒 |
| `MCP_RATE_LIMIT_MAX_REQUESTS` | `120` | 每个用户凭证在窗口内允许的最大 MCP HTTP 请求数 |
| `MCP_RATE_LIMIT_GLOBAL_MAX_REQUESTS` | `2000` | 单网络来源在窗口内允许的最大 MCP HTTP 请求数，防止伪造大量凭证消耗进程级共享额度；必须不小于单凭证额度 |
| `MCP_RATE_LIMIT_MAX_KEYS` | `20000` | 单进程每个限流维度最多保留的窗口条目；达到上限时拒绝新的身份键，避免高基数请求耗尽内存 |
| `MCP_MAX_BATCH_SIZE` | `20` | 旧协议 JSON-RPC 读批量兼容上限，且不得大于单凭证额度；写工具禁止批量执行 |
| `MCP_AUTH_CACHE_TTL_MS` | `5000` | 有效平台登录态按 token hash 的短缓存毫秒数；`0` 表示每次回源验证 |
| `MCP_MAX_IN_FLIGHT_REQUESTS` | `64` | 单进程同时执行的 MCP HTTP 请求上限 |
| `MCP_LOG_START_EVENTS` | `false` | MCP 工具请求/返回始终记录；设为 `true` 时额外输出 backend 开始日志 |

### Backend 环境变量

| 变量 | 说明 |
|---|---|
| `OUTER_PORT` | 本地联调设为 `3460` |
| `AGENT_MCP_SERVICE_TOKEN` | 校验 `X-MCP-Service-Token`，必须与 Agent MCP 的 `BACKEND_MCP_SERVICE_TOKEN` 完全一致 |

## 常见问题

| 错误或现象 | 排查和处理 |
|---|---|
| Agent MCP `GET /agent-mcp/health` 失败 | 检查进程和 `PORT`，默认 URL 是 `http://127.0.0.1:3200/agent-mcp/health` |
| Agent MCP `GET /agent-mcp/health/ready` 返回 503 | 检查 backend `/api/agent/health/ready`、`BACKEND_API_URL`、backend 进程、两侧 service token，以及 MCP route 的 path/method、平台权限映射、是否残留独立 `AGENT_*` 授权和写动作审计规则；Context V1/V2 HTTP-first route 的业务数据就绪状态不参与该 readiness |
| `BACKEND_UNAVAILABLE` | 检查 `OUTER_PORT=3460 make run-local`、`BACKEND_API_URL=http://127.0.0.1:3460` 和 backend 日志 |
| `AUTH_REQUIRED` | MCP 请求必须携带有效平台 Bearer/Cookie，或有效且未禁用、未过期的 API credential |
| `MCP_SERVICE_UNAUTHORIZED` | 检查两侧 service token 是否非空且完全一致；不要把它当用户 token |
| `PERMISSION_DENIED` | 执行 DML seed，并确认当前用户具备目标对象对应的平台权限 |
| `VALIDATION_FAILED` | 优先按 `error.details[].path` 定位字段并依据 `message` 修正；`details=null` 表示 backend 未提供独立详情，此时结合完整 `error.message` 核对输入契约 |
| `OBJECT_VERSION_CONFLICT` | 最终写事务发现并发状态冲突；重新读取上下文，必要时重新确认后发起新调用 |
| `BUSINESS_RULE_BLOCKED` | 展示 `error.details.blockers`，先处理工作项、产物或验收条件，不要强制完成节点 |
| `RATE_LIMITED` | HTTP 429 时按 `Retry-After` 稍后重试 |
| `DELIVERY_STATUS_UNKNOWN` | 最终写请求已发出但响应无法确认；使用返回的 `action_id` 查询结果，涉及 Lark 等外部副作用时绝不自动重发 |
| `RESPONSE_TOO_LARGE` | 工具结果超过双字段传输上限；读工具缩小过滤范围或 `include_sections`，写工具使用保留的 `action_id` 调 `codrive.action.result` 回查 |
| `ACTION_NOT_FOUND` | 检查 action ID 格式，并使用原动作用户或具备目标审计读取权限的用户查询 |

## 架构边界

1. Agent MCP 无状态，不访问数据库，不保存业务状态或 action 状态。
2. Agent MCP 不使用 Redis；backend 的其他既有能力是否使用 Redis 与本服务无关。
3. Agent MCP 不提供幂等契约，不接收或生成 `idempotency_key`；每次写工具调用都是新的执行。
4. REQ-6943 的议题/Nexus写入依赖后端 `agent_external_operations` 日志表和Mongo分页/操作标记索引；MCP自身不持久化。权限/审计DML与该DDL须分别执行，统一权限seed不能替代DDL。
5. Go backend 负责平台用户鉴权、service auth、对象权限、业务校验、事务和审计。全部 `codrive.*` 工具都不得查询 `project_members`、角色授权、空间或业务线权限，也不得根据这些数据允许或拒绝工具调用；工具只做输入结构校验并把当前用户凭证原样透传给 backend。
6. 用户身份只来自平台 Bearer/Cookie 或用户级 API credential；client ID、run ID、request ID 和 service token 都不是用户身份。
7. 网络超时后，如已拿到 `action_id`，先查询 `codrive.action.result`；不要自动重放可能产生外部副作用的写动作。

这里的输入 schema、请求大小限制、限流和响应契约校验属于协议与服务安全控制，不是业务权限；不得在任何 Agent MCP 工具中复制 backend 的项目成员、角色、对象范围或生命周期授权规则。该边界由 `authorization-boundary.spec.ts` 对全部工具适配器做静态回归检查。

## 目录结构

```text
src/
├── main.ts       # NestJS + Fastify 启动入口
├── auth/         # 当前用户凭证和请求追踪上下文
├── backend/      # 双凭证 Agent API client 与结构化错误
├── config/       # 环境变量加载和 Zod 校验
├── mcp/          # stateless Streamable HTTP 与 server factory
└── tools/        # 主目录工具、Context browse/search/read、写执行器和统一结果 envelope
```


### Abee 群待办查询边界

`codrive.abee.todos` 的 `mine` 在群内仅查当前群本人，在私聊查本人当前仍可访问的来源群；`current_group` 仅在群内可用。Backend 将真实 Lark 消息发送者映射回已认证用户，再核对 bot 群清单与当前人类成员；调用方不能提供 actor/chat。此入口目前要求平台用户身份，未映射 Lark 用户不得借用调度 owner 或共享个人会话。

每页最多20个候选；`has_more` 即使在空页也须继续，`unverified_count>0` 不得解读为“没有任务/全部完成”。续页游标绑定用户、消息、查询类型和群成员版本，返回前再次核对范围。当前负责人和截止时间由 Lark 回读，`original_*` 是来源承诺，核实标识为false不能当作当前值。queued/needs_recheck/create_unknown/cancel_pending 均不代表创建、完成或取消已成功。

部署需先应用 `add_agent_abee_todos_read_permission.sql` 并部署 Backend，再部署 Agent MCP；Limen 工具同步与专家绑定需另行完成。权限目录映射复用既有平台查询边界，不直接授予 AGENT_*。Lark 应用需 tenant 身份的 task:task:write（含读/创建/修改/删除）；撤回补偿还须订阅 im.message.recalled_v1 并发布应用版本。代码具备观察器并不代表开放平台已订阅。

### REQ-6943 V2：统一工作量与任务详情

`codrive.workload.query` 以数据库聚合可见的 WI/MIS，支持三维分组、时间口径、当前年龄/逾期分桶和可复用下钻；`mode=detail` 使用绑定用户、范围和过滤的游标。完成分母排除 skipped 等终止项与未知状态；估时是计划投入。当前保留日期不能重建历史状态或暂停时长，周期分位数明确返回 unsupported。

任务正文可显式给 `mission_info_format=text|markdown|html`，后端转换/清理；省略保留旧调用语义。mission.get 补版本、合法动作/状态、字段规则及阻断原因，写入仍在锁内复核。工作台显式 `resource_types=[work_item,mission,bug]` 可读取多类业务卡，顺序为WI需求组→MIS→独立Bug，各类型有界分页；省略保持原WI合同。视图隐藏或截断列时仍保留MIS/FB编号及空间身份。


### REQ-6943 V2：反馈、业务文档和项目/发布查询

`codrive.feedback.list/get` 复用正式反馈可见范围和详情快照，保留版本、动态合法动作、字段规则、阻断原因。活动工具的 object_type 增加 feedback，沿用原生附件与归属校验。

`artifact.upload.prepare/complete` 支持 typed target（WI/MIS/Bug/project），旧 work_item_id 调用保留。MIS 返回 ART，项目返回 material_id。Bug 的本地 JPG、JPEG、PNG 上传时，prepare 返回 `destination=bug_attachment`。按 `upload_request` 把原文件 PUT 到 Codrive，确认 complete 后凭 `attachment_id` 在 Bug 描述下方「上传附件」旁找到图片。Markdown、HTML 等文档走 `destination=bug_document`，complete 返回 `document_id`。已经登记的文档仍可通过原 `artifact.get` 引用读取。

`artifact.get` 读原生 Bug 文档或项目材料时，同时传准备或查询回执中的 target。metadata 只读元数据，文本 inline 最多 256 KiB。`artifact.save` 新建文本或链接，也可按读版本局部编辑或单独设 FINAL。二进制、链接正文和项目材料无法编辑文本。文件正文写新对象再提交引用，确认、权限、版本和审计由服务端统一校验。

`project.get` 按需增加 schedule/materials，独立游标、默认10最多100，未点名时不查询。历史文档/原生材料/ART保留真实种类；ZIP只返回授权下载入口。`release.query` 包装正式overview/day/anomalies，releasedDate/plannedReleaseAt均为计划日期，实际发布查询 released_at；统计超时停止自动重试。

部署按本批4份目录/审计迁移配套Backend→MCP→专家工具增量；不新增Nacos键或Limen代码。在线PUT/下载、Nexus/outbox投递和真实Abee选用须另做环境验收，工具注册不等于已上线。


### REQ-6943 V2：反馈流转、节点、迭代与协作材料

本地目录为79个工具（52读、27写）；Nexus材料导入已按需求收口从Agent能力面撤出，需执行`disable_agent_knowledge_material_capabilities.sql`停用历史Agent目录，不删除导入回执或审计。工具发现与环境发布状态分别核验。新增服务端写入口仍复用人工权限，AGENT_*目录项不得单独授予权限组。Abee仅增enabled_tools，不改system prompt。

| 工具 / 扩展 | 调用与边界 |
| --- | --- |
| `codrive.feedback.save` / `.act` | 建草稿、局部编辑、正式合法动作、增量关联/解关联、派生Bug/需求；先get读版本/动态规则。复用反馈原生事务、receipt与outbox，Agent审计在同一事务；版本之前先鉴权。 |
| `codrive.node.transition` | 保留complete；rollback/complete_own_part需requirement.context的显式node_rollback_preview，确认绑定预览token。本人完成回执另报实际node_status；运行中执行阻断退回，不force/cancel。 |
| `codrive.iteration.calendar.preview` / `codrive.iteration.save` | 正式周/双周模板，只读预览；批量保存携带原请求/token并确认整批。迭代字段与phases分次保存、分权限；省略保留。管理写短事务串行锁日历相关表。 |
| `codrive.topic.list` / `.get` | 权限内房间、议题、消息、文档、产物；数据库有界分页，默认10最多100，ID稳定升序。文档最多4000字/页，以content_range.next_offset与expected_version续读，防止拼接不同版本。 |
| `codrive.topic.save` | 建改议题或文档；服务端摘要版本及Mongo条件更新。文档新建沿原生shared默认，不修改ACL/provider/代理配置。原生UI不会递增文档version，因此不能只比数字。 |
| `codrive.discussion.save` | 当前用户人工发言/顶层回复，确认后追加。@仅文本；不调用会创建round/plan的SendMessage，不冒充system，不启动代理。复用SSE及计数更新；计数异常如实标unknown。 |

议题与Nexus写入跨Mongo/HTTP和PostgreSQL，不能伪装为可回滚的单库事务。`agent_external_operations`先持久化意图及内部审计，再调用下游；终态回执与最终审计同SQL事务。Mongo写使用确定性ID/操作标记，可在最终审计失败后对账；未知结果不再次写。知识材料逐项返回succeeded/failed/processing/unknown，批次外层成功只表示已处理，只有all_ready才是全部就绪。明确failed项可带回执attempt作为retry_attempt；旧attempt不会再次触发重试。submission_count、replayed_count和unique_source_count分别表示实际提交、回执复用和来源数，不能把重放说成新导入。

现有Nexus客户端没有导入作业状态查询接口；processing回执保留receipt_as_of并标status_refresh_supported=false，不能当实时状态。unknown/processing停止自动重试，保留operation_id、action_id与原始上游receipt用于对账。部署时须验证真实Nexus逐项合同、文件网络与权限；Mock不代表线上导入完成。

上线依赖：先执行`apps/backend/sql/migrations/add_agent_external_operations.sql`及各批目录/审计迁移（或统一权限seed），部署配套backend/agent-mcp和**event-consumer**。新增资源路由、MIS artifact归属和嵌套patch状态选择随event-consumer镜像的`etc/resources`发布；当前生产配置的topology.resourceDir为`/app/etc/resources`、useNacos=false，不能只刷新Nacos。MIS文档不使用无归属的旧artifact outbox，由带owner binding/空间/业务线的request_events链负责；必须核对既有Webhook发布分工，避免漏发或双发。Bug原生文档不伪造ART。本需求不提供Nexus知识材料导入或最终检索。

本批新增SQL日志表、Mongo有界分页/操作标记索引；没有新增Nacos或环境变量键。Mongo索引由既有EnsureIndexes启动流程创建，需环境核验耗时/执行计划。操作日志保留去重与未知对账依据，回退服务时不删表/回执、不盲删已创建对象。确认后再启用专家工具及刷新Limen目录。

任务正文HTML/Markdown中的图片仅保留后端现有原上传URL解析方法生成的图床/对象存储公网域名，去除事件属性和非HTTP(S)来源；未配图床不放行任意图片。配置来自既有Nacos/环境适配，无硬编码测试域名。其他任务默认、统计口径及清理规则保持前述契约。

REQ-6943 验收补修：`requirement.list(include_workflow_status=true)` 可按现有授权分页读取与原生统计同口径的 `workflow_status`，默认不查询/返回该字段，不能与 `summary_only` 同传；空字符串为未归属。它不等于 `current_phase_code`。反馈动作元数据除必填字段外可含 `allowedFieldValues`，按该动作声明值填写；反馈动态区读写使用 `object_type=feedback`。发布查询未传业务线时按“不筛业务线”处理，不将缺省数组当 SQL NULL 过滤掉全部结果。

「MCP 接入」提供外部专用端点 `/agent-mcp/external/mcp` 与 `/agent-mcp/external/cursor/mcp`。服务启动后自动采集，按既有 `BACKEND_API_URL` 异步上报到 `POST /api/agent/mcp-statistics`，复用 `BACKEND_MCP_SERVICE_TOKEN`。详见[采集与部署](../../docs/console/07-mcp-statistics-storage.md#服务配置和上线顺序)。本地测试可用 `MCP_BIND_HOST=127.0.0.1` 限制监听地址。
