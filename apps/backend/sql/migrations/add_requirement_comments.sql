-- 评论/备注表
-- 需求：【7期】增加评论/备注，可以@对应同学 (V3)
-- Spec：docs/specs/FUNC-c0m7-comment-mention.spec.md

CREATE TABLE IF NOT EXISTS public.requirement_comments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    entity_type VARCHAR(32) NOT NULL DEFAULT 'requirement',
    entity_id UUID NOT NULL,
    parent_id UUID,
    content TEXT NOT NULL,
    mentioned_user_ids UUID[] NOT NULL DEFAULT '{}',
    created_by UUID NOT NULL,
    updated_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);

-- 约束：当前仅支持 requirement
ALTER TABLE public.requirement_comments
    ADD CONSTRAINT chk_entity_type CHECK (entity_type IN ('requirement'));

-- 索引
CREATE INDEX IF NOT EXISTS idx_comments_entity
    ON public.requirement_comments (entity_type, entity_id, created_at)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_comments_parent
    ON public.requirement_comments (parent_id, created_at)
    WHERE deleted_at IS NULL AND parent_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_comments_mentioned
    ON public.requirement_comments USING GIN (mentioned_user_ids);

CREATE INDEX IF NOT EXISTS idx_comments_created_by
    ON public.requirement_comments (created_by, created_at)
    WHERE deleted_at IS NULL;
