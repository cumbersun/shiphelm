-- 需求关联关系表：多对多自关联，保持方向（requirement_id 发起方，target_id 被关联方）
CREATE TABLE IF NOT EXISTS requirement_relations (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    requirement_id UUID         NOT NULL,
    target_id      UUID         NOT NULL,
    relation_type  TEXT[]       NOT NULL DEFAULT '{}',  -- 关系类型标签，预留扩展
    created_by     VARCHAR(255) DEFAULT '',
    created_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    deleted_at     TIMESTAMPTZ,
    CONSTRAINT uq_requirement_relations_pair UNIQUE (requirement_id, target_id)
);

-- 索引：双向查询覆盖
CREATE INDEX IF NOT EXISTS idx_req_relations_req ON requirement_relations (requirement_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_req_relations_tgt ON requirement_relations (target_id) WHERE deleted_at IS NULL;
