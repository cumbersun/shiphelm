-- Compensate missing PMO role required by frontend roleConfig.ts.
-- Frontend treats PM as PMO identity, but DB roles table has no PMO role_key,
-- causing project/member creation with roleKey=PMO to fail with 400.
INSERT INTO public.roles (id, role_key, name, description, status, sort_order, created_at, updated_at, extra)
VALUES (
    gen_random_uuid(),
    'PMO',
    'PMO',
    '项目经理',
    'ACTIVE',
    1,
    now(),
    now(),
    '{}'::jsonb
)
ON CONFLICT (role_key) DO NOTHING;
