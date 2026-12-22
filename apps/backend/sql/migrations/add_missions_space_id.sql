BEGIN;

-- 临时任务空间隔离：missions.space_id 是列表/查询的空间锚点。
-- 存量行允许暂时为空；新建必须写入 UUID。列表 GET /api/missions 必带 spaceId。
ALTER TABLE public.missions
    ADD COLUMN IF NOT EXISTS space_id uuid;

COMMENT ON COLUMN public.missions.space_id IS
    'Owning space of the mission; list and query isolation key';

CREATE INDEX IF NOT EXISTS idx_missions_active_space
    ON public.missions (space_id, updated_at DESC)
    WHERE deleted_at IS NULL;

COMMIT;
