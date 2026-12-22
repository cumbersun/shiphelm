-- 用例管理平台权限种子（技术方案 §4.1，幂等可重放）。
-- 能力键 10 枚：键之间无蕴含关系；本脚本结尾强制「写类键权限组必含 CASE_VIEW」（第十轮附加 2）。
-- AGENT_CASE_* 行仅作路由目录记录：运行时授权经 agentmcp 映射到平台能力键，禁止独立授权。

WITH desired_permissions (item_key, name, api_path, http_method, resource_type, operation_type, description) AS (
    VALUES
        ('CASE_VIEW',               '用例查看',       '/api/case-sets',                    'GET',  'case', 'read',  '查看集合/用例/脑图/版本/评审记录、复制链接'),
        ('CASE_EDIT',               '用例编辑',       '/api/case-sets',                    'POST', 'case', 'write', '创建/编辑/提交/发布/回滚/删除恢复/废弃启用/转化副本/结构变更'),
        ('CASE_IMPORT',             '用例导入',       '/api/case-imports',                 'POST', 'case', 'write', '导入批次建/确认/撤销'),
        ('CASE_REVIEW_INITIATE',    '评审发起',       '/api/case-reviews',                 'POST', 'case', 'write', '发起/撤回评审'),
        ('CASE_REVIEW_PARTICIPATE', '评审参与',       '/api/case-reviews/:id/comments',    'POST', 'case', 'write', '评论、打标、标记已修改、本人标记完成'),
        ('CASE_REVIEW_CLOSE',       '评审收尾',       '/api/case-reviews/:id/close',       'POST', 'case', 'write', '通过/关闭/收尾裁决/参与人管理与豁免（对象级条件另判）'),
        ('CASE_BASELINE_MANAGE',    '基线管理',       '/api/case-sets/:id/archive',        'POST', 'case', 'write', '沉淀/对比更新/发布基线'),
        ('CASE_TRANSFER',           '用例迁移',       '/api/case-converts/commit',         'POST', 'case', 'write', '迁移归属/跨业务线转化（双侧授权）'),
        ('CASE_PROPOSAL_DECIDE',    '提案裁决',       '/api/case-proposals/:id/accept',    'POST', 'case', 'write', '接受/拒绝/撤销提案条目'),
        ('CASE_CONFIG',             '用例配置',       '/api/case-tags',                    'POST', 'case', 'write', '标签/自定义字段/字典/业务线设置/待审标签治理')
)
INSERT INTO public.permission_items
    (item_key, name, api_path, http_method, resource_type, operation_type, description)
SELECT d.item_key, d.name, d.api_path, d.http_method, d.resource_type, d.operation_type, d.description
FROM desired_permissions d
WHERE NOT EXISTS (
    SELECT 1 FROM public.permission_items pi
    WHERE pi.item_key = d.item_key AND pi.deleted_at IS NULL
);

-- Agent 路由目录行（AGENT_* 不得获得独立权限组授权；见 configure_agent_mcp_permissions_and_audit.sql 的清理块）。
WITH desired_agent (item_key, name, api_path, http_method, resource_type, operation_type, description) AS (
    VALUES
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
        ('AGENT_CASE_SET_SAVE',          'Agent 用例写入',   '/api/agent/case-sets/save',           'POST', 'case', 'write', 'codrive.case_set.save → CASE_EDIT'),
        ('AGENT_CASE_SET_GET',           'Agent 用例读取',   '/api/agent/case-sets/:id',            'GET',  'case', 'read',  'codrive.case_set.get → CASE_VIEW'),
        ('AGENT_CASE_WRITE_REQUEST_GET', 'Agent 写请求查询', '/api/agent/case-write-requests/:requestId', 'GET', 'case', 'read', 'codrive.case_write_request.get → CASE_VIEW（本人请求）'),
        ('AGENT_CASE_FIELD_RULE_LIST',   'Agent 字段规则',   '/api/agent/case-field-rules',         'GET',  'case', 'read',  'codrive.case_field_rule.list → CASE_VIEW')
)
INSERT INTO public.permission_items
    (item_key, name, api_path, http_method, resource_type, operation_type, description)
SELECT d.item_key, d.name, d.api_path, d.http_method, d.resource_type, d.operation_type, d.description
FROM desired_agent d
WHERE NOT EXISTS (
    SELECT 1 FROM public.permission_items pi
    WHERE pi.item_key = d.item_key AND pi.deleted_at IS NULL
);

-- EDIT⊃VIEW 校验与补齐：任何持写类键的权限组自动补授 CASE_VIEW。
-- /internal/v1/case-health 持续校验该不变式（§19-9）。
INSERT INTO public.permission_group_items (group_id, permission_item_id)
SELECT DISTINCT pgi.group_id,
       (SELECT id FROM public.permission_items WHERE item_key = 'CASE_VIEW' AND deleted_at IS NULL LIMIT 1)
FROM public.permission_group_items pgi
JOIN public.permission_items pi ON pi.id = pgi.permission_item_id AND pi.deleted_at IS NULL
WHERE pgi.deleted_at IS NULL
  AND pi.item_key IN ('CASE_EDIT','CASE_IMPORT','CASE_REVIEW_INITIATE','CASE_REVIEW_PARTICIPATE',
                      'CASE_REVIEW_CLOSE','CASE_BASELINE_MANAGE','CASE_TRANSFER','CASE_PROPOSAL_DECIDE','CASE_CONFIG')
  AND NOT EXISTS (
      SELECT 1 FROM public.permission_group_items pgi2
      JOIN public.permission_items pi2 ON pi2.id = pgi2.permission_item_id AND pi2.deleted_at IS NULL
      WHERE pgi2.deleted_at IS NULL
        AND pgi2.group_id = pgi.group_id
        AND pi2.item_key = 'CASE_VIEW'
  );

-- 审计规则：用例域写路由走通用异步审计（combinedMw 内 auditMw），登记展示元数据。
INSERT INTO public.audit_rules
    (method, path_pattern, enabled, resource_type, action_type, description, priority, field_extractors, display_fields, prev_state_config)
SELECT v.method, v.path_pattern, true, 'CASE', v.action_type, v.description, 100,
       '[]'::jsonb, '[]'::jsonb, '{}'::jsonb
FROM (VALUES
    ('POST',   '/api/case-sets',                     'CASE_SET_CREATE',    '创建用例集'),
    ('PATCH',  '/api/case-sets/:id',                 'CASE_SET_UPDATE',    '更新用例集'),
    ('DELETE', '/api/case-sets/:id',                 'CASE_SET_DELETE',    '删除用例集'),
    ('POST',   '/api/case-sets/:id/publish',         'CASE_SET_PUBLISH',   '发布用例集'),
    ('POST',   '/api/case-sets/:id/draft/commit',    'CASE_DRAFT_COMMIT',  '提交用例变更'),
    ('POST',   '/api/case-sets/:id/unblock',         'CASE_SET_UNBLOCK',   '管理员清除互斥占用'),
    ('POST',   '/api/case-imports',                  'CASE_IMPORT_CREATE', '创建导入批次'),
    ('POST',   '/api/case-imports/:id/confirm',      'CASE_IMPORT_CONFIRM','确认导入'),
    ('POST',   '/api/case-imports/:id/revert',       'CASE_IMPORT_REVERT', '撤销导入'),
    ('POST',   '/api/case-converts/commit',          'CASE_CONVERT_COMMIT','用例转化/迁移'),
    ('POST',   '/api/case-proposals/:id/accept',     'CASE_PROPOSAL_ACCEPT','接受变更提案'),
    ('POST',   '/api/case-proposals/:id/reject',     'CASE_PROPOSAL_REJECT','拒绝变更提案')
) AS v(method, path_pattern, action_type, description)
WHERE NOT EXISTS (
    SELECT 1 FROM public.audit_rules ar
    WHERE ar.method = v.method AND ar.path_pattern = v.path_pattern
);
