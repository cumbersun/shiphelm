-- 用例管理：md 真源集合的脑图编辑草稿（技术方案 §21.5，2026-10-30）。
-- 草稿 = 未保存的 ops 队列（按人），不进版本链；保存/全文替换时删掉本人草稿；基于旧版本的草稿读取时丢弃。
begin;
create table if not exists case_set_markdown_drafts (
    id           uuid primary key default gen_random_uuid(),
    set_id       uuid not null references case_sets(id) on delete cascade,
    user_id      uuid not null references users(id) on delete cascade,
    base_version bigint not null,
    ops          jsonb not null default '[]'::jsonb,
    temp_kinds   jsonb not null default '[]'::jsonb,
    created_at   timestamptz not null default now(),
    updated_at   timestamptz not null default now(),
    constraint uq_case_set_markdown_drafts unique (set_id, user_id)
);
commit;
