-- OWNER 从历史全局授权迁移为空间级授权。
--
-- 历史模型没有保存 OWNER 的空间，因此只能安全迁移“恰好拥有一个空间管理员范围”
-- 的 OWNER；范围不唯一的用户保留原始数据供人工确认，但新鉴权代码不会再消费
-- resource_id IS NULL 的 OWNER 授权。
BEGIN;

DO $$
DECLARE
    item RECORD;
    scoped_group_id uuid;
BEGIN
    FOR item IN
        WITH legacy_owners AS (
            SELECT DISTINCT ugm.user_id, ugm.joined_by, ra.granted_by
            FROM role_assignments ra
            JOIN user_group_members ugm
              ON ugm.user_group_id = ra.user_group_id
             AND ugm.deleted_at IS NULL
            WHERE ra.role_type = 'OWNER'
              AND ra.resource_id IS NULL
              AND ra.deleted_at IS NULL
        ), single_space AS (
            SELECT lo.user_id,
                   (array_agg(sa.resource_id ORDER BY sa.resource_id))[1] AS space_id,
                   (array_agg(lo.joined_by) FILTER (WHERE lo.joined_by IS NOT NULL))[1] AS joined_by,
                   (array_agg(lo.granted_by) FILTER (WHERE lo.granted_by IS NOT NULL))[1] AS granted_by
            FROM legacy_owners lo
            JOIN user_group_members admin_member
              ON admin_member.user_id = lo.user_id
             AND admin_member.deleted_at IS NULL
            JOIN role_assignments sa
              ON sa.user_group_id = admin_member.user_group_id
             AND sa.role_type = 'SPACE_ADMIN'
             AND sa.resource_id IS NOT NULL
             AND sa.deleted_at IS NULL
            GROUP BY lo.user_id
            HAVING count(DISTINCT sa.resource_id) = 1
        )
        SELECT ss.user_id, ss.space_id, ss.joined_by, ss.granted_by,
               coalesce(s.name, ss.space_id::text) AS space_name
        FROM single_space ss
        JOIN spaces s ON s.id = ss.space_id AND s.deleted_at IS NULL
    LOOP
        SELECT id INTO scoped_group_id
        FROM user_groups
        WHERE group_type = 'OWNER'
          AND space_id = item.space_id
          AND deleted_at IS NULL
        ORDER BY created_at, id
        LIMIT 1;

        IF scoped_group_id IS NULL THEN
            scoped_group_id := gen_random_uuid();
            INSERT INTO user_groups (
                id, space_id, name, description, group_type,
                created_by, created_at, updated_at
            ) VALUES (
                scoped_group_id,
                item.space_id,
                item.space_name || ' Owner 角色组',
                '系统迁移的空间级 Owner 用户组',
                'OWNER',
                coalesce(item.granted_by, item.joined_by),
                now(),
                now()
            );
        END IF;

        IF NOT EXISTS (
            SELECT 1 FROM role_assignments
            WHERE role_type = 'OWNER'
              AND resource_id = item.space_id
              AND user_group_id = scoped_group_id
              AND deleted_at IS NULL
        ) THEN
            INSERT INTO role_assignments (
                id, role_type, resource_id, user_group_id,
                granted_by, granted_at, created_at, updated_at
            ) VALUES (
                gen_random_uuid(), 'OWNER', item.space_id, scoped_group_id,
                coalesce(item.granted_by, item.joined_by), now(), now(), now()
            );
        END IF;

        INSERT INTO user_group_members (
            id, user_group_id, user_id, joined_by,
            joined_at, created_at, updated_at
        ) VALUES (
            gen_random_uuid(), scoped_group_id, item.user_id,
            coalesce(item.joined_by, item.granted_by), now(), now(), now()
        )
        ON CONFLICT (user_group_id, user_id) DO UPDATE
        SET deleted_at = NULL,
            joined_by = EXCLUDED.joined_by,
            updated_at = now();

        UPDATE user_group_members ugm
        SET deleted_at = now(), updated_at = now()
        FROM role_assignments ra
        WHERE ugm.user_group_id = ra.user_group_id
          AND ugm.user_id = item.user_id
          AND ugm.user_group_id <> scoped_group_id
          AND ugm.deleted_at IS NULL
          AND ra.role_type = 'OWNER'
          AND ra.resource_id IS NULL
          AND ra.deleted_at IS NULL;
    END LOOP;
END $$;

COMMIT;
