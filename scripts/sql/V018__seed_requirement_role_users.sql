-- 需求管理：各角色初始化用户 + 平台角色绑定
-- 幂等：可重复执行（ON CONFLICT DO NOTHING）。
-- 角色（roles）已在 V001__init_schema.sql 预置：PM/PD/UI/FE/WBE/BE/QC/AI/SEC/RC。
-- 本系统为 SSO 鉴权，users 表无密码字段；user_key 即 SSO 身份标识。

-- ---------------------------------------------------------------------------
-- 1. 各角色初始化用户
--    user_key 作为 SSO 登录身份（Auth-Username 头），username 为展示名。
-- ---------------------------------------------------------------------------
insert into users (user_key, username, department, status)
values
    ('pm',  '项目经理-PM',   '项目管理', 'ACTIVE'),
    ('pd',  '产品设计-PD',   '产品',     'ACTIVE'),
    ('ui',  'UI设计-UI',     '设计',     'ACTIVE'),
    ('fe',  '前端开发-FE',   '研发',     'ACTIVE'),
    ('wbe', 'Web后端-WBE',   '研发',     'ACTIVE'),
    ('be',  '后端开发-BE',   '研发',     'ACTIVE'),
    ('qc',  '测试-QC',       '质量',     'ACTIVE'),
    ('ai',  'AI工程-AI',     '研发',     'ACTIVE'),
    ('sec', '安全-SEC',      '安全',     'ACTIVE'),
    ('rc',  '发布协调-RC',   '运维',     'ACTIVE')
on conflict (user_key) do nothing;

-- ---------------------------------------------------------------------------
-- 2. 用户 ↔ 平台角色绑定（user_key 与 role_key 同名，一一对应）
--    partial unique index uk_user_roles_user_role_active 要求带 WHERE 谓词。
-- ---------------------------------------------------------------------------
insert into user_roles (user_id, role_id)
select u.id, r.id
from users u
join roles r on r.role_key = upper(u.user_key)
where u.user_key in ('pm','pd','ui','fe','wbe','be','qc','ai','sec','rc')
  and u.deleted_at is null
  and r.deleted_at is null
on conflict (user_id, role_id) where deleted_at is null do nothing;
