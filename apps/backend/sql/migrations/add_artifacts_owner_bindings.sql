BEGIN;

-- 物料归属表：人工上传的 mission 文档走这里。
-- 不含 task_id。Agent 产物仍通过 task_artifacts.task_id + task_owner_bindings 间接归属。
CREATE TABLE IF NOT EXISTS public.artifacts_owner_bindings (
    id           uuid PRIMARY KEY,
    artifact_id  uuid NOT NULL,
    owner_type   varchar(32) NOT NULL,
    owner_id     uuid NOT NULL,
    created_by   uuid,
    updated_by   uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    deleted_at   timestamptz,
    CONSTRAINT chk_artifacts_owner_bindings_type
        CHECK (owner_type IN ('mission'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_artifacts_owner_bindings_artifact_active
    ON public.artifacts_owner_bindings (artifact_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_artifacts_owner_bindings_owner_active
    ON public.artifacts_owner_bindings (owner_type, owner_id, created_at DESC)
    WHERE deleted_at IS NULL;

COMMIT;
