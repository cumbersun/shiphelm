-- Add DATA to the canonical resource-pool role catalog.
-- This only seeds the shared role definition; it does not backfill user_roles.
INSERT INTO public.roles (role_key, name, description, status, sort_order)
VALUES ('DATA', 'DATA', '数据', 'ACTIVE', 27)
ON CONFLICT (role_key) DO UPDATE
SET name = EXCLUDED.name,
    description = EXCLUDED.description,
    status = 'ACTIVE',
    sort_order = EXCLUDED.sort_order,
    deleted_at = NULL;
