-- ---------------------------------------------------------------------------
-- V006: add description fields for template nodes and requirement nodes
-- ---------------------------------------------------------------------------

alter table requirement_template_nodes
    add column if not exists description text;

alter table requirement_nodes
    add column if not exists description text;

comment on column requirement_template_nodes.description is '模板卡片描述';
comment on column requirement_nodes.description is '需求实例卡片描述（来源于模板快照）';
