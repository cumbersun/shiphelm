-- 需求表新增主导业务线字段，存量数据从原 business_id 初始化
ALTER TABLE requirements
    ADD COLUMN IF NOT EXISTS lead_business_id uuid REFERENCES business(id);

-- 存量数据：将原 business_id（实际为主导业务线）迁移到 lead_business_id
UPDATE requirements
SET lead_business_id = business_id::uuid
WHERE business_id IS NOT NULL AND deleted_at IS NULL;

-- 原 business_id 置空（老数据无发起业务线概念）
UPDATE requirements
SET business_id = NULL
WHERE deleted_at IS NULL;
