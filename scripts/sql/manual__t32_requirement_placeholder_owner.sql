-- T37 · "无归属"占位实体准备脚本（手工执行，不进自动迁移序列）
--
-- 背景：PD 拍板批量建需求默认不填项目和业务线，但平台创建需求强制要求这两项，
-- "无项目的需求"在数据模型里不存在。于是用真实存在的占位实体顶上，
-- 再由后端把它们的展示名置空、并禁止这类需求推进流程。
--
-- ⚠️ T37 起：占位实体**按空间各建一套**，后端按 project_key 从库里解析，**不再需要任何 Nacos 配置**。
--    每个要启用该功能的空间都要跑一次本脚本（业务线是全局共用的，脚本会自动复用已有的那条）。
--
-- 数据模型（2026-08-20 连**测试库**核实；本地 docker 库与 scripts/sql 都与线上不一致，不可采信）：
--   projects.project_key  varchar(64) NOT NULL，有 uk_projects_project_key UNIQUE(project_key)
--                         —— 这是本数据模型里唯一有真实唯一性保证的字段，占位判定就锚在它上面。
--   projects.space_id     uuid 可空。**单值**，所以占位项目必须每空间一个。
--   business              只有主键，**没有 (parent_id,name) 唯一约束**，也**没有 extra 字段**。
--                         所以业务线不给独立的键，靠 project_business 从占位项目反查。
--   归属链：projects ──project_business──> business ──space_business──> spaces
--
-- 用法（space_id 从命令行传，脚本内不写死；不传或空间不存在都会报错退出，不会静默建错）：
--   psql "<连接串>" -v ON_ERROR_STOP=1 -v space_id='<目标空间UUID>' \
--     -f scripts/sql/manual__t32_requirement_placeholder_owner.sql
--
-- 幂等：重复执行不会重复创建；旧版本（无空间后缀）建的占位项目会被自动改键迁移。

-- 必须配合 -v ON_ERROR_STOP=1；psql 的 \quit 不接退出码，光靠它中止会静默返回 0。
\if :{?space_id}
\else
\echo '❌ 必须传 space_id，例如： -v space_id=''10000000-0000-0000-0000-000000000001'''
DO $guard$ BEGIN RAISE EXCEPTION 'space_id 未提供，脚本中止（用 -v space_id=... 传入）'; END $guard$;
\endif

-- 空间必须真实存在。用 \gset + \if 判，不能塞进 DO $$...$$——psql 变量替换不进 dollar-quoted 块。
SELECT EXISTS (
    SELECT 1 FROM public.spaces WHERE id = :'space_id'::uuid AND deleted_at IS NULL
) AS space_exists \gset

\if :space_exists
\else
\echo '❌ 传入的 space_id 在 spaces 表里不存在（或已删除）'
DO $guard$ BEGIN RAISE EXCEPTION '空间不存在，脚本中止'; END $guard$;
\endif

BEGIN;

-- 0) 存量迁移：T32 旧版建的占位项目 project_key 没有空间后缀，改键即可无缝衔接
--    （已有需求的 project_id 不变，仍指向同一行）。
--
--    ⚠️ 必须一并处理 space_id 为 NULL 的情况：T32 第一版脚本恰恰漏了 space_id 这一列，
--    所以线上存量的旧占位项目**大概率就是 NULL**。如果这里只迁移 space_id IS NOT NULL 的行，
--    那些行会被静默跳过、继续留在旧键上，而下面第 3 步又会新建一个带后缀的占位项目——
--    库里出现两个占位项目，挂在旧项目下的存量需求从此不被识别为占位：
--    项目名按真实项目显示成"无"，流转守卫也放行，一路能推到上线。
--
--    条件里的 (space_id IS NULL OR space_id = 传入空间) 是为了不抢别的空间的占位项目：
--    某个占位项目如果已经属于空间 B，本次为空间 A 执行时不能把它改成 A 的。
UPDATE public.projects
SET project_key = '__placeholder_no_owner__:' || :'space_id',
    space_id    = COALESCE(space_id, :'space_id'::uuid),
    updated_at  = now()
WHERE project_key = '__placeholder_no_owner__'
  AND deleted_at IS NULL
  AND (space_id IS NULL OR space_id = :'space_id'::uuid);

-- 1) 占位业务线（全局一条，各空间共用）。
--    name 用"无"只是展示兜底——后端置空走的是项目的 project_key，不看这个名字。
--    幂等键用 (name='无', parent_id IS NULL)：库里没有唯一约束，但脚本自己只认这一条，
--    已存在就复用，不会重复建。
INSERT INTO public.business (id, name, description, status, iteration_mode, created_at, updated_at)
SELECT gen_random_uuid(), '无',
       'T37 占位业务线：批量建需求未指定主导业务线时的默认归属。界面上显示为空，这类需求补全归属后才能推进流程。请勿删除。',
       'ACTIVE', 'none', now(), now()
WHERE NOT EXISTS (
    SELECT 1 FROM public.business
    WHERE name = '无' AND parent_id IS NULL AND deleted_at IS NULL
);

-- 2) 占位业务线挂到目标空间下（幂等）。
INSERT INTO public.space_business (space_id, business_id, configured_at, created_at, updated_at)
SELECT :'space_id'::uuid, b.id, now(), now(), now()
FROM public.business b
WHERE b.name = '无' AND b.parent_id IS NULL AND b.deleted_at IS NULL
  AND NOT EXISTS (
      SELECT 1 FROM public.space_business sb
      WHERE sb.space_id = :'space_id'::uuid AND sb.business_id = b.id AND sb.deleted_at IS NULL
  );

-- 3) 本空间的占位项目。project_key 带空间后缀，长度 25+36=61 ≤ varchar(64)。
--    status 必须落在 CHECK 允许的集合里（TODO/DOING/DONE/planning/in_progress/completed）。
INSERT INTO public.projects (id, project_key, name, description, status, space_id, meta, extra, created_at, updated_at)
SELECT gen_random_uuid(), '__placeholder_no_owner__:' || :'space_id', '无',
       'T37 占位项目：批量建需求未指定项目时的默认归属。界面上显示为空，这类需求补全归属后才能推进流程。请勿删除、请勿用于真实项目。',
       'planning', :'space_id'::uuid, '{}'::jsonb, '{}'::jsonb, now(), now()
WHERE NOT EXISTS (
    SELECT 1 FROM public.projects
    WHERE project_key = '__placeholder_no_owner__:' || :'space_id' AND deleted_at IS NULL
);

-- 3b) 回填：旧版建的占位项目可能 space_id 为空（T32 第一版漏了这列）。
UPDATE public.projects
SET space_id = :'space_id'::uuid, updated_at = now()
WHERE project_key = '__placeholder_no_owner__:' || :'space_id' AND deleted_at IS NULL AND space_id IS NULL;

-- 4) 占位项目关联占位业务线——后端就是靠这条关联反查业务线的，不能省。
INSERT INTO public.project_business (project_id, business_id, created_at)
SELECT p.id, b.id, now()
FROM public.projects p
CROSS JOIN public.business b
WHERE p.project_key = '__placeholder_no_owner__:' || :'space_id' AND p.deleted_at IS NULL
  AND b.name = '无' AND b.parent_id IS NULL AND b.deleted_at IS NULL
  AND NOT EXISTS (
      SELECT 1 FROM public.project_business pb
      WHERE pb.project_id = p.id AND pb.business_id = b.id
  );

COMMIT;

-- 5) 自检：space_id 与业务线关联缺任何一个，占位机制都会"建了一半"——
--    需求建得出来却在空间视图里查不到，或者后端反查不到业务线。必须当场报错。
SELECT
    p.id AS project_id,
    p.space_id IS NOT NULL AS has_space,
    EXISTS (SELECT 1 FROM public.project_business pb WHERE pb.project_id = p.id) AS has_business
FROM public.projects p
WHERE p.project_key = '__placeholder_no_owner__:' || :'space_id' AND p.deleted_at IS NULL
\gset placeholder_

\if :placeholder_has_space
\else
DO $verify$ BEGIN RAISE EXCEPTION '占位项目的 space_id 为空，占位需求会在空间视图里查不到'; END $verify$;
\endif

\if :placeholder_has_business
\else
DO $verify$ BEGIN RAISE EXCEPTION '占位项目没有挂到占位业务线上，后端反查不到业务线'; END $verify$;
\endif

\echo '✅ 本空间的占位实体已就绪。T37 起后端按 project_key 自动解析，无需任何 Nacos 配置。'
\echo '   如果 Nacos 里还留着 RequirementPlaceholder.ProjectID / BusinessID，那是 T32 的遗留配置，已不再被读取，可以删掉。'
