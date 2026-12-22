-- =============================================================
-- 支持多级业务线：新建关联表 + 存量数据迁移
-- 执行顺序：上线前执行此脚本，再发布新代码
-- =============================================================

-- 1. 需求-业务线关联表
CREATE TABLE requirement_business (
    requirement_id UUID NOT NULL REFERENCES requirements(id),
    business_id    UUID NOT NULL REFERENCES business(id),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (requirement_id, business_id)
);
CREATE INDEX idx_requirement_business_bid ON requirement_business(business_id);

-- 2. 项目-业务线关联表
CREATE TABLE project_business (
    project_id  UUID NOT NULL REFERENCES projects(id),
    business_id UUID NOT NULL REFERENCES business(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, business_id)
);
CREATE INDEX idx_project_business_bid ON project_business(business_id);

-- 3. 存量数据迁移：需求
INSERT INTO requirement_business (requirement_id, business_id)
SELECT id, business_id
FROM requirements
WHERE business_id IS NOT NULL
  AND deleted_at IS NULL;

-- 4. 存量数据迁移：项目
INSERT INTO project_business (project_id, business_id)
SELECT id, business_id
FROM projects
WHERE business_id IS NOT NULL
  AND deleted_at IS NULL;
