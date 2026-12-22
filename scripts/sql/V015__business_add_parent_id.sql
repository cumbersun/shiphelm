-- V015: business 表新增 parent_id 列以支持二级业务线
-- Spec: docs/specs/FEAT-b7c1-sub-business-lines.spec.md
-- Trace: 1b2e992a-c026-47ea-92dc-5c58eef9475c

BEGIN;

-- 1) 新增 parent_id 列（自引用，外键 business.id）
ALTER TABLE business
    ADD COLUMN IF NOT EXISTS parent_id uuid REFERENCES business (id);

COMMENT ON COLUMN business.parent_id IS '父级业务线 ID；NULL 表示一级业务线，非 NULL 指向某条一级业务线（最多两级）';

-- 2) 新增 parent_id 索引（按父级查询子级，partial index 节省空间）
CREATE INDEX IF NOT EXISTS idx_business_parent_id
    ON business USING btree (parent_id)
    WHERE deleted_at IS NULL;

-- 3) 重做 name 唯一性约束
--    现有 business_name_key 是全局 unique，会阻止"不同父级下的同名子业务线"，
--    必须替换为分层 partial unique
ALTER TABLE business DROP CONSTRAINT IF EXISTS business_name_key;

-- 一级业务线：name 在所有一级中唯一（保持原行为）
CREATE UNIQUE INDEX IF NOT EXISTS uq_business_parent_name
    ON business (name)
    WHERE parent_id IS NULL AND deleted_at IS NULL;

-- 二级业务线：同一 parent_id 下 name 唯一
CREATE UNIQUE INDEX IF NOT EXISTS uq_business_child_name
    ON business (parent_id, name)
    WHERE parent_id IS NOT NULL AND deleted_at IS NULL;

-- 4) 触发器约束：禁止三级嵌套
--    PG CHECK 不支持子查询，用 BEFORE INSERT/UPDATE 触发器实现
--    即：parent_id 指向的记录其 parent_id 必须为 NULL
CREATE OR REPLACE FUNCTION fn_business_check_max_two_levels()
    RETURNS TRIGGER AS
$$
BEGIN
    IF NEW.parent_id IS NOT NULL THEN
        IF (SELECT parent_id FROM business WHERE id = NEW.parent_id AND deleted_at IS NULL) IS NOT NULL THEN
            RAISE EXCEPTION 'nested sub-business not allowed: parent % is itself a sub-business', NEW.parent_id
                USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.parent_id = NEW.id THEN
            RAISE EXCEPTION 'business cannot reference itself as parent'
                USING ERRCODE = 'check_violation';
        END IF;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_business_check_max_two_levels ON business;
CREATE TRIGGER trg_business_check_max_two_levels
    BEFORE INSERT OR UPDATE OF parent_id ON business
    FOR EACH ROW
EXECUTE FUNCTION fn_business_check_max_two_levels();

COMMIT;
