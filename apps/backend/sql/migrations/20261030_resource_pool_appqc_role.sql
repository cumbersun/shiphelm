-- Add the shared role definition without rewriting existing user roles or Owner bindings.
INSERT INTO public.roles (role_key, name, description, status, sort_order)
VALUES ('APPQC', 'APPQC', '客户端测试 / 质量', 'ACTIVE', 13)
ON CONFLICT (role_key) DO UPDATE
SET name = EXCLUDED.name,
    description = EXCLUDED.description,
    status = 'ACTIVE',
    deleted_at = NULL;
