// 工具目录（必须保持字典序：tools.module.ts 的 verifyToolCatalog 按排序逐项比对）。
//
// 2026-08-14 第一波无损合并（对标 Linear save_issue 建/改合一）：
// - bug/requirement/project/work_item 的 .create + .update 合并为 .save，共 -4；
// - space/project/requirement/business/bug/template 六个单类型 .resolve 删除，
//   统一走能力超集 codrive.entity.resolve（同一后端端点、支持 9 种实体），共 -6。
// 工具总数 36 → 26。合并工具在 wire 层仍发旧工具名与旧参数形状，后端零改动。
//
// 2026-08-14 第二波（对标 Linear MCP 调研落地，N1）：
// - codrive.bug.comment.create 泛化为多实体 codrive.comment.save（bug/requirement/project），
//   同时新增 codrive.comment.list（此前只能写、不能读）；旧工具删除，backend 新开
//   /api/agent/comments、/api/agent/comments:search，替代旧的 /api/agent/bugs/:id/comments。
// - 顺带修复了评论读写路径本来就没有对象级可见性校验的口子（EnsureBugReadable /
//   EnsureProjectReadable，backend comment_logic.go），人用与 Agent 两条路径共用同一份校验。
// 工具总数 26 → 27（-1 +2）。
//
// 2026-08-14 第三波（N2）：
// - codrive.bug.enums 泛化为 codrive.enum.list（entity_type 参数化，省略 keys 返回该实体
//   全部启用字段）；backend 新开 /api/agent/enums:search，替代旧的 /api/agent/bug-enums:search；
//   旧工具删除。同时清掉 tool-output-schema.ts 里第一波遗留的 6 个已删 .resolve 工具死条目
//   （同文件同性质改动，顺手清）。
// 工具总数 27（-1 +1，净不变）。
//
// 叠加 test 分支并发新增的 context.v1.browse/read 与 user.me 三个工具（含 Cursor
// 下划线别名支持）后，管理面合计 30 个；主目录 28 个，Context 独立目录 2 个。
//
// 2026-08-17（T17-3）：新增 codrive.bug.batch_create，批量写硬原则——批量意图
// 必须走批量工具，禁止对批量意图循环调用 codrive.bug.save。
// 主目录 28 → 29，管理面合计 31。
//
// 2026-08-17（T18-1.1，与 bodhi 对齐后拍板）：主端点目录包含 Context V1/V2 四个工具。
// 此前 context.v1.browse/read 只挂在 /agent-mcp/context/mcp 这个独立端点上，主目录里
// 刻意不含它们（原 tool-catalog.spec.ts 有一条名为 "keeps Context V1 tools on their own
// catalog" 的断言把这个不变量钉死）。本次有意推翻该不变量，理由：
//   - 三个端点（standard / cursor / context）本来就同进程、同镜像、同守卫链
//     （McpRequestOriginGuard + McpRateLimitGuard + UserTokenGuard），端点分离并不构成
//     任何物理或认证隔离，只是 tools/list 可见范围不同；
//   - 第三方（他人的 claude-code / codex）接入时不应被要求配两个 MCP Endpoint，
//     对标 Linear 等是单端点 + 凭证 scope 分级；
//   - limen 的 codrive_abee 专家已同时绑定两个系统 MCP，"目录隔离防模型混淆"对它早已失效，
//     防混淆改由工具 describe 与 prompt 路由承担（见 T18-1 的内容检索路由小节）。
// 当时 context 端点保留不动（只暴露 V1 两个工具），定位降级为"给外部无主 agent 的受限别名"，
// 性质与既有的 cursor 兼容端点一致——是同一份能力的另一个面，不是"第二个必配入口"。
// 主目录 29 → 31，管理面合计仍为 31（主目录已成为全集）。
//
// 2026-08-17（T21-2，方案 A）：新增 codrive.bug.batch_get——批量导入后按批次号召回整批核对。
// 补 codrive.bug.search 关键词只搜 id/标题/编号、从不搜描述这条已实测钉死的产品限制（T19-3 发现）。
// 数据源是审计记录（幂等重放同一条），不是新表；backend GET /api/agent/bugs/batches/:id。
// 主目录 31 → 32，管理面合计仍为 32。
//
// 2026-08-18（T22-2）：新增 codrive.requirement.batch_create——批量建需求，与 T17 批量建 Bug
// 同一套批量写硬原则（数组入参、一次确认卡、禁止对批量意图循环调用 codrive.requirement.save）。
// batch_defaults.project_id/template_id/business_id 整批唯一不支持行级覆盖；backend POST
// /api/agent/requirements:batch。主目录 32 → 33，管理面合计仍为 33。
//
// 2026-08-19：新增 Context V2 search/read。主目录 33 → 35；Context 受限目录
// 由 V1 两个工具扩展为 V1/V2 共四个工具，管理面去重后合计 35。
// 合并 test 分支同期新增的 codrive.requirement.batch_get 后，主目录与管理面合计均为 36。
//
// 2026-08-25：Context 对外契约取消版本号，四个历史 Tool 收口为 browse/search/read 三个能力：
// - codrive.context.browse 继续转发原目录浏览 API；
// - codrive.context.search/read 继续转发 evidence search/read API；
// - 原对象直读 codrive.context.v1.read 退出目录，Legacy 实现只保留、不注册。
// 主目录与管理面去重后 36 → 35，Context 受限目录 4 → 3。
// 2026-08-27 T120：codrive.comment.save 下线——评论区写入将由"评论区 @abee 回复"专属链路
// 承接，保留通用写工具会出现"在评论区让 abee 写评论"的嵌套怪相。comment.list 读能力保留；
// backend /api/agent/comments 写端点保留给后续 @abee 链路复用。主目录 35 → 34。
// 2026-08-31 F25：新增 codrive.bug.batch_grant——批量建 Bug 的一次性授权。
// 批量建单改造成「主 agent 拆解 → subagent 逐条建」之后，撞上两条限制：subagent 的工具池里
// 没有 ask_user_input（没法自己向用户要确认），而单条确认票绑参数指纹（每条参数都不同，
// 用户建 20 条就要确认 20 次）。本工具把确认与执行拆开：它自己照常过确认门禁，换回一张
// 限次批次票，交给各 subagent 当 confirm_token 用。**它不写库**，但归入 WRITE 目录——
// 它铸的是写授权，归到 read 就等于让 codrive:read 凭据换出批量写权限。主目录 34 → 35。
// 2026-09-02 REQ-2847：新增 codrive.bug.get——按稳定 ID 或 BUG-XXXX 编号直读单条 Bug 的
// 完整内容。补的是一个此前没被发现的读能力空洞：bug.search 的投影只有标题与状态类字段，
// 不含描述正文/复现步骤/期望实际结果/附件，而 context.read 明确不接受对象 ID、对象直读
// 工具 context.v1.read 又已于 2026-08-25 退出目录——三条路都断，Agent 读不到任何一个 Bug
// 的正文。对标 Linear get_issue（"including attachments"）。主目录 36 → 37。
// 2026-09-02 REQ-2847（动态区）：新增 codrive.activity.list / .save /
// .attachment.get，并下线 codrive.comment.list。
// 原因：comment.list 挂的是旧 PostgreSQL /api/comments，而需求/任务/项目/Bug 四类详情页
// 的动态区走的是 MongoDB /api/activity/*。两条写路径互不双写（CreateCommentByEntity 只写
// CommentRepo，createTopLevel 只写 store.InsertComment），迁移脚本又是单向拷贝——旧工具
// 读不到动态区里发的任何新内容，系统事件贴更是完全读不到。
// 同时推翻 T120（comment.save 下线）：写能力照常开放，"在评论区让 abee 写评论"的嵌套
// 由 activity.save 的 describe 提示规避，不做硬拦截。
// 工具形状对齐 Linear：list_comments / save_comment / get_attachment 一一对应；
// delete_comment 我方有意不做，动态区内容的删除只保留 Web 端人工操作。
// 附件走 base64 内联（对标 create_attachment 一步到位），因此不设独立的上传工具。
// 主目录 37 → 39（-1 comment.list，+3 activity）。
// 2026-09-02 REQ-2847（Linear 对标补齐）：新增 codrive.iteration.list 与
// codrive.requirement.artifacts，两者的平台接口（/api/iterations、
// /api/requirements/:id/artifacts）在 master 与 test 上都早已存在，只是没对 Agent 暴露。
// - iteration.list 对标 list_cycles：需求与 Bug 都带 iteration_id，没有它 Agent 只能
//   把那串 ID 当无意义字符串，既没法按迭代过滤也没法建单时指定。
// - requirement.artifacts 对标 list_documents：此前只能靠 context.search 语义撞产物，
//   撞不到就会误判"这个需求没有文档"。只给清单不给正文，正文走 artifact.get。
// 同批评估过的 codrive.requirement.get（对标 get_issue）**有意不做**：
// 它调的 GetRequirement 正是 requirement.context 内部已在用的方法，需求正文一直读得到，
// 新增只会得到一个高度重叠的工具。主目录 39 → 41。
// 2026-09-08 REQ-3560：新增 codrive.artifact.upload.prepare / .complete，对标 Linear 的
// prepare_attachment_upload / create_attachment_from_upload。控制面与数据面分离——文件字节
// 不穿过 MCP，由 Agent 自己 PUT 到预签名地址，MCP 只管参数、权限、确认、审计与状态。
// 两个工具都归 WRITE：prepare 虽然不产生用户可见 Artifact，但它发放的是一枚可写对象存储的
// 临时凭证，归到 read 就等于让 codrive:read 凭据换出写存储的能力（与 bug.batch_grant 同理）。
// 有意不做 Linear 那个 base64 降级入口：我们的客户端（Codex/Cursor/Claude Code）都能发 PUT，
// 多一条链路只会多一套误用面与测试面。主目录 41 → 43。
// 2026-09-10 REQ-3774（子需求 D）：新增 codrive.node.assign——指派/改派需求节点负责人。
// 后端 POST /api/agent/requirements/:id/nodes:assign 早就实现完整（双接受需求编号、
// 需求冻结检查、行锁、节点归属校验、同步审计），审计元数据里的 Tool 字段甚至已经写死
// "codrive.node.assign"——本来就是照着一个工具的规格建的，只是工具壳一直没建出来。
// 归 WRITE：它整体替换节点成员列表，是用户可见写入，必须过确认票。
// 节点用 node_code 指定（节点没有全局编号），工具层读一次 requirement.context 翻成稳定 ID。
// 主目录 43 → 44，写目录 16 → 17。
// 2026-09-10 REQ-3774（子需求 G-1）：新增两个读工具，补的是"先看清楚再动手"的最小集合。
// - codrive.work_item.get：work_item.search 的投影只有标题与状态类字段，读不到描述正文、
//   就绪状态、被谁挡住、终稿产物、审查信息——"这个工作项能不能开工、卡在哪"三条路都断。
//   与 bug.get（REQ-2847）补的是同一类空洞。
// - codrive.workbench.query：人打开 Codrive 第一眼看的就是「我的工作」，Agent 此前完全读不到，
//   连"我手上现在有哪些活"都答不了。board 与 mentions 合成一个工具（目录合并原则），
//   两块内容用 part 分流。**没有 user_id 参数**：「我的」由服务端按登录用户定，
//   让调用方指定"谁的工作台"等于把越权读做成一个入参。
// 同批 codrive.requirement.context 扩参（node + 四个 node_* 分段），不新增工具。
// 主目录 44 → 46，写目录不变。
// 2026-09-10 REQ-3774（子需求 E）：新增 codrive.review.get / codrive.review.act——
// 需求审查（产品地图正式登记的模块）此前对 Agent 是全域空白：系统对 PRD 自动评分、
// 列出问题项，人能逐条应用修复/标记不适用/一键确认/重新审查，Agent 一个都做不了。
// 不是套壳人工接口：人工的五个写入口要求请求体带 cycleId / roundId /
// expectedArtifactId / expectedChecksum 四个乐观锁字段，缺一即 400，而它们每轮都在变、
// 模型绝对猜不出——让它抄只会抄旧的。这两个工具的入参里没有这四个字段，服务端从同一次
// 读里现算。SaveManual（手工改写正文）与信息审查写侧本期不开放（09-10 拍板）。
// 主目录 46 → 48，写目录 17 → 18。
// 2026-09-10 REQ-3774（子需求 F）：新增 codrive.view.query——按人已经保存好的「视图」拉列表。
// 晨会看板就是一个视图：筛选条件、排序、要显示哪些列都存在里面。此前 Agent 读不到任何
// 保存视图，"照着晨会看板过一遍"这种最常见的诉求一步都走不了。
// 只读，不给 Agent 做视图的增删改（PRD 非目标）。同名视图返回候选让用户确认，
// **不静默取第一个**——跑错了视图，返回的数据看起来完全正常，是最难发现的一类错。
// 主目录 48 → 49，写目录不变。
// 2026-09-10 REQ-3774（子需求 G-2）：新增 codrive.task.search / codrive.schedule.query。
// - task.search：某个工作项下跑过哪些任务、成没成。列表**不带 error_message**，
//   单条查询才带——列表里给报错正文，一屏几十条失败任务就能把上下文吃光。
//   prompt / 输入载荷 / 生成产物正文一律不外泄。
// - schedule.query：平台里"谁在什么时候做什么"有三个问法（我的节点日历 / 某需求的节点排期 /
//   某人的占用日期），三套返回体意味着三套字段名要记，记错了不报错只答错。用 scope 分流成一个。
// 同批四处扩参不新增工具：requirement.context 的 extended 分段、enum.list 的 tags、
// iteration.list 的 include_phases。
// 主目录 49 → 51，写目录不变。
// 2026-09-20：下架 codrive.bug.batch_create 与 codrive.requirement.batch_create。
// 这两个工具是 T17/T22 的「一次调用建整批」形态——模型一次生成 N 条完整记录的大 JSON，
// 实测单次 491,370 token，撞过网关限流、中途失败整批重来。F25 起改为
// 「codrive.bug.batch_grant 一次授权换批次票 → subagent 逐条 codrive.bug.save / requirement.save」，
// abee 专家 2026-08-31 就已把这两个工具移出白名单（见 abee-expert 的 bug-batch-import /
// requirement-batch-create 两份 SKILL.md，里面还专门写了「不要改用 batch_create 顶上」）。
// 2026-09-20 实测新路径：10 条 Bug 两段合计约 2 分钟、$0.043，绝大部分 token 走缓存命中。
// 目录里留着一个谁都不用的写工具，只会多一份「模型选错」的风险和一处将来会漂移的维护点。
//
// **只下架 MCP 工具，后端 /api/agent/bugs:batch 与 requirements:batch 端点保留不动**：
// 历史批次的幂等重放与审计记录挂在那条链上，codrive.bug.batch_get /
// codrive.requirement.batch_get 仍要按 import_batch_id 召回它们。
// 主目录 51 → 49，写目录 -2（本分支基线与 test 不同，数字按本分支实际）。
// 2026-09-24 REQ-5209：新增 codrive.image.upload——把内联 base64 图片落图床、换回可直接写进
// 富文本 <img src> 的公网 URL。补的是一条此前完全不存在的路：前端物料上传是 multipart +
// 浏览器会话（MCP 复用不了），artifact.upload.* 明确拒绝 Bug 工作项且要模型自己发 PUT
// （Abee 沙箱无外网做不到、产出也是附件而非可内嵌地址），Lark 附件则只进 limen 沙箱不落我方存储。
// 归入 WRITE 目录：它确实写存储，codrive:read 凭据不该换出上传能力。但**不走 AgentWriteExecutor**
// （不发确认卡、不生成 action_id），理由与 artifact.upload.prepare 同源——不产生用户可见对象，
// 每贴一张图弹一次确认会把说明问题变成一场问答；真正的写入是随后那次 bug/requirement.save。
// 主目录 52 → 53。
// 2026-09-15：新增 codrive.lark.document.blocks——分页读取飞书新版文档全部块
//（Open API GET /docx/v1/documents/:id/blocks）。REQ-5237 搬入后主目录 53 → 54。
// 2026-09-16：新增 codrive.lark.spreadsheet.sheets——获取飞书电子表格全部工作表
//（Open API GET /sheets/v3/spreadsheets/:token/sheets/query）。REQ-5237 搬入后 54 → 55。
// 2026-09-16：新增 codrive.lark.spreadsheet.values——读取飞书电子表格单个范围
//（Open API GET /sheets/v2/spreadsheets/:token/values/:range）。REQ-5237 搬入后 55 → 56。
// 2026-09-16：新增 codrive.lark.bitable.records——查询飞书多维表格记录
//（Open API POST /bitable/v1/apps/:app_token/tables/:table_id/records/search）。REQ-5237 搬入后 56 → 57。
// 2026-09-16：新增 codrive.lark.wiki.node——获取飞书知识库节点信息
//（Open API GET /wiki/v2/spaces/get_node）。REQ-5237 搬入后 57 → 58；新增按日期读取当前群已发布日报后 58 → 59。
// 2026-10-21 用例管理（§8）：新增 codrive.case_set.save / .get、codrive.case_write_request.get、
// codrive.case_field_rule.list 四个工具（save 为写，经确认卡；幂等靠 request_id，可按它回查）。
// 这组工具按会话 case_capabilities.enabled 放量过滤（两种认证模式同口径），
// 见 mcp-server.factory.ts 的 filterToolsForRequest。主目录 60 → 64，写目录 18 → 19。
export const AGENT_MCP_WRITE_TOOL_NAMES = [
  'codrive.activity.save',
  'codrive.artifact.save',
  'codrive.artifact.upload.complete',
  'codrive.artifact.upload.prepare',
  'codrive.bug.batch_grant',
  'codrive.bug.remind',
  'codrive.bug.save',
  'codrive.case_markdown.import',
  'codrive.case_review.act',
  'codrive.case_set.act',
  'codrive.case_set.save',
  'codrive.discussion.save',
  'codrive.feedback.act',
  'codrive.feedback.save',
  'codrive.gate.pass',
  'codrive.image.upload',
  'codrive.iteration.save',
  'codrive.lark_chat.save',
  'codrive.mission.act',
  'codrive.mission.delete',
  'codrive.mission.save',
  'codrive.node.assign',
  'codrive.node.transition',
  'codrive.project.requirements.link',
  'codrive.project.save',
  'codrive.requirement.save',
  'codrive.review.act',
  'codrive.stage.advance',
  'codrive.topic.save',
  'codrive.work_item.delete',
  'codrive.work_item.save',
] as const;

export const AGENT_MCP_CONTEXT_TOOL_NAMES = [
  'codrive.context.browse',
  'codrive.context.read',
  'codrive.context.search',
] as const;

/**
 * 用例管理工具（2026-10-21，§4.0-5）：按会话 case_capabilities.enabled 放量，
 * enabled=false 或缺失时两种认证模式都不暴露这四个工具。
 */
export const AGENT_MCP_CASE_TOOL_NAMES = [
  'codrive.case_field_rule.list',
  'codrive.case_markdown.import',
  'codrive.case_review.act',
  'codrive.case_review.query',
  'codrive.case_set.act',
  'codrive.case_set.get',
  'codrive.case_set.list',
  'codrive.case_set.save',
  'codrive.case_write_request.get',
] as const;

export const AGENT_MCP_TOOL_NAMES = [
  'codrive.abee.daily.submit',
  'codrive.abee.daily_summaries',
  'codrive.abee.todos',
  'codrive.action.result',
  'codrive.activity.attachment.get',
  'codrive.activity.list',
  'codrive.activity.save',
  'codrive.artifact.get',
  'codrive.artifact.save',
  'codrive.artifact.upload.complete',
  'codrive.artifact.upload.prepare',
  'codrive.audit.list',
  'codrive.bug.batch_get',
  'codrive.bug.batch_grant',
  'codrive.bug.get',
  'codrive.bug.remind',
  'codrive.bug.remind_candidates',
  'codrive.bug.save',
  'codrive.bug.search',
  'codrive.business.list',
  'codrive.case_field_rule.list',
  'codrive.case_markdown.import',
  'codrive.case_review.act',
  'codrive.case_review.query',
  'codrive.case_set.act',
  'codrive.case_set.get',
  'codrive.case_set.list',
  'codrive.case_set.save',
  'codrive.case_write_request.get',
  'codrive.context.browse',
  'codrive.context.read',
  'codrive.context.search',
  'codrive.discussion.save',
  'codrive.entity.resolve',
  'codrive.enum.list',
  'codrive.feedback.act',
  'codrive.feedback.get',
  'codrive.feedback.list',
  'codrive.feedback.save',
  'codrive.gate.pass',
  'codrive.image.upload',
  'codrive.iteration.calendar.preview',
  'codrive.iteration.list',
  'codrive.iteration.save',
  'codrive.lark.bitable.records',
  'codrive.lark.document.blocks',
  'codrive.lark.spreadsheet.sheets',
  'codrive.lark.spreadsheet.values',
  'codrive.lark.wiki.node',
  'codrive.lark_chat.get',
  'codrive.lark_chat.save',
  'codrive.mission.act',
  'codrive.mission.delete',
  'codrive.mission.get',
  'codrive.mission.list',
  'codrive.mission.save',
  'codrive.node.assign',
  'codrive.node.transition',
  'codrive.project.get',
  'codrive.project.list',
  'codrive.project.requirements.link',
  'codrive.project.save',
  'codrive.release.query',
  'codrive.requirement.artifacts',
  'codrive.requirement.batch_get',
  'codrive.requirement.context',
  'codrive.requirement.list',
  'codrive.requirement.save',
  'codrive.requirement_node.search',
  'codrive.review.act',
  'codrive.review.get',
  'codrive.schedule.query',
  'codrive.space.list',
  'codrive.stage.advance',
  'codrive.task.search',
  'codrive.template.list',
  'codrive.topic.get',
  'codrive.topic.list',
  'codrive.topic.save',
  'codrive.user.me',
  'codrive.user.search',
  'codrive.view.query',
  'codrive.work_item.delete',
  'codrive.work_item.get',
  'codrive.work_item.save',
  'codrive.work_item.search',
  'codrive.workbench.query',
  'codrive.workload.query',
] as const;

function cursorAlias(name: string): string {
  return name.replaceAll('.', '_');
}

const WRITE_TOOL_NAMES: ReadonlySet<string> = new Set([
  ...AGENT_MCP_WRITE_TOOL_NAMES,
  ...AGENT_MCP_WRITE_TOOL_NAMES.map(cursorAlias),
]);

const CONTEXT_TOOL_NAMES: ReadonlySet<string> = new Set([
  ...AGENT_MCP_CONTEXT_TOOL_NAMES,
  ...AGENT_MCP_CONTEXT_TOOL_NAMES.map(cursorAlias),
]);

const CASE_TOOL_NAMES: ReadonlySet<string> = new Set([
  ...AGENT_MCP_CASE_TOOL_NAMES,
  ...AGENT_MCP_CASE_TOOL_NAMES.map(cursorAlias),
]);

export function isAgentMcpWriteTool(name: unknown): boolean {
  return typeof name === 'string' && WRITE_TOOL_NAMES.has(name);
}

export function isAgentMcpContextTool(name: unknown): boolean {
  return typeof name === 'string' && CONTEXT_TOOL_NAMES.has(name);
}

export function isAgentMcpCaseTool(name: unknown): boolean {
  return typeof name === 'string' && CASE_TOOL_NAMES.has(name);
}
