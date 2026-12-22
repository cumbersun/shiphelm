-- 用例管理：md 真源集合的脑图编辑与版本管理（技术方案 §21.5，2026-10-30）。
-- 版本行记录本次结构化操作（审计/回放）；回滚也是追加版本（source=rollback）。
begin;
alter table case_set_markdown_versions add column if not exists ops_json jsonb;
commit;
