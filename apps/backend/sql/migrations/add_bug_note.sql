-- Bug 新增 note 字段（缺陷根因/修复备注）
ALTER TABLE bugs ADD COLUMN note TEXT;
