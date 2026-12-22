-- tags dictionary
-- Spec: docs/product/标签功能/技术方案.md
-- SYSTEM: space_id IS NULL, global. CUSTOM: space_id required, per-space.

CREATE TABLE IF NOT EXISTS public.tags (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id    uuid         NULL,
    name        varchar(32)  NOT NULL,
    code        varchar(64)  NULL,
    kind        varchar(16)  NOT NULL DEFAULT 'CUSTOM',
    created_by  uuid         NULL,
    updated_by  uuid         NULL,
    created_at  timestamptz  NOT NULL DEFAULT now(),
    updated_at  timestamptz  NOT NULL DEFAULT now(),
    deleted_at  timestamptz  NULL,
    CONSTRAINT tags_kind_check CHECK (kind IN ('SYSTEM', 'CUSTOM')),
    CONSTRAINT tags_space_kind_check CHECK (
        (kind = 'SYSTEM' AND space_id IS NULL) OR
        (kind = 'CUSTOM' AND space_id IS NOT NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_tags_system_name_active
    ON public.tags (name)
    WHERE deleted_at IS NULL AND kind = 'SYSTEM' AND space_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uk_tags_space_custom_name_active
    ON public.tags (space_id, name)
    WHERE deleted_at IS NULL AND kind = 'CUSTOM';

CREATE INDEX IF NOT EXISTS idx_tags_space_kind
    ON public.tags (space_id, kind)
    WHERE deleted_at IS NULL;

INSERT INTO public.tags (name, kind, code)
SELECT v.name, 'SYSTEM', v.code
FROM (
    VALUES
        ('宣发', 'promo'),
        ('seo验收', 'seo_acceptance'),
        ('风控验收', 'risk_acceptance'),
        ('安全验收', 'security_acceptance'),
        ('ts-群消息', 'ts_group_message'),
        ('ts-公告', 'ts_announcement'),
        ('ts-帮助中心文档', 'ts_help_center_doc'),
        ('ts-专项培训', 'ts_special_training'),
        ('gatepay-l0无感', 'gatepay_l0_no_impact'),
        ('gatepay-l1潜在影响', 'gatepay_l1_potential_impact'),
        ('gatepay-l2需改造', 'gatepay_l2_needs_change')
) AS v(name, code)
WHERE NOT EXISTS (
    SELECT 1 FROM public.tags t
    WHERE t.name = v.name AND t.kind = 'SYSTEM' AND t.space_id IS NULL AND t.deleted_at IS NULL
);
