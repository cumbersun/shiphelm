-- 部分环境若手工建表或未跑 V005，可能缺少「激活绑定」唯一约束。
-- 与 V005 中定义一致，幂等可重复执行。

create unique index if not exists uk_user_roles_user_role_active
    on user_roles (user_id, role_id)
    where deleted_at is null;
