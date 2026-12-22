-- tags.code: optional prompt identifier, filled only when inserting SYSTEM tags by SQL.
-- Spec: docs/product/标签功能/技术方案.md

ALTER TABLE public.tags
    ADD COLUMN IF NOT EXISTS code varchar(64) NULL;

UPDATE public.tags AS t
SET code = v.code, updated_at = now()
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
WHERE t.kind = 'SYSTEM'
  AND t.deleted_at IS NULL
  AND t.space_id IS NULL
  AND lower(t.name) = v.name
  AND t.code IS NULL;
