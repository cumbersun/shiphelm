BEGIN;

-- 执行任务归属表：回答这个 requirement_tasks 属于 requirement 还是 mission。
-- 给 mission 创建本地执行任务时写入 owner_type='mission'，不往 requirement_tasks 加 mission_id。
CREATE TABLE IF NOT EXISTS public.task_owner_bindings (
    id          uuid PRIMARY KEY,
    task_id     uuid NOT NULL,
    owner_type  varchar(32) NOT NULL,
    owner_id    uuid NOT NULL,
    created_by  uuid,
    updated_by  uuid,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz,
    CONSTRAINT chk_task_owner_bindings_type CHECK (owner_type IN ('requirement', 'mission'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_task_owner_bindings_task_active
    ON public.task_owner_bindings (task_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_task_owner_bindings_owner_active
    ON public.task_owner_bindings (owner_type, owner_id, created_at DESC)
    WHERE deleted_at IS NULL;

COMMIT;
