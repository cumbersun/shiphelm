-- 修复 role taxonomy 漂移：前端 roleConfig.ts 提供的角色 ≠ V001 预置角色。
-- 现象：创建项目选 PMO/PD 时报 "role not found with roleKey: PMO"
--       （后端 project_repo.go resolveRoleKeyToID 精确匹配 roles.role_key）。
-- 本迁移把前端「项目」「需求」两个选择器引用、但库里缺失的 role_key 补齐。
-- 幂等：可重复执行（ON CONFLICT DO NOTHING）。
--
-- ⚠ 大小写：role_key 在 Postgres 中精确匹配。项目选择器发大写（如 ENGINE），
--   需求选择器里却用混合写法（Engine/WS/Admin）。两者是不同的字符串，
--   因此分别建行。根治应在前端统一大小写，此处仅为解除阻塞。

insert into roles (role_key, name, description, status, sort_order)
values
    -- 管理 / 协调
    ('PMO',     'PMO',     '项目管理办公室', 'ACTIVE', 20),
    -- 研发
    ('APP',     'APP',     '客户端开发',     'ACTIVE', 21),
    ('ANDROID', 'Android', 'Android 开发',  'ACTIVE', 22),
    ('ENGINE',  'Engine',  '引擎开发',       'ACTIVE', 23),
    ('RD',      'RD',      '研发',          'ACTIVE', 24),
    ('DEV',     'DEV',     '开发',          'ACTIVE', 25),
    -- 测试
    ('TST',     'TST',     '测试',          'ACTIVE', 26),
    -- 设计
    ('VISUAL',  'VISUAL',  '视觉设计',       'ACTIVE', 27),
    ('UXO',     'UXO',     '交互设计',       'ACTIVE', 28),
    ('DESIGN',  'DESIGN',  '设计',          'ACTIVE', 29),
    -- 运维 / 基础设施
    ('OPS',     'OPS',     '运维',          'ACTIVE', 30),
    ('INFRA',   'INFRA',   '基础架构',       'ACTIVE', 31),
    ('CD',      'CD',      '持续交付',       'ACTIVE', 32),
    ('ONCALL',  'ONCALL',  '值班',          'ACTIVE', 33),
    -- 支持 / 职能
    ('HR',      'HR',      '人力资源',       'ACTIVE', 34),
    ('TS',      'TS',      '技术支持',       'ACTIVE', 35),
    ('HRBP',    'HRBP',    'HRBP',         'ACTIVE', 36),
    ('API',     'API',     'API',          'ACTIVE', 37),
    ('BI',      'BI',      '数据分析',       'ACTIVE', 38),
    ('DBA',     'DBA',     '数据库管理',     'ACTIVE', 39),
    ('SEO',     'SEO',     'SEO',          'ACTIVE', 40),
    ('ASO',     'ASO',     'ASO',          'ACTIVE', 41),
    ('CONTENT', 'CONTENT', '内容',          'ACTIVE', 42),
    -- 需求选择器使用的混合大小写变体（与上面的大写是不同 role_key）
    ('Engine',  'Engine',  '引擎（需求侧）', 'ACTIVE', 43),
    ('WS',      'WS',      '工作站',         'ACTIVE', 44),
    ('Admin',   'Admin',   '管理员',         'ACTIVE', 45)
on conflict (role_key) do nothing;
