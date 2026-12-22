-- users.user_key 唯一约束（与 V001 一致；若库由旧脚本建表漏约束，可安全补加）
-- 执行前请确认：select user_key, count(*) from users where deleted_at is null group by 1 having count(*) > 1; 无重复再执行

do $body$
begin
    if not exists (
        select 1
        from pg_catalog.pg_constraint c
        join pg_catalog.pg_class t on c.conrelid = t.oid
        join pg_catalog.pg_namespace n on t.relnamespace = n.oid
        where n.nspname = 'public'
          and t.relname = 'users'
          and c.conname = 'uk_users_user_key'
    ) then
        alter table public.users
            add constraint uk_users_user_key unique (user_key);
    end if;
end
$body$;
