-- 资源池角色收拢。只改仍指向被收拢角色的有效 user_roles。
-- 不删除 roles 旧行，不改 SYSTEM_ADMIN，不改项目协作名单，不改 Owner。
-- 可重复执行：第二次没有可改的源角色有效记录。
--
-- 执行步骤：
-- 1. 先核对，不改数据。源角色计数应只包含下面 9 个键；SYSTEM_ADMIN 必须是 0。
--    SELECT upper(trim(r.role_key)) AS role_key, count(*) AS active_assignments
--    FROM public.user_roles ur
--    JOIN public.roles r ON r.id = ur.role_id
--    WHERE ur.deleted_at IS NULL
--      AND upper(trim(r.role_key)) IN
--          ('ANDROID','FLUTTER','IOS','ARCH','RD','ADMIN','DBA','ASO','CONTENT','SYSTEM_ADMIN')
--    GROUP BY 1
--    ORDER BY 1;
-- 2. 确认目标角色 APP、BE、WBE、DATA、SEO 各有一条有效 roles 记录。缺失时本脚本会中止。
-- 3. 在维护窗口执行本文件：psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f apps/backend/sql/migrations/20261118_resource_pool_role_merge.sql
-- 4. 再跑第 1 步。9 个源角色的 active_assignments 应为 0。抽查原 Android 人员的最新有效角色是 APP。

BEGIN;

DO $$
DECLARE
    missing text;
BEGIN
    SELECT string_agg(needed.target_key, ', ' ORDER BY needed.target_key)
    INTO missing
    FROM (VALUES ('APP'), ('BE'), ('WBE'), ('DATA'), ('SEO')) AS needed(target_key)
    WHERE NOT EXISTS (
        SELECT 1
        FROM public.roles r
        WHERE r.deleted_at IS NULL
          AND r.status = 'ACTIVE'
          AND upper(trim(r.role_key)) = needed.target_key
    );
    IF missing IS NOT NULL THEN
        RAISE EXCEPTION 'resource pool role merge missing active target roles: %', missing;
    END IF;
END $$;

CREATE TEMP TABLE resource_pool_role_merge_map (
    source_key text PRIMARY KEY,
    target_key text NOT NULL
) ON COMMIT DROP;

INSERT INTO resource_pool_role_merge_map (source_key, target_key)
VALUES
    ('ANDROID', 'APP'),
    ('FLUTTER', 'APP'),
    ('IOS', 'APP'),
    ('ARCH', 'BE'),
    ('RD', 'BE'),
    ('ADMIN', 'WBE'),
    ('DBA', 'DATA'),
    ('ASO', 'SEO'),
    ('CONTENT', 'SEO');

CREATE TEMP TABLE resource_pool_role_merge_source ON COMMIT DROP AS
SELECT
    ur.id AS user_role_id,
    ur.user_id,
    ur.created_at,
    map.target_key,
    target_role.id AS target_role_id,
    row_number() OVER (
        PARTITION BY ur.user_id, target_role.id
        ORDER BY ur.created_at DESC NULLS LAST, ur.id DESC
    ) AS target_rank,
    EXISTS (
        SELECT 1
        FROM public.user_roles active_target
        JOIN public.roles active_role ON active_role.id = active_target.role_id
        WHERE active_target.user_id = ur.user_id
          AND active_target.deleted_at IS NULL
          AND active_target.id <> ur.id
          AND active_role.deleted_at IS NULL
          AND active_role.status = 'ACTIVE'
          AND upper(trim(active_role.role_key)) = map.target_key
    ) AS target_already_active
FROM public.user_roles ur
JOIN public.roles source_role ON source_role.id = ur.role_id
JOIN resource_pool_role_merge_map map ON map.source_key = upper(trim(source_role.role_key))
JOIN LATERAL (
    SELECT r.id
    FROM public.roles r
    WHERE r.deleted_at IS NULL
      AND r.status = 'ACTIVE'
      AND upper(trim(r.role_key)) = map.target_key
    ORDER BY r.sort_order ASC, r.created_at DESC, r.id ASC
    LIMIT 1
) target_role ON TRUE
WHERE ur.deleted_at IS NULL;

-- 已经有目标角色时，只软删源角色，避免 (user_id, role_id) 有效行冲突。
UPDATE public.user_roles ur
SET deleted_at = now(), updated_at = now()
FROM resource_pool_role_merge_source source
WHERE ur.id = source.user_role_id
  AND source.target_already_active;

-- 同一人有多条源角色指向同一个目标时，只保留最新一条。
UPDATE public.user_roles ur
SET deleted_at = now(), updated_at = now()
FROM resource_pool_role_merge_source source
WHERE ur.id = source.user_role_id
  AND NOT source.target_already_active
  AND source.target_rank > 1;

UPDATE public.user_roles ur
SET role_id = source.target_role_id, updated_at = now()
FROM resource_pool_role_merge_source source
WHERE ur.id = source.user_role_id
  AND ur.deleted_at IS NULL
  AND NOT source.target_already_active
  AND source.target_rank = 1
  AND ur.role_id IS DISTINCT FROM source.target_role_id;

COMMIT;
