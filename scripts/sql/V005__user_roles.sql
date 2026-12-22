-- 用户与角色多对多（平台维度，与 requirement_participants 区分）

create table if not exists user_roles (
    id          uuid            primary key default gen_random_uuid(),
    user_id     uuid            not null references users (id),
    role_id     uuid            not null references roles (id),
    created_at  timestamptz     not null default now(),
    updated_at  timestamptz     not null default now(),
    deleted_at  timestamptz
);

comment on table user_roles is '用户与角色多对多；需求内参与见 requirement_participants';

create unique index if not exists uk_user_roles_user_role_active
    on user_roles (user_id, role_id)
    where deleted_at is null;

create index if not exists idx_user_roles_user_id_active
    on user_roles (user_id)
    where deleted_at is null;

create index if not exists idx_user_roles_role_id_active
    on user_roles (role_id)
    where deleted_at is null;
