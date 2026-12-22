-- 预发环境手工执行：为指定的 8 个空间准备“无归属”占位实体。
-- 来源：manual__t32_requirement_placeholder_owner.sql。
-- 本文件无 psql 变量及元命令，全部变更在一个事务中执行，并可幂等重跑。
--
-- 目标空间：
--   e5cb0368-085e-45ea-8f34-6d715e26da8a  CEX&DEX&LDT
--   96db050c-e893-4e76-89d2-41554ed2da69  测试空间
--   0091b494-4b09-465b-a8f0-fb9ad8303490  SEC
--   0ff3ebd1-4c3f-42dd-8295-0874504b38ab  DRDT
--   760a4091-2af4-4a3f-b0df-92e7f13b9db3  TST>Lab
--   10ff0cdd-835b-44d9-9d28-b234fd0b7f35  RDER
--   e06842e7-2e0b-416b-a57a-c9ca7561006f  PRCM
--   2bd3b4a3-60cd-435d-b8c4-28296f115b0e  GTLab

BEGIN;

-- 0) 迁移 T32 旧版无空间后缀的占位项目。
-- space_id 已存在时保留原空间；为 NULL 时按给定执行顺序归入第一个空间。
UPDATE public.projects
SET project_key = '__placeholder_no_owner__:' || COALESCE(
        space_id,
        'e5cb0368-085e-45ea-8f34-6d715e26da8a'::uuid
    )::text,
    space_id = COALESCE(
        space_id,
        'e5cb0368-085e-45ea-8f34-6d715e26da8a'::uuid
    ),
    updated_at = now()
WHERE project_key = '__placeholder_no_owner__'
  AND deleted_at IS NULL
  AND (
      space_id IS NULL
      OR space_id IN (
          'e5cb0368-085e-45ea-8f34-6d715e26da8a'::uuid,
          '96db050c-e893-4e76-89d2-41554ed2da69'::uuid,
          '0091b494-4b09-465b-a8f0-fb9ad8303490'::uuid,
          '0ff3ebd1-4c3f-42dd-8295-0874504b38ab'::uuid,
          '760a4091-2af4-4a3f-b0df-92e7f13b9db3'::uuid,
          '10ff0cdd-835b-44d9-9d28-b234fd0b7f35'::uuid,
          'e06842e7-2e0b-416b-a57a-c9ca7561006f'::uuid,
          '2bd3b4a3-60cd-435d-b8c4-28296f115b0e'::uuid
      )
  );

-- 1) 全局占位业务线。
INSERT INTO public.business (
    id,
    name,
    description,
    status,
    iteration_mode,
    created_at,
    updated_at
)
SELECT
    gen_random_uuid(),
    '无',
    'T37 占位业务线：批量建需求未指定主导业务线时的默认归属。界面上显示为空，这类需求补全归属后才能推进流程。请勿删除。',
    'ACTIVE',
    'none',
    now(),
    now()
WHERE NOT EXISTS (
    SELECT 1
    FROM public.business
    WHERE name = '无'
      AND parent_id IS NULL
      AND deleted_at IS NULL
);

-- 2) 将占位业务线挂到所有目标空间。
WITH target_spaces (space_id) AS (
    VALUES
        ('e5cb0368-085e-45ea-8f34-6d715e26da8a'::uuid),
        ('96db050c-e893-4e76-89d2-41554ed2da69'::uuid),
        ('0091b494-4b09-465b-a8f0-fb9ad8303490'::uuid),
        ('0ff3ebd1-4c3f-42dd-8295-0874504b38ab'::uuid),
        ('760a4091-2af4-4a3f-b0df-92e7f13b9db3'::uuid),
        ('10ff0cdd-835b-44d9-9d28-b234fd0b7f35'::uuid),
        ('e06842e7-2e0b-416b-a57a-c9ca7561006f'::uuid),
        ('2bd3b4a3-60cd-435d-b8c4-28296f115b0e'::uuid)
)
INSERT INTO public.space_business (
    space_id,
    business_id,
    configured_at,
    created_at,
    updated_at
)
SELECT ts.space_id, b.id, now(), now(), now()
FROM target_spaces ts
INNER JOIN public.spaces s
    ON s.id = ts.space_id
   AND s.deleted_at IS NULL
CROSS JOIN public.business b
WHERE b.name = '无'
  AND b.parent_id IS NULL
  AND b.deleted_at IS NULL
  AND NOT EXISTS (
      SELECT 1
      FROM public.space_business sb
      WHERE sb.space_id = ts.space_id
        AND sb.business_id = b.id
        AND sb.deleted_at IS NULL
  );

-- 3) 为所有目标空间创建占位项目。
WITH target_spaces (space_id) AS (
    VALUES
        ('e5cb0368-085e-45ea-8f34-6d715e26da8a'::uuid),
        ('96db050c-e893-4e76-89d2-41554ed2da69'::uuid),
        ('0091b494-4b09-465b-a8f0-fb9ad8303490'::uuid),
        ('0ff3ebd1-4c3f-42dd-8295-0874504b38ab'::uuid),
        ('760a4091-2af4-4a3f-b0df-92e7f13b9db3'::uuid),
        ('10ff0cdd-835b-44d9-9d28-b234fd0b7f35'::uuid),
        ('e06842e7-2e0b-416b-a57a-c9ca7561006f'::uuid),
        ('2bd3b4a3-60cd-435d-b8c4-28296f115b0e'::uuid)
)
INSERT INTO public.projects (
    id,
    project_key,
    name,
    description,
    status,
    space_id,
    meta,
    extra,
    created_at,
    updated_at
)
SELECT
    gen_random_uuid(),
    '__placeholder_no_owner__:' || ts.space_id::text,
    '无',
    'T37 占位项目：批量建需求未指定项目时的默认归属。界面上显示为空，这类需求补全归属后才能推进流程。请勿删除、请勿用于真实项目。',
    'planning',
    ts.space_id,
    '{}'::jsonb,
    '{}'::jsonb,
    now(),
    now()
FROM target_spaces ts
INNER JOIN public.spaces s
    ON s.id = ts.space_id
   AND s.deleted_at IS NULL
WHERE NOT EXISTS (
    SELECT 1
    FROM public.projects p
    WHERE p.project_key = '__placeholder_no_owner__:' || ts.space_id::text
      AND p.deleted_at IS NULL
);

-- 3b) 回填旧版占位项目缺失的 space_id。
WITH target_spaces (space_id) AS (
    VALUES
        ('e5cb0368-085e-45ea-8f34-6d715e26da8a'::uuid),
        ('96db050c-e893-4e76-89d2-41554ed2da69'::uuid),
        ('0091b494-4b09-465b-a8f0-fb9ad8303490'::uuid),
        ('0ff3ebd1-4c3f-42dd-8295-0874504b38ab'::uuid),
        ('760a4091-2af4-4a3f-b0df-92e7f13b9db3'::uuid),
        ('10ff0cdd-835b-44d9-9d28-b234fd0b7f35'::uuid),
        ('e06842e7-2e0b-416b-a57a-c9ca7561006f'::uuid),
        ('2bd3b4a3-60cd-435d-b8c4-28296f115b0e'::uuid)
)
UPDATE public.projects p
SET space_id = ts.space_id,
    updated_at = now()
FROM target_spaces ts
WHERE p.project_key = '__placeholder_no_owner__:' || ts.space_id::text
  AND p.deleted_at IS NULL
  AND p.space_id IS NULL;

-- 4) 将每个占位项目关联到全局占位业务线。
WITH target_spaces (space_id) AS (
    VALUES
        ('e5cb0368-085e-45ea-8f34-6d715e26da8a'::uuid),
        ('96db050c-e893-4e76-89d2-41554ed2da69'::uuid),
        ('0091b494-4b09-465b-a8f0-fb9ad8303490'::uuid),
        ('0ff3ebd1-4c3f-42dd-8295-0874504b38ab'::uuid),
        ('760a4091-2af4-4a3f-b0df-92e7f13b9db3'::uuid),
        ('10ff0cdd-835b-44d9-9d28-b234fd0b7f35'::uuid),
        ('e06842e7-2e0b-416b-a57a-c9ca7561006f'::uuid),
        ('2bd3b4a3-60cd-435d-b8c4-28296f115b0e'::uuid)
)
INSERT INTO public.project_business (
    project_id,
    business_id,
    created_at
)
SELECT p.id, b.id, now()
FROM target_spaces ts
INNER JOIN public.projects p
    ON p.project_key = '__placeholder_no_owner__:' || ts.space_id::text
   AND p.deleted_at IS NULL
CROSS JOIN public.business b
WHERE b.name = '无'
  AND b.parent_id IS NULL
  AND b.deleted_at IS NULL
  AND NOT EXISTS (
      SELECT 1
      FROM public.project_business pb
      WHERE pb.project_id = p.id
        AND pb.business_id = b.id
  );

COMMIT;
