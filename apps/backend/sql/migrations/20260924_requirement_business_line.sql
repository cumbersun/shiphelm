CREATE TABLE IF NOT EXISTS requirement_business_line (
    requirement_id  uuid NOT NULL,
    business_id     uuid NOT NULL,
    business_type   varchar(32) NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz,
    PRIMARY KEY (requirement_id, business_id, business_type),
    CONSTRAINT chk_requirement_business_line_type
        CHECK (business_type IN ('INITIATOR', 'LEAD', 'COLLABORATION'))
);

COMMENT ON TABLE requirement_business_line IS '需求业务线按角色分行的读取镜像。requirement_business 只存协作且无类型，本表用 business_type 区分发起、主导、协作。';

CREATE UNIQUE INDEX IF NOT EXISTS uk_requirement_business_line_initiator
    ON requirement_business_line (requirement_id)
    WHERE business_type = 'INITIATOR' AND deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uk_requirement_business_line_lead
    ON requirement_business_line (requirement_id)
    WHERE business_type = 'LEAD' AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirement_business_line_bid_type
    ON requirement_business_line (business_id, business_type)
    WHERE deleted_at IS NULL;
