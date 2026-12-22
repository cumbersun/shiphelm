BEGIN;

-- Agent MCP reuses the platform permission and audit tables. This file only
-- seeds configuration rows and intentionally contains no schema mutation.
-- Retire legacy private routes and any inherited grants.
UPDATE public.permission_group_items pgi
SET deleted_at = now(),
    updated_at = now()
WHERE pgi.deleted_at IS NULL
  AND pgi.permission_item_id IN (
      SELECT pi.id
      FROM public.permission_items pi
      WHERE pi.item_key IN (
          'AGENT_ACTION_PRECHECK',
          'AGENT_WORK_ITEM_ASSIGN_BATCH',
          'AGENT_NOTIFY_URGE',
          'AGENT_WORK_ITEM_URGE_CANDIDATES',
          'AGENT_BUG_COMMENT_CREATE',
          'AGENT_BUG_ENUM_LIST'
      )
  );

UPDATE public.permission_items
SET deleted_at = now(),
    updated_at = now()
WHERE item_key IN (
    'AGENT_ACTION_PRECHECK',
    'AGENT_WORK_ITEM_ASSIGN_BATCH',
    'AGENT_NOTIFY_URGE',
    'AGENT_WORK_ITEM_URGE_CANDIDATES',
    'AGENT_BUG_COMMENT_CREATE',
    'AGENT_BUG_ENUM_LIST'
)
  AND deleted_at IS NULL;

-- 2026-08-14 N1：codrive.bug.comment.create 泛化为多实体的 codrive.comment.save/list
-- （bug/requirement/project），旧的 Bug 专属评论创建路由退役。
-- 2026-08-14 N2：codrive.bug.enums 泛化为多实体的 codrive.enum.list，旧的 Bug 专属
-- bug-enums:search 路由退役（这条本身是只读端点，不在 audit_rules 里，无需在下面这段处理）。
UPDATE public.audit_rules
SET enabled = false,
    updated_at = now()
WHERE action_type IN (
    'AGENT_ACTION_PRECHECK',
    'AGENT_WORK_ITEM_ASSIGN_BATCH',
    'AGENT_NOTIFY_URGE',
    'AGENT_BUG_COMMENT_CREATE'
)
  AND enabled = true;

WITH desired_permissions
    (item_key, name, api_path, http_method, resource_type, operation_type, description) AS (
    VALUES
	('AGENT_ARTIFACT_GET', 'Agent 查询产物', '/api/agent/artifacts/*', 'GET', 'ARTIFACT', 'READ', 'Agent MCP 查询 Artifact 元数据、内联文本或临时下载地址'),
	('AGENT_ARTIFACT_UPLOAD_PREPARE', 'Agent 准备产物上传', '/api/agent/work-items/*/artifact-uploads:prepare', 'POST', 'ARTIFACT', 'WRITE', 'Agent MCP 申请预签名直传地址，只建 DRAFT 不产生用户可见 Artifact（REQ-3560）'),
	('AGENT_ARTIFACT_UPLOAD_COMPLETE', 'Agent 完成产物上传', '/api/agent/artifact-uploads/*:complete', 'POST', 'ARTIFACT', 'WRITE', 'Agent MCP 确认直传完成并登记为正式 Artifact，走确认卡与同步审计（REQ-3560）'),
	('AGENT_CONTEXT_V1_BROWSE', 'Agent 浏览上下文目录', '/api/agent/context/v1/browse', 'POST', 'CONTEXT', 'READ', 'Context V1 HTTP 目录浏览'),
	('AGENT_CONTEXT_V1_READ', 'Agent 读取上下文正文', '/api/agent/context/v1/read', 'POST', 'CONTEXT', 'READ', 'Context V1 HTTP PostgreSQL 文本读取'),
	('AGENT_CONTEXT_V2_SEARCH', 'Agent 检索上下文证据', '/api/agent/context/v2/search', 'POST', 'CONTEXT', 'READ', 'Context V2 多来源正文检索'),
	('AGENT_CONTEXT_V2_READ', 'Agent 读取上下文证据', '/api/agent/context/v2/read', 'POST', 'CONTEXT', 'READ', 'Context V2 evidence handle 范围读取'),
    ('AGENT_REQUIREMENT_CONTEXT', 'Agent 查询需求上下文', '/api/agent/requirements/*/context', 'GET', 'REQUIREMENT', 'READ', 'Agent MCP 需求上下文'),
    ('AGENT_REQUIREMENT_LIST', 'Agent 查询需求列表', '/api/agent/requirements:search', 'POST', 'REQUIREMENT', 'READ', 'Agent MCP 需求列表查询'),
    ('AGENT_REQUIREMENT_BATCH_GET', 'Agent 查询需求批次', '/api/agent/requirements/batches/*', 'GET', 'REQUIREMENT', 'READ', 'Agent MCP 查询批量需求创建结果'),
('AGENT_MISSION_UPLOAD_PREPARE','Agent mission 文档prepare','/api/agent/missions/*/artifact-uploads:prepare','POST','MISSION','WRITE','复用原生文档上传权限与固化归属'),
('AGENT_MISSION_UPLOAD_COMPLETE','Agent mission 文档complete','/api/agent/missions/*/artifact-uploads/*:complete','POST','MISSION','WRITE','复用原生文档上传权限与固化归属'),
('AGENT_BUG_UPLOAD_PREPARE','Agent bug 文档prepare','/api/agent/bugs/*/artifact-uploads:prepare','POST','BUG','WRITE','复用原生文档上传权限与固化归属'),
('AGENT_BUG_UPLOAD_COMPLETE','Agent bug 文档complete','/api/agent/bugs/*/artifact-uploads/*:complete','POST','BUG','WRITE','复用原生文档上传权限与固化归属'),
('AGENT_PROJECT_UPLOAD_PREPARE','Agent project 文档prepare','/api/agent/projects/*/artifact-uploads:prepare','POST','PROJECT','WRITE','复用原生文档上传权限与固化归属'),
('AGENT_PROJECT_UPLOAD_COMPLETE','Agent project 文档complete','/api/agent/projects/*/artifact-uploads/*:complete','POST','PROJECT','WRITE','复用原生文档上传权限与固化归属'),
 ('AGENT_FEEDBACK_GET','Agent 读取反馈单','/api/agent/feedbacks/*','GET','FEEDBACK','READ','复用反馈单详情权限和动态规则'),
 ('AGENT_FEEDBACK_LIST','Agent 查询反馈单','/api/agent/feedbacks:search','POST','FEEDBACK','READ','复用正式反馈查询空间和业务线权限'),
 ('AGENT_RELEASE_QUERY','Agent 查询发布看板','/api/agent/releases:query','POST','RELEASE','READ','复用发布看板授权范围与日历口径'),
 ('AGENT_WORKLOAD_QUERY','Agent 统一工作量查询','/api/agent/workload:query','POST','WORKLOAD','READ','WI/MIS权限内聚合与下钻，复用查询权限'),
 ('AGENT_MISSION_LIST','Agent 查询独立任务及统计','/api/agent/missions:search','POST','MISSION','READ','复用统一任务查询权限，统计不扩大可见范围'),
 ('AGENT_MISSION_GET','Agent 读取独立任务','/api/agent/missions/*','GET','MISSION','READ','复用任务详情权限'),
 ('AGENT_MISSION_CREATE','Agent 创建独立任务','/api/agent/missions','POST','MISSION','WRITE','复用人工任务创建权限'),
 ('AGENT_MISSION_UPDATE','Agent 更新独立任务','/api/agent/missions/*','PATCH','MISSION','WRITE','复用人工任务编辑权限'),
 ('AGENT_MISSION_DELETE','Agent 删除独立任务','/api/agent/missions/*','DELETE','MISSION','WRITE','复用人工任务删除权限'),
    ('AGENT_PROJECT_LIST', 'Agent 查询项目列表', '/api/agent/projects:search', 'POST', 'PROJECT', 'READ', 'Agent MCP 项目列表查询'),
    ('AGENT_PROJECT_CREATE', 'Agent 创建项目', '/api/agent/projects', 'POST', 'PROJECT', 'CREATE', 'Agent MCP 创建项目'),
    ('AGENT_PROJECT_UPDATE', 'Agent 更新项目', '/api/agent/projects/*', 'PATCH', 'PROJECT', 'UPDATE', 'Agent MCP 更新项目'),
    ('AGENT_PROJECT_REQUIREMENTS_LINK', 'Agent 关联项目需求', '/api/agent/projects/*/requirements:link', 'POST', 'PROJECT', 'UPDATE', 'Agent MCP 批量关联已有需求到项目'),
    -- MCP 周审查第三轮 P2：项目正文/标签/关联项目此前只有人工侧读得到。只读，
    -- 运行时授权单向映射到人工侧 GET /api/projects/:id（见 pkg/agentmcp/permissions.go）。
    ('AGENT_MISSION_RESULT', 'Agent 保存验收结果', '/api/agent/missions/*/acceptance/result', 'POST', 'MISSION', 'WRITE', '复用验收结果权限及领域版本幂等规则'),
    ('AGENT_MISSION_ACTION', 'Agent 执行验收任务动作', '/api/agent/missions/*/acceptance/actions', 'POST', 'MISSION', 'WRITE', '复用 Mission 动作权限及原因和当前人员校验'),
    ('AGENT_PROJECT_GET', 'Agent 读取项目详情', '/api/agent/projects/*', 'GET', 'PROJECT', 'READ', 'Agent MCP 直读单个项目的正文、标签与关联项目'),
    -- MCP 周审查第三轮 P1：需求/项目的飞书协作群。写侧有**外部副作用**（真的建群、拉人、
    -- 解绑），运行时授权单向映射到人工侧 /api/lark-chats（见 pkg/agentmcp/permissions.go）。
    ('AGENT_LARK_CHAT_GET', 'Agent 读取协作群绑定', '/api/agent/lark-chats', 'GET', 'REQUIREMENT', 'READ', 'Agent MCP 查需求/项目绑了哪个飞书协作群'),
    ('AGENT_ABEE_DAILY_SUMMARIES_GET', 'Agent 读取群日报', '/api/agent/abee-daily-summaries', 'GET', 'LARK_CHAT', 'READ', 'Agent MCP 按日期范围读取当前 Lark 群已发布日报'),
    ('AGENT_ABEE_TODOS_GET', 'Agent 读取群待办', '/api/agent/abee-todos', 'GET', 'LARK_CHAT', 'READ', 'Agent MCP 按可信 Lark 上下文读取当前群或本人群待办'),
    ('AGENT_LARK_CHAT_SAVE', 'Agent 维护协作群绑定', '/api/agent/lark-chats', 'POST', 'REQUIREMENT', 'UPDATE', 'Agent MCP 为需求/项目建群、绑定现有群、换绑或解绑'),
    ('AGENT_TEMPLATE_LIST', 'Agent 查询模板列表', '/api/agent/templates:search', 'POST', 'TEMPLATE', 'READ', 'Agent MCP 已发布需求模板列表查询'),
    ('AGENT_SPACE_LIST', 'Agent 查询空间列表', '/api/agent/spaces:search', 'POST', 'SPACE', 'READ', 'Agent MCP 空间列表查询'),
    ('AGENT_BUSINESS_LIST', 'Agent 查询业务线列表', '/api/agent/businesses:search', 'POST', 'BUSINESS', 'READ', 'Agent MCP 业务线列表查询'),
    ('AGENT_ENTITY_RESOLVE', 'Agent 解析实体', '/api/agent/entities:resolve', 'POST', 'REQUIREMENT', 'READ', 'Agent MCP 实体解析'),
    ('AGENT_USER_SEARCH', 'Agent 搜索用户', '/api/agent/users:search', 'POST', 'USER', 'READ', 'Agent MCP 用户搜索'),
    ('AGENT_REQUIREMENT_NODE_SEARCH', 'Agent 查询需求节点', '/api/agent/requirement-nodes:search', 'POST', 'NODE', 'READ', 'Agent MCP 需求节点查询'),
    ('AGENT_WORK_ITEM_SEARCH', 'Agent 搜索工作项', '/api/agent/work-items:search', 'POST', 'WORK_ITEM', 'READ', 'Agent MCP 工作项搜索'),
    ('AGENT_AUDIT_LIST', 'Agent 查询审计记录', '/api/agent/audit-logs:search', 'POST', 'AUDIT_LOG', 'READ', 'Agent MCP 审计记录查询'),
    ('AGENT_ENUM_LIST', 'Agent 查询实体枚举', '/api/agent/enums:search', 'POST', 'ENUM', 'READ', 'Agent MCP 查询任意实体当前启用枚举（原 Bug 专属 bug-enums:search 泛化）'),
    ('AGENT_ITERATION_LIST', 'Agent 查询迭代', '/api/agent/iterations:search', 'POST', 'ITERATION', 'READ', 'Agent MCP 查询迭代清单，供按迭代过滤与建单时指定（REQ-2847）'),
    ('AGENT_REQUIREMENT_ARTIFACT_LIST', 'Agent 查询需求产物', '/api/agent/requirement-artifacts:search', 'POST', 'REQUIREMENT', 'READ', 'Agent MCP 查询需求下的产物清单，仅元信息不含正文（REQ-2847）'),
    ('AGENT_LARK_DOCUMENT_BLOCKS', 'Agent 读取飞书文档块', '/api/agent/lark-document-blocks:search', 'POST', 'LARK_DOCUMENT', 'READ', 'Agent MCP 分页读取飞书新版文档全部块（docx document blocks）'),
    ('AGENT_LARK_SPREADSHEET_SHEETS', 'Agent 读取飞书电子表格工作表', '/api/agent/lark-spreadsheet-sheets:search', 'POST', 'LARK_SPREADSHEET', 'READ', 'Agent MCP 获取飞书电子表格下全部工作表（sheets v3 spreadsheet sheet query）'),
    ('AGENT_LARK_SPREADSHEET_VALUES', 'Agent 读取飞书电子表格单元格范围', '/api/agent/lark-spreadsheet-values:search', 'POST', 'LARK_SPREADSHEET', 'READ', 'Agent MCP 读取飞书电子表格单个范围的值（sheets v2 values）'),
    ('AGENT_LARK_BITABLE_RECORDS', 'Agent 查询飞书多维表格记录', '/api/agent/lark-bitable-records:search', 'POST', 'LARK_BITABLE', 'READ', 'Agent MCP 查询飞书多维表格数据表记录（bitable v1 records search）'),
    ('AGENT_LARK_WIKI_NODES', 'Agent 获取飞书知识库节点', '/api/agent/lark-wiki-nodes:get', 'POST', 'LARK_WIKI', 'READ', 'Agent MCP 获取飞书知识库节点信息（wiki v2 spaces get_node）'),
    ('AGENT_BUG_SEARCH', 'Agent 查询 Bug', '/api/agent/bugs:search', 'POST', 'BUG', 'READ', 'Agent MCP Bug 查询'),
    ('AGENT_BUG_BATCH_GET', 'Agent 查询 Bug 批次', '/api/agent/bugs/batches/*', 'GET', 'BUG', 'READ', 'Agent MCP 查询批量 Bug 创建结果'),
    ('AGENT_BUG_GET', 'Agent 读取 Bug 详情', '/api/agent/bugs/*', 'GET', 'BUG', 'READ', 'Agent MCP 按稳定 ID 或 BUG-XXXX 编号读取单条 Bug 完整内容（REQ-2847，补 bug:search 读不到描述正文的缺口）'),
    ('AGENT_BUG_REMIND_CANDIDATES', 'Agent 查询待催办 Bug', '/api/agent/bugs/remind-candidates:search', 'POST', 'BUG', 'READ', 'Agent MCP 查询指定需求下的待催办 Bug'),
    ('AGENT_BUG_CREATE', 'Agent 创建 Bug', '/api/agent/bugs', 'POST', 'BUG', 'CREATE', 'Agent MCP 创建 Bug'),
    ('AGENT_BUG_BATCH_CREATE', 'Agent 批量创建 Bug', '/api/agent/bugs:batch', 'POST', 'BUG', 'CREATE', 'Agent MCP 批量创建 Bug（T17，数组入参一次落库）'),
    ('AGENT_COMMENT_LIST', 'Agent 查询评论', '/api/agent/comments:search', 'POST', 'COMMENT', 'READ', 'Agent MCP 查询 Bug/需求/项目顶层评论'),
    ('AGENT_ACTIVITY_LIST', 'Agent 读取动态区', '/api/agent/activity:list', 'POST', 'ACTIVITY', 'READ', 'Agent MCP 读取需求/任务/项目/Bug 动态区时间线与回复（REQ-2847）'),
    ('AGENT_ACTIVITY_ATTACHMENT_GET', 'Agent 读取动态区附件', '/api/agent/activity/attachments/*/download-url', 'GET', 'ACTIVITY', 'READ', 'Agent MCP 换取动态区附件签名下载地址（REQ-2847）'),
    ('AGENT_ACTIVITY_SAVE', 'Agent 写动态区', '/api/agent/activity/items', 'POST', 'ACTIVITY', 'CREATE', 'Agent MCP 建/改动态区评论、话题与回复，含内联附件（REQ-2847）'),
    ('AGENT_IMAGE_UPLOAD', 'Agent 上传图片', '/api/agent/images:upload', 'POST', 'IMAGE', 'WRITE', 'Agent MCP 上传富文本图片；复用既有项目物料上传权限，不独立授权'),
    ('AGENT_COMMENT_SAVE', 'Agent 创建评论', '/api/agent/comments', 'POST', 'COMMENT', 'CREATE', 'Agent MCP 创建 Bug/需求/项目顶层评论'),
    ('AGENT_BUG_UPDATE', 'Agent 更新 Bug', '/api/agent/bugs/*', 'PATCH', 'BUG', 'UPDATE', 'Agent MCP 更新 Bug 状态'),
    ('AGENT_BUG_REMIND', 'Agent 催办 Bug', '/api/agent/bugs/*/remind', 'POST', 'BUG', 'CREATE', 'Agent MCP 催办单个 Bug'),
    ('AGENT_REQUIREMENT_CREATE', 'Agent 创建需求', '/api/agent/requirements', 'POST', 'REQUIREMENT', 'CREATE', 'Agent MCP 创建需求'),
    ('AGENT_REQUIREMENT_BATCH_CREATE', 'Agent 批量创建需求', '/api/agent/requirements:batch', 'POST', 'REQUIREMENT', 'CREATE', 'Agent MCP 批量创建需求'),
    ('AGENT_REQUIREMENT_DELETE','Agent 删除需求','/api/agent/requirements/*','DELETE','REQUIREMENT','DELETE','复用原生需求权限及对象检查'),
    ('AGENT_REQUIREMENT_SWITCH_TYPE','Agent 切换需求类型','/api/agent/requirements/*/type-switch','POST','REQUIREMENT','UPDATE','复用原生需求权限及对象检查'),
    ('AGENT_REQUIREMENT_SWITCH_PREVIEW','Agent 预览需求类型切换','/api/agent/requirements/*/type-switch/preview','GET','REQUIREMENT','READ','复用原生需求权限及对象检查'),
('AGENT_BUG_DELETE','Agent Bug删除','/api/agent/bugs/*','DELETE','BUG','DELETE','复用原生删除权限与版本检查'),
('AGENT_BUG_DELETE_PREVIEW','Agent Bug删除预览','/api/agent/bugs/*/delete-preview','GET','BUG','READ','复用原生删除权限与版本检查'),
('AGENT_PROJECT_DELETE','Agent 项目删除','/api/agent/projects/*','DELETE','PROJECT','DELETE','复用原生删除权限与版本检查'),
('AGENT_REQUIREMENT_DOCUMENT_REMOVE','Agent 需求文档移除','/api/agent/requirements/*/documents/*/remove','POST','DOCUMENT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_REQUIREMENT_DOCUMENT_REMOVE_PREVIEW','Agent 需求文档移除预览','/api/agent/requirements/*/documents/*/remove-preview','GET','DOCUMENT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_REQUIREMENT_ARTIFACT_REMOVE','Agent 需求产物移除','/api/agent/requirements/*/artifacts/*/remove','POST','ARTIFACT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_REQUIREMENT_ARTIFACT_REMOVE_PREVIEW','Agent 需求产物移除预览','/api/agent/requirements/*/artifacts/*/remove-preview','GET','ARTIFACT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_MISSION_ARTIFACT_REMOVE','Agent 独立任务产物移除','/api/agent/missions/*/artifacts/*/remove','POST','ARTIFACT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_MISSION_ARTIFACT_REMOVE_PREVIEW','Agent 独立任务产物移除预览','/api/agent/missions/*/artifacts/*/remove-preview','GET','ARTIFACT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_BUG_DOCUMENT_REMOVE','Agent 缺陷文档移除','/api/agent/bugs/*/documents/*/remove','POST','DOCUMENT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_BUG_DOCUMENT_REMOVE_PREVIEW','Agent 缺陷文档移除预览','/api/agent/bugs/*/documents/*/remove-preview','GET','DOCUMENT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_REQUIREMENT_ATTACHMENT_REMOVE','Agent 需求附件移除','/api/agent/requirements/*/attachments/*/remove','POST','ATTACHMENT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_REQUIREMENT_ATTACHMENT_REMOVE_PREVIEW','Agent 需求附件移除预览','/api/agent/requirements/*/attachments/*/remove-preview','GET','ATTACHMENT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_PROJECT_ATTACHMENT_REMOVE','Agent 项目附件移除','/api/agent/projects/*/attachments/*/remove','POST','ATTACHMENT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_PROJECT_ATTACHMENT_REMOVE_PREVIEW','Agent 项目附件移除预览','/api/agent/projects/*/attachments/*/remove-preview','GET','ATTACHMENT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_BUG_ATTACHMENT_REMOVE','Agent 缺陷附件移除','/api/agent/bugs/*/attachments/*/remove','POST','ATTACHMENT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_BUG_ATTACHMENT_REMOVE_PREVIEW','Agent 缺陷附件移除预览','/api/agent/bugs/*/attachments/*/remove-preview','GET','ATTACHMENT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_PROJECT_DELETE_PREVIEW','Agent 项目删除预览','/api/agent/projects/*/delete-preview','GET','PROJECT','READ','复用原生删除权限与版本检查'),
    ('AGENT_REQUIREMENT_UPDATE', 'Agent 更新需求', '/api/agent/requirements/*', 'PATCH', 'REQUIREMENT', 'UPDATE', 'Agent MCP 更新需求'),
    ('AGENT_NODE_ASSIGN', 'Agent 分配节点成员', '/api/agent/requirements/*/nodes:assign', 'POST', 'NODE', 'UPDATE', 'Agent MCP 分配节点成员'),
    ('AGENT_WORK_ITEM_CREATE', 'Agent 创建工作项', '/api/agent/work-items', 'POST', 'WORK_ITEM', 'CREATE', 'Agent MCP 创建工作项'),
    ('AGENT_WORK_ITEM_DELETE', 'Agent 删除工作项', '/api/agent/work-items/*', 'DELETE', 'WORK_ITEM', 'DELETE', 'Agent MCP 删除工作项，规则沿用平台普通删除接口'),
    ('AGENT_WORK_ITEM_UPDATE', 'Agent 更新工作项', '/api/agent/work-items/*', 'PATCH', 'WORK_ITEM', 'UPDATE', 'Agent MCP 更新工作项'),
    ('AGENT_NODE_TRANSITION', 'Agent 完成节点', '/api/agent/requirements/*/nodes/*:complete', 'POST', 'NODE', 'UPDATE', 'Agent MCP 完成节点'),
    ('AGENT_STAGE_ADVANCE', 'Agent 推进阶段', '/api/agent/requirements/*/stages:advance', 'POST', 'REQUIREMENT', 'UPDATE', 'Agent MCP 推进需求阶段'),
    ('AGENT_GATE_PASS', 'Agent 通过闸口', '/api/agent/requirements/*/gates/*:pass', 'POST', 'NODE', 'UPDATE', 'Agent MCP 通过验收或评审闸口'),
    ('AGENT_ACTION_RESULT', 'Agent 查询动作结果', '/api/agent/actions/*/result', 'GET', 'AGENT_ACTION', 'READ', 'Agent MCP 动作结果查询'),
    -- REQ-3774 G-1 读能力补齐第一批。三条都只读，运行时授权仍单向映射到人工侧
    -- 同一份能力边界（见 pkg/agentmcp/permissions.go），这里只是路由目录登记。
    ('AGENT_WORK_ITEM_GET', 'Agent 读取工作项详情', '/api/agent/work-items/*', 'GET', 'WORK_ITEM', 'READ', 'Agent MCP 直读单条工作项的描述正文、就绪状态、阻塞前置、终稿产物与审查信息（REQ-3774）'),
    ('AGENT_WORKBENCH_BOARD', 'Agent 读取我的工作看板', '/api/agent/workbench/board:query', 'POST', 'WORK_ITEM', 'READ', 'Agent MCP 读取当前用户「我的工作」四列看板（REQ-3774）'),
    ('AGENT_WORKBENCH_MENTIONS', 'Agent 读取 @我的评论', '/api/agent/workbench/mentions', 'GET', 'COMMENT', 'READ', 'Agent MCP 读取当前用户被 @ 的评论收件箱（REQ-3774）'),
    -- REQ-3774 E：需求审查读与处理。
    ('AGENT_REVIEW_GET', 'Agent 读取需求审查结果', '/api/agent/reviews/*', 'GET', 'WORK_ITEM', 'READ', 'Agent MCP 读取需求信息审查或质量审查的轮次与问题项（REQ-3774）'),
    ('AGENT_REVIEW_ACT', 'Agent 处理审查问题项', '/api/agent/reviews/*:act', 'POST', 'WORK_ITEM', 'UPDATE', 'Agent MCP 应用修复/标记不适用/确认全部/重新审查（REQ-3774）'),
    -- REQ-3774 F：按保存视图拉列表（晨会看板）。两条都只读。
    ('AGENT_VIEW_LIST', 'Agent 列出保存视图', '/api/agent/query-views:search', 'POST', 'QUERY_VIEW', 'READ', 'Agent MCP 列出当前用户可见的保存视图（REQ-3774）'),
    ('AGENT_VIEW_RUN', 'Agent 运行保存视图', '/api/agent/query-views/*:run', 'POST', 'QUERY_VIEW', 'READ', 'Agent MCP 按视图定义拉取当前结果（REQ-3774）'),
    -- REQ-3774 G-2：任务执行记录与统一排期查询，两条都只读。
    ('AGENT_TASK_SEARCH', 'Agent 查任务执行记录', '/api/agent/tasks:search', 'POST', 'TASK', 'READ', 'Agent MCP 按工作项列任务摘要或按任务号查单条明细（REQ-3774）'),
    ('AGENT_SCHEDULE_QUERY', 'Agent 查排期', '/api/agent/schedules:query', 'POST', 'NODE', 'READ', 'Agent MCP 统一查我的节点日历/需求节点排期/某人占用日期（REQ-3774）')
), restored_permissions AS (
    UPDATE public.permission_items pi
    SET item_key = desired.item_key,
        name = desired.name,
        api_path = desired.api_path,
        http_method = desired.http_method,
        resource_type = desired.resource_type,
        operation_type = desired.operation_type,
        description = desired.description,
        deleted_at = NULL,
        updated_at = now()
    FROM desired_permissions desired
    WHERE pi.item_key = desired.item_key
       OR (pi.api_path = desired.api_path AND pi.http_method = desired.http_method)
    RETURNING pi.id
)
INSERT INTO public.permission_items
    (item_key, name, api_path, http_method, resource_type, operation_type, description)
SELECT desired.item_key, desired.name, desired.api_path, desired.http_method,
       desired.resource_type, desired.operation_type, desired.description
FROM desired_permissions desired
WHERE NOT EXISTS (
    SELECT 1 FROM public.permission_items pi
    WHERE pi.item_key = desired.item_key
       OR (pi.api_path = desired.api_path AND pi.http_method = desired.http_method)
);

-- AGENT_* rows describe private route contracts only. Runtime authorization
-- maps Agent routes one-way to existing Web/API permission boundaries, with
-- existing platform permission keys used only for composite-operation fallback.
-- Agent routes must never retain independent group grants.
UPDATE public.permission_group_items pgi
SET deleted_at = now(),
    updated_at = now()
WHERE pgi.deleted_at IS NULL
  AND pgi.permission_item_id IN (
      SELECT pi.id
      FROM public.permission_items pi
      WHERE pi.item_key LIKE 'AGENT\_%' ESCAPE '\'
  );

-- These rules provide stable action labels and display metadata. Agent routes
-- do not use the generic asynchronous audit middleware; every write stores
-- their final action audit synchronously in their explicit business flow.
INSERT INTO public.audit_rules
    (method, path_pattern, enabled, resource_type, action_type, description, priority, field_extractors, display_fields, prev_state_config)
VALUES
('POST','/api/agent/missions/:ownerId/artifact-uploads/:uploadId:complete',true,'MISSION','AGENT_MISSION_DOCUMENT_UPLOAD','Agent mission 上传登记',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/bugs/:ownerId/artifact-uploads/:uploadId:complete',true,'BUG','AGENT_BUG_DOCUMENT_UPLOAD','Agent bug 上传登记',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/projects/:ownerId/artifact-uploads/:uploadId:complete',true,'PROJECT','AGENT_PROJECT_MATERIAL_UPLOAD','Agent project 上传登记',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
 ('POST','/api/agent/missions',true,'MISSION','AGENT_MISSION_CREATE','Agent 创建独立任务',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
 ('PATCH','/api/agent/missions/:id',true,'MISSION','AGENT_MISSION_UPDATE','Agent 修改独立任务',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
 ('DELETE','/api/agent/missions/:id',true,'MISSION','AGENT_MISSION_DELETE','Agent 删除独立任务',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
    ('POST', '/api/agent/missions/:id/acceptance/result', true, 'MISSION', 'AGENT_MISSION_RESULT', 'Agent 保存产品验收结果', 120, '[]'::jsonb, '[]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/missions/:id/acceptance/actions', true, 'MISSION', 'AGENT_MISSION_ACTION', 'Agent 执行产品验收任务动作', 120, '[]'::jsonb, '[]'::jsonb, '{}'::jsonb),
    ('GET', '/api/agent/projects/:id', true, 'PROJECT', 'AGENT_PROJECT_GET',
     'Agent MCP 读取项目详情', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('GET', '/api/agent/lark-chats', true, 'LARK_CHAT', 'AGENT_LARK_CHAT_GET',
     'Agent MCP 读取协作群绑定', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/lark-chats', true, 'LARK_CHAT', 'AGENT_LARK_CHAT_SAVE',
     'Agent MCP 维护协作群绑定', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/projects', true, 'PROJECT', 'AGENT_PROJECT_CREATE',
     'Agent MCP 创建项目', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('PATCH', '/api/agent/projects/:id', true, 'PROJECT', 'AGENT_PROJECT_UPDATE',
     'Agent MCP 更新项目', 120, '[{"field_key":"resource_id","source":"path","source_path":"id","required":true}]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/projects/:id/requirements:link', true, 'PROJECT', 'AGENT_PROJECT_REQUIREMENTS_LINK',
     'Agent MCP 批量关联已有需求到项目', 120, '[{"field_key":"resource_id","source":"path","source_path":"id","required":true}]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/requirements', true, 'REQUIREMENT', 'AGENT_REQUIREMENT_CREATE',
     'Agent MCP 创建需求', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('DELETE','/api/agent/requirements/:id',true,'REQUIREMENT','AGENT_REQUIREMENT_DELETE','Agent 删除需求',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
    ('POST','/api/agent/requirements/:id/type-switch',true,'REQUIREMENT','AGENT_REQUIREMENT_SWITCH_TYPE','Agent 切换需求类型',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('DELETE','/api/agent/bugs/:id',true,'BUG','AGENT_BUG_DELETE','Agent Bug删除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/requirements/:ownerId/documents/:childId/remove',true,'DOCUMENT','AGENT_REQUIREMENT_DOCUMENT_REMOVE','Agent 需求文档移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/requirements/:ownerId/artifacts/:childId/remove',true,'ARTIFACT','AGENT_REQUIREMENT_ARTIFACT_REMOVE','Agent 需求产物移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/missions/:ownerId/artifacts/:childId/remove',true,'ARTIFACT','AGENT_MISSION_ARTIFACT_REMOVE','Agent 独立任务产物移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/bugs/:ownerId/documents/:childId/remove',true,'DOCUMENT','AGENT_BUG_DOCUMENT_REMOVE','Agent 缺陷文档移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/requirements/:ownerId/attachments/:childId/remove',true,'ATTACHMENT','AGENT_REQUIREMENT_ATTACHMENT_REMOVE','Agent 需求附件移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/projects/:ownerId/attachments/:childId/remove',true,'ATTACHMENT','AGENT_PROJECT_ATTACHMENT_REMOVE','Agent 项目附件移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/bugs/:ownerId/attachments/:childId/remove',true,'ATTACHMENT','AGENT_BUG_ATTACHMENT_REMOVE','Agent 缺陷附件移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('DELETE','/api/agent/projects/:id',true,'PROJECT','AGENT_PROJECT_DELETE','Agent 项目删除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
    ('PATCH', '/api/agent/requirements/:id', true, 'REQUIREMENT', 'AGENT_REQUIREMENT_UPDATE',
     'Agent MCP 更新需求', 120, '[{"field_key":"resource_id","source":"path","source_path":"id","required":true}]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/reviews/:workItemId:act', true, 'WORK_ITEM', 'AGENT_REVIEW_ACT',
     'Agent MCP 处理需求质量审查问题项', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/requirements/:id/nodes:assign', true, 'REQUIREMENT', 'AGENT_NODE_ASSIGN',
     'Agent MCP 分配节点成员', 120, '[{"field_key":"resource_id","source":"path","source_path":"id","required":true}]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/work-items', true, 'WORK_ITEM', 'AGENT_WORK_ITEM_CREATE',
     'Agent MCP 创建工作项', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('DELETE', '/api/agent/work-items/:id', true, 'WORK_ITEM', 'AGENT_WORK_ITEM_DELETE',
     'Agent MCP 删除工作项', 120, '[{"field_key":"resource_id","source":"path","source_path":"id","required":true}]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('PATCH', '/api/agent/work-items/:id', true, 'WORK_ITEM', 'AGENT_WORK_ITEM_UPDATE',
     'Agent MCP 更新工作项', 120, '[{"field_key":"resource_id","source":"path","source_path":"id","required":true}]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/requirements/:id/nodes/:nodeId:complete', true, 'NODE', 'AGENT_NODE_COMPLETE',
     'Agent MCP 完成节点', 120, '[{"field_key":"resource_id","source":"path","source_path":"nodeId","required":true}]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    -- REQ-3560：Agent 直传登记产物。resource_id 取的是最终 Artifact（由响应回填），
    -- 不是 uploadId——审计对象是产物本身，与设计 §10.4 一致。
    ('POST', '/api/agent/artifact-uploads/:uploadId:complete', true, 'ARTIFACT', 'AGENT_ARTIFACT_UPLOAD',
     'Agent MCP 直传登记产物', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/bugs', true, 'BUG', 'AGENT_BUG_CREATE',
     'Agent MCP 创建 Bug', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/bugs:batch', true, 'BUG', 'AGENT_BUG_BATCH_CREATE',
     'Agent MCP 批量创建 Bug', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/comments', true, 'COMMENT', 'AGENT_COMMENT_SAVE',
     'Agent MCP 创建 Bug/需求/项目顶层评论', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('PATCH', '/api/agent/bugs/:id', true, 'BUG', 'AGENT_BUG_UPDATE',
     'Agent MCP 更新 Bug', 120, '[{"field_key":"resource_id","source":"path","source_path":"id","required":true}]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/bugs/:id/remind', true, 'BUG', 'AGENT_BUG_REMIND',
     'Agent MCP 催办 Bug', 120, '[{"field_key":"resource_id","source":"path","source_path":"id","required":true}]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/requirements/:id/stages:advance', true, 'NODE', 'AGENT_STAGE_ADVANCE',
     'Agent MCP 推进阶段', 120, '[{"field_key":"resource_id","source":"path","source_path":"id","required":true}]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/requirements/:id/gates/:nodeId:pass', true, 'NODE', 'AGENT_GATE_PASS',
     'Agent MCP 通过闸口', 120, '[{"field_key":"resource_id","source":"path","source_path":"nodeId","required":true}]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/__agent_audit/requirement-change-projection', true, 'REQUIREMENT', 'AGENT_REQUIREMENT_CHANGE',
     'Agent MCP 关联资源变更', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb)
ON CONFLICT (method, path_pattern) DO UPDATE SET
    enabled = EXCLUDED.enabled,
    resource_type = EXCLUDED.resource_type,
    action_type = EXCLUDED.action_type,
    description = EXCLUDED.description,
    priority = EXCLUDED.priority,
    field_extractors = EXCLUDED.field_extractors,
    display_fields = EXCLUDED.display_fields,
    prev_state_config = EXCLUDED.prev_state_config,
    updated_at = now();

COMMIT;

-- REQ-6943 V2 document save: catalog only, no business DDL or grants.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_WORK_ITEM_ARTIFACT_CREATE_TEXT','Agent work_item document create_text','/api/agent/work-items/*/artifacts','POST','WORK_ITEM','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_WORK_ITEM_ARTIFACT_CREATE_LINK','Agent work_item document create_link','/api/agent/work-items/*/artifacts/links','POST','WORK_ITEM','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_WORK_ITEM_ARTIFACT_UPDATE','Agent work_item document update','/api/agent/work-items/*/artifacts/*','PATCH','WORK_ITEM','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_WORK_ITEM_ARTIFACT_FINALIZE','Agent work_item document finalize','/api/agent/work-items/*/artifacts/*/finalization','POST','WORK_ITEM','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_MISSION_ARTIFACT_CREATE_TEXT','Agent mission document create_text','/api/agent/missions/*/artifacts','POST','MISSION','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_MISSION_ARTIFACT_CREATE_LINK','Agent mission document create_link','/api/agent/missions/*/artifacts/links','POST','MISSION','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_MISSION_ARTIFACT_UPDATE','Agent mission document update','/api/agent/missions/*/artifacts/*','PATCH','MISSION','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_MISSION_ARTIFACT_FINALIZE','Agent mission document finalize','/api/agent/missions/*/artifacts/*/finalization','POST','MISSION','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_BUG_ARTIFACT_CREATE_LINK','Agent bug document create_link','/api/agent/bugs/*/documents/links','POST','BUG','WRITE','复用原生归属权限、版本控制与事务审计')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config) VALUES
('POST','/api/agent/work-items/:ownerId/artifacts',true,'WORK_ITEM','AGENT_WORK_ITEM_ARTIFACT_CREATE_TEXT','Agent document create_text',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/work-items/:ownerId/artifacts/links',true,'WORK_ITEM','AGENT_WORK_ITEM_ARTIFACT_CREATE_LINK','Agent document create_link',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('PATCH','/api/agent/work-items/:ownerId/artifacts/:artifactId',true,'WORK_ITEM','AGENT_WORK_ITEM_ARTIFACT_UPDATE','Agent document update',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/work-items/:ownerId/artifacts/:artifactId/finalization',true,'WORK_ITEM','AGENT_WORK_ITEM_ARTIFACT_FINALIZE','Agent document finalize',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/missions/:ownerId/artifacts',true,'MISSION','AGENT_MISSION_ARTIFACT_CREATE_TEXT','Agent document create_text',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/missions/:ownerId/artifacts/links',true,'MISSION','AGENT_MISSION_ARTIFACT_CREATE_LINK','Agent document create_link',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('PATCH','/api/agent/missions/:ownerId/artifacts/:artifactId',true,'MISSION','AGENT_MISSION_ARTIFACT_UPDATE','Agent document update',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/missions/:ownerId/artifacts/:artifactId/finalization',true,'MISSION','AGENT_MISSION_ARTIFACT_FINALIZE','Agent document finalize',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/bugs/:ownerId/documents/links',true,'BUG','AGENT_BUG_ARTIFACT_CREATE_LINK','Agent document create_link',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;

-- REQ-6943 typed native document read catalog; no grants or schema changes.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_BUG_DOCUMENT_GET','Agent Bug document read','/api/agent/bugs/*/documents/*','GET','BUG','READ','复用归属权限读取原生文档'),
('AGENT_PROJECT_DOCUMENT_GET','Agent project material read','/api/agent/projects/*/materials/*','GET','PROJECT','READ','复用归属权限读取原生文件')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
COMMIT;

-- REQ-6943 feedback_write: route/audit catalog only; no grants or business DDL.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_FEEDBACK_CREATE','Agent AGENT_FEEDBACK_CREATE','/api/agent/feedbacks','POST','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_SAVE','Agent AGENT_FEEDBACK_SAVE','/api/agent/feedbacks/*/draft','PATCH','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_ACT','Agent AGENT_FEEDBACK_ACT','/api/agent/feedbacks/*/actions','POST','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_DELETE','Agent AGENT_FEEDBACK_DELETE','/api/agent/feedbacks/*/delete','POST','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_LINK','Agent AGENT_FEEDBACK_LINK','/api/agent/feedbacks/*/links','POST','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_UNLINK','Agent AGENT_FEEDBACK_UNLINK','/api/agent/feedbacks/*/links/*','DELETE','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_CREATE_BUG','Agent AGENT_FEEDBACK_CREATE_BUG','/api/agent/feedbacks/*/bugs','POST','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_CREATE_REQUIREMENT','Agent AGENT_FEEDBACK_CREATE_REQUIREMENT','/api/agent/feedbacks/*/requirements','POST','FEEDBACK','WRITE','复用正式服务、权限和事务')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config) VALUES
('POST','/api/agent/feedbacks',true,'FEEDBACK','AGENT_FEEDBACK_CREATE','Agent AGENT_FEEDBACK_CREATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('PATCH','/api/agent/feedbacks/:id/draft',true,'FEEDBACK','AGENT_FEEDBACK_SAVE','Agent AGENT_FEEDBACK_SAVE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/feedbacks/:id/actions',true,'FEEDBACK','AGENT_FEEDBACK_ACT','Agent AGENT_FEEDBACK_ACT',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/feedbacks/:id/delete',true,'FEEDBACK','AGENT_FEEDBACK_DELETE','Agent AGENT_FEEDBACK_DELETE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/feedbacks/:id/links',true,'FEEDBACK','AGENT_FEEDBACK_LINK','Agent AGENT_FEEDBACK_LINK',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('DELETE','/api/agent/feedbacks/:id/links/:linkId',true,'FEEDBACK','AGENT_FEEDBACK_UNLINK','Agent AGENT_FEEDBACK_UNLINK',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/feedbacks/:id/bugs',true,'FEEDBACK','AGENT_FEEDBACK_CREATE_BUG','Agent AGENT_FEEDBACK_CREATE_BUG',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/feedbacks/:id/requirements',true,'FEEDBACK','AGENT_FEEDBACK_CREATE_REQUIREMENT','Agent AGENT_FEEDBACK_CREATE_REQUIREMENT',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;

-- REQ-6943 planning_write: route/audit catalog only; no grants or business DDL.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_ITERATION_PREVIEW','Agent AGENT_ITERATION_PREVIEW','/api/agent/iteration-calendars:preview','POST','ITERATION','READ','复用正式服务、权限和事务'),
('AGENT_ITERATION_CREATE','Agent AGENT_ITERATION_CREATE','/api/agent/iterations','POST','ITERATION','WRITE','复用正式服务、权限和事务'),
('AGENT_ITERATION_UPDATE','Agent AGENT_ITERATION_UPDATE','/api/agent/iterations/*','PATCH','ITERATION','WRITE','复用正式服务、权限和事务'),
('AGENT_ITERATION_BATCH','Agent AGENT_ITERATION_BATCH','/api/agent/iteration-calendars:batch','POST','ITERATION','WRITE','复用正式服务、权限和事务'),
('AGENT_NODE_ROLLBACK','Agent AGENT_NODE_ROLLBACK','/api/agent/requirements/*/nodes/*/rollback','POST','NODE','WRITE','复用正式服务、权限和事务'),
('AGENT_NODE_COMPLETE_OWN_PART','Agent AGENT_NODE_COMPLETE_OWN_PART','/api/agent/requirements/*/nodes/*/own-part','POST','NODE','WRITE','复用正式服务、权限和事务')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config) VALUES
('POST','/api/agent/iterations',true,'ITERATION','AGENT_ITERATION_CREATE','Agent AGENT_ITERATION_CREATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('PATCH','/api/agent/iterations/:id',true,'ITERATION','AGENT_ITERATION_UPDATE','Agent AGENT_ITERATION_UPDATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/iteration-calendars:batch',true,'ITERATION','AGENT_ITERATION_BATCH','Agent AGENT_ITERATION_BATCH',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/requirements/:id/nodes/:nodeId/rollback',true,'NODE','AGENT_NODE_ROLLBACK','Agent AGENT_NODE_ROLLBACK',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/requirements/:id/nodes/:nodeId/own-part',true,'NODE','AGENT_NODE_COMPLETE_OWN_PART','Agent AGENT_NODE_COMPLETE_OWN_PART',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;

-- REQ-6943 iteration_calendar_write: route/audit catalog only; no grants or business DDL.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_ITERATION_CALENDAR_UPDATE','Agent AGENT_ITERATION_CALENDAR_UPDATE','/api/agent/iteration-calendars/*','PATCH','ITERATION','WRITE','复用正式服务、权限和事务')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config) VALUES
('PATCH','/api/agent/iteration-calendars/:id',true,'ITERATION','AGENT_ITERATION_CALENDAR_UPDATE','Agent AGENT_ITERATION_CALENDAR_UPDATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;

-- REQ-6943 collaboration: route/audit catalog only; no grants or business DDL.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_TOPIC_ROOMS_LIST','Agent AGENT_TOPIC_ROOMS_LIST','/api/agent/topic/rooms','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_TOPICS_LIST','Agent AGENT_TOPIC_TOPICS_LIST','/api/agent/topic/rooms/*/topics','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_MESSAGES_LIST','Agent AGENT_TOPIC_MESSAGES_LIST','/api/agent/topic/topics/*/messages','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_DOCUMENTS_LIST','Agent AGENT_TOPIC_DOCUMENTS_LIST','/api/agent/topic/topics/*/documents','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_ARTIFACTS_LIST','Agent AGENT_TOPIC_ARTIFACTS_LIST','/api/agent/topic/topics/*/artifacts','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_TOPICS_GET','Agent AGENT_TOPIC_TOPICS_GET','/api/agent/topic/topics/*','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_DOCUMENTS_GET','Agent AGENT_TOPIC_DOCUMENTS_GET','/api/agent/topic/documents/*','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_ARTIFACTS_GET','Agent AGENT_TOPIC_ARTIFACTS_GET','/api/agent/topic/artifacts/*','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_CREATE','Agent AGENT_TOPIC_CREATE','/api/agent/topic/rooms/*/topics','POST','TOPIC','WRITE','复用正式服务、权限和事务'),
('AGENT_TOPIC_UPDATE','Agent AGENT_TOPIC_UPDATE','/api/agent/topic/topics/*','PATCH','TOPIC','WRITE','复用正式服务、权限和事务'),
('AGENT_TOPIC_DOCUMENT_CREATE','Agent AGENT_TOPIC_DOCUMENT_CREATE','/api/agent/topic/topics/*/documents','POST','TOPIC','WRITE','复用正式服务、权限和事务'),
('AGENT_TOPIC_DOCUMENT_UPDATE','Agent AGENT_TOPIC_DOCUMENT_UPDATE','/api/agent/topic/documents/*','PATCH','TOPIC','WRITE','复用正式服务、权限和事务'),
('AGENT_TOPIC_DISCUSSION','Agent AGENT_TOPIC_DISCUSSION','/api/agent/topic/topics/*/discussions','POST','TOPIC','WRITE','复用正式服务、权限和事务')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config) VALUES
('POST','/api/agent/topic/rooms/:roomId/topics',true,'TOPIC','AGENT_TOPIC_CREATE','Agent AGENT_TOPIC_CREATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('PATCH','/api/agent/topic/topics/:topicId',true,'TOPIC','AGENT_TOPIC_UPDATE','Agent AGENT_TOPIC_UPDATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/topic/topics/:topicId/documents',true,'TOPIC','AGENT_TOPIC_DOCUMENT_CREATE','Agent AGENT_TOPIC_DOCUMENT_CREATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('PATCH','/api/agent/topic/documents/:id',true,'TOPIC','AGENT_TOPIC_DOCUMENT_UPDATE','Agent AGENT_TOPIC_DOCUMENT_UPDATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/topic/topics/:topicId/discussions',true,'TOPIC','AGENT_DISCUSSION_SAVE','Agent AGENT_DISCUSSION_SAVE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;

-- REQ-6943: knowledge import is explicitly outside the accepted product scope.
-- Keep historical operations/audit records; only deactivate the new Agent catalog entries.
BEGIN;
UPDATE public.permission_items SET deleted_at=COALESCE(deleted_at,now()),updated_at=now()
WHERE item_key IN ('AGENT_KNOWLEDGE_MATERIAL_PREVIEW','AGENT_KNOWLEDGE_MATERIAL_SAVE');
UPDATE public.audit_rules SET enabled=false,updated_at=now()
WHERE method='POST' AND path_pattern='/api/agent/knowledge/wikis/:wikiId/materials'
  AND action_type='AGENT_KNOWLEDGE_MATERIAL_SAVE';
COMMIT;

-- 用例管理平台（技术方案 §8.1）：Agent 用例路由的目录登记（合并 master 后补齐种子覆盖测试）；只登记路由，不授权、不改业务表。
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
        ('AGENT_CASE_SET_LIST','Agent case_set.list','/api/agent/case-sets','GET','CASE','READ','codrive.case_set.list → CASE_VIEW'),
        ('AGENT_CASE_MARKDOWN_GET','Agent case_markdown.get','/api/agent/case-sets/*/markdown/content','GET','CASE','READ','codrive.case_set.get (markdown) → CASE_VIEW'),
        ('AGENT_CASE_MARKDOWN_IMPORT','Agent case_markdown.import','/api/agent/case-docs','POST','CASE','WRITE','codrive.case_markdown.import → CASE_IMPORT'),
        ('AGENT_CASE_REVIEW_LIST','Agent case_review.list','/api/agent/case-sets/*/reviews','GET','CASE','READ','codrive.case_review.query (list) → CASE_VIEW'),
        ('AGENT_CASE_REVIEW_GET','Agent case_review.get','/api/agent/case-reviews/*','GET','CASE','READ','codrive.case_review.query (get) → CASE_VIEW'),
        ('AGENT_CASE_REVIEW_CREATE','Agent case_review.create','/api/agent/case-reviews','POST','CASE','WRITE','codrive.case_review.act (create) → CASE_REVIEW_INITIATE'),
        ('AGENT_CASE_REVIEW_MARK','Agent case_review.mark','/api/agent/case-reviews/*/marks','POST','CASE','WRITE','codrive.case_review.act (mark) → CASE_REVIEW_PARTICIPATE'),
        ('AGENT_CASE_REVIEW_CLOSE','Agent case_review.close','/api/agent/case-reviews/*/close','POST','CASE','WRITE','codrive.case_review.act (close) → CASE_REVIEW_CLOSE'),
        ('AGENT_CASE_REVIEW_DONE','Agent case_review.done','/api/agent/case-reviews/*/participants/*/done','POST','CASE','WRITE','codrive.case_review.act (done) → CASE_REVIEW_PARTICIPATE'),
        ('AGENT_CASE_REVIEW_COMMENT','Agent case_review.comment','/api/agent/case-reviews/*/comments','POST','CASE','WRITE','codrive.case_review.act (comment) → CASE_REVIEW_PARTICIPATE'),
        ('AGENT_CASE_REVIEW_COMMENTS','Agent case_review.comments','/api/agent/case-reviews/*/comments','GET','CASE','READ','codrive.case_review.query (comments) → CASE_VIEW'),
        ('AGENT_CASE_SET_PUBLISH','Agent case_set.publish','/api/agent/case-sets/*/publish','POST','CASE','WRITE','codrive.case_set.act (publish) → CASE_EDIT'),
        ('AGENT_CASE_SET_ARCHIVE','Agent case_set.archive','/api/agent/case-sets/*/archive','POST','CASE','WRITE','codrive.case_set.act (archive) → CASE_EDIT'),
        ('AGENT_CASE_SET_MOVE','Agent case_set.move','/api/agent/case-sets/*/move','POST','CASE','WRITE','codrive.case_set.act (move) → CASE_EDIT'),
        ('AGENT_CASE_SET_DELETE','Agent case_set.delete','/api/agent/case-sets/*/delete','POST','CASE','WRITE','codrive.case_set.act (delete) → 原生删除权限'),
        ('AGENT_CASE_SET_UNARCHIVE','Agent case_set.unarchive','/api/agent/case-sets/*/unarchive','POST','CASE','WRITE','codrive.case_set.act (unarchive) → CASE_EDIT'),
('AGENT_CASE_SET_SAVE','Agent 写入用例集','/api/agent/case-sets/save','POST','CASE','WRITE','新建集合直写、已有集合转变更提案；授权映射平台键 CASE_EDIT'),
('AGENT_CASE_SET_GET','Agent 读取用例集','/api/agent/case-sets/*','GET','CASE','READ','已发布 / working 视图读取；授权映射平台键 CASE_VIEW'),
('AGENT_CASE_WRITE_REQUEST_GET','Agent 查询用例写入请求','/api/agent/case-write-requests/*','GET','CASE','READ','按 request_id 回查写入结果；授权映射平台键 CASE_VIEW'),
('AGENT_CASE_FIELD_RULE_LIST','Agent 查询用例字段规则','/api/agent/case-field-rules','GET','CASE','READ','按业务线下发字段规则与模板；授权映射平台键 CASE_VIEW')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
COMMIT;
