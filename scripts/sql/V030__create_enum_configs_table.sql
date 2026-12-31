-- ShipHelm v1 公开候选：枚举配置表
-- 创建 enum_configs 表，用于存储各模块的枚举值配置（如 BUG 类型、严重程度、所属端等）
-- 该表被多个业务模块引用，必须在引用之前创建。
--
-- 执行方式：
--   psql "<连接串>" -v ON_ERROR_STOP=1 -f 本文件

CREATE TABLE IF NOT EXISTS public.enum_configs (
    entity_type    varchar(64)     not null,
    field_key      varchar(64)     not null,
    item_key       varchar(64)     not null,
    cn_value       varchar(128)    not null,
    en_value       varchar(128)    not null,
    sort_order     integer         not null default 0,
    active         boolean         not null default true,
    is_default     boolean         not null default false,
    created_at     timestamptz     not null default now(),
    updated_at     timestamptz     not null default now(),
    created_by     uuid            references users (id),
    updated_by     uuid            references users (id),
    deleted_at     timestamptz,
    constraint uk_enum_configs unique (entity_type, field_key, item_key, active)
);

comment on table public.enum_configs is '枚举配置表，存储各业务模块的枚举值配置';

comment on column public.enum_configs.entity_type is '实体类型，如 bug/requirement/task';
comment on column public.enum_configs.field_key is '字段键，如 severity/bugType/clientType';
comment on column public.enum_configs.item_key is '项目键，如 functional/fe/major';
comment on column public.enum_configs.cn_value is '中文显示值';
comment on column public.enum_configs.en_value is '英文显示值';
comment on column public.enum_configs.sort_order is '排序权重，数值越小越靠前';
comment on column public.enum_configs.active is '是否启用，false 表示逻辑删除';
comment on column public.enum_configs.is_default is '是否为默认值，推不出值时兜底使用';

create index idx_enum_configs_entity_field on public.enum_configs (entity_type, field_key, active);
create index idx_enum_configs_item_key on public.enum_configs (item_key);

-- 插入 BUG 相关枚举初始数据
insert into public.enum_configs (entity_type, field_key, item_key, cn_value, en_value, sort_order, active, is_default)
values
    -- severity
    ('bug', 'severity', 'blocker', '致命', 'Blocker', 1, true, false),
    ('bug', 'severity', 'critical', '严重', 'Critical', 2, true, false),
    ('bug', 'severity', 'major', '主要', 'Major', 3, true, true),
    ('bug', 'severity', 'minor', '次要', 'Minor', 4, true, false),
    ('bug', 'severity', 'trivial', '轻微', 'Trivial', 5, true, false),
    -- bugType
    ('bug', 'bugType', 'functional', '功能缺陷', 'Functional', 1, true, true),
    ('bug', 'bugType', 'performance', '性能缺陷', 'Performance', 2, true, false),
    ('bug', 'bugType', 'ui', '界面缺陷', 'UI', 3, true, false),
    ('bug', 'bugType', 'compatibility', '兼容性缺陷', 'Compatibility', 4, true, false),
    -- clientType
    ('bug', 'clientType', 'web', 'Web 端', 'Web', 1, true, false),
    ('bug', 'clientType', 'fe', '前端', 'FE', 2, true, true),
    ('bug', 'clientType', 'mobile', '移动端', 'Mobile', 3, true, false),
    -- discoveryMethod
    ('bug', 'discoveryMethod', 'qc_test', 'QC 测试', 'QC Test', 1, true, true),
    ('bug', 'discoveryMethod', 'user_report', '用户反馈', 'User Report', 2, true, false),
    ('bug', 'discoveryMethod', 'auto_monitor', '自动监控', 'Auto Monitor', 3, true, false),
    -- discoveryPhase
    ('bug', 'discoveryPhase', 'test', '测试', 'Test', 1, true, true),
    ('bug', 'discoveryPhase', 'production', '生产', 'Production', 2, true, false),
    ('bug', 'discoveryPhase', 'development', '开发', 'Development', 3, true, false),
    -- autoSource
    ('bug', 'autoSource', 'abee_batch_import', 'Abee 批量导入', 'Abee Batch Import', 1, true, false),
    -- resolveResult
    ('bug', 'resolveResult', 'fixed', '已修复', 'Fixed', 1, true, false),
    ('bug', 'resolveResult', 'won''t_fix', '不会修复', 'Won''t Fix', 2, true, false),
    ('bug', 'resolveResult', 'duplicate', '重复', 'Duplicate', 3, true, false),
    -- notMissedTestReason
    ('bug', 'notMissedTestReason', 'requirement_change', '需求变更', 'Requirement Change', 1, true, false),
    ('bug', 'notMissedTestReason', 'env_issue', '环境问题', 'Environment Issue', 2, true, false);
