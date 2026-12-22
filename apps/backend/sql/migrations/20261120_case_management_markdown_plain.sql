-- 用例管理：md 集合新增「纯文档」格式 plain（2026-11-20）。
-- 导入 / 推送的正文认不出用例格式时按纯文档保存：原文照存、版本照记、用例数 0，页面按 md 文档展示。
-- 只放宽 case_sets.markdown_format 的取值检查，可重复执行。

begin;

alter table case_sets drop constraint if exists ck_case_sets_markdown_format;
alter table case_sets add constraint ck_case_sets_markdown_format
    check (markdown_format is null or markdown_format in ('case_design', 'aacw', 'seven_level', 'plain'));

commit;
