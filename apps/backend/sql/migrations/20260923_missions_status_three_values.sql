BEGIN;

-- 临时任务状态仅保留 pending / in_progress / completed。待完成是看板计算列，不入库。
UPDATE public.missions
SET status = 'pending',
    updated_at = now()
WHERE status = 'canceled'
  AND deleted_at IS NULL;

ALTER TABLE public.missions
    DROP CONSTRAINT IF EXISTS chk_missions_status;

ALTER TABLE public.missions
    ADD CONSTRAINT chk_missions_status
        CHECK (status IN ('pending', 'in_progress', 'completed'));

COMMIT;
