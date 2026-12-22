-- requirement ↔ tag bindings
-- Spec: docs/product/标签功能/技术方案.md

CREATE TABLE IF NOT EXISTS public.requirement_tags (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    requirement_id  uuid         NOT NULL,
    tag_id          uuid         NOT NULL,
    created_by      uuid         NULL,
    created_at      timestamptz  NOT NULL DEFAULT now(),
    deleted_at      timestamptz  NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_requirement_tags_active
    ON public.requirement_tags (requirement_id, tag_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirement_tags_tag
    ON public.requirement_tags (tag_id)
    WHERE deleted_at IS NULL;
