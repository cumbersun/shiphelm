-- 用例管理：md 真源并入用例集（技术方案 §21，2026-10-30）。
-- 一份 md 文档 = 一个用例集：集合头记 doc_key / 方言 / 当前 md 版本号，正文按版本 append-only 存于
-- case_set_markdown_versions（content 列即真源，storage_object_id 指向可选对象存储镜像登记）。
-- 早期草案的独立文档表（case_docs / case_doc_versions，仅测试库建过）一并撤销。

begin;

drop table if exists case_doc_versions;
drop table if exists case_docs;

alter table case_sets
    add column if not exists doc_key          varchar(200),
    add column if not exists markdown_format  varchar(16),
    add column if not exists markdown_version bigint not null default 0;

-- doc_key 是推送脚本的稳定标识（含软删行，避免删后重推撞出第二个集合）。
create unique index if not exists uq_case_sets_doc_key
    on case_sets (doc_key) where doc_key is not null;

do $$
begin
    if not exists (select 1 from pg_constraint where conname = 'ck_case_sets_markdown_format') then
        alter table case_sets add constraint ck_case_sets_markdown_format
            check (markdown_format is null or markdown_format in ('case_design', 'aacw', 'seven_level'));
    end if;
end $$;

create table if not exists case_set_markdown_versions (
    id                uuid primary key default gen_random_uuid(),
    set_id            uuid not null references case_sets(id) on delete cascade,
    version           bigint not null,
    content           text not null,
    content_sha256    char(64) not null,
    case_count        integer not null default 0,
    source            varchar(16) not null default 'import',
    storage_object_id uuid references storage_objects(id),
    operator          varchar(200) not null default '',
    created_by        uuid references users(id),
    created_at        timestamptz not null default now(),
    constraint uq_case_set_markdown_versions unique (set_id, version),
    constraint ck_case_set_markdown_versions_version check (version >= 1),
    constraint ck_case_set_markdown_versions_source check (source in ('import', 'upload', 'edit', 'rollback'))
);

commit;
