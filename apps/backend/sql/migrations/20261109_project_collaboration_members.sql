-- 每个项目的每条协作业务线一行；角色及人员保存在同一份名单中。
CREATE TABLE IF NOT EXISTS project_collaboration_businesses (
    project_id UUID NOT NULL REFERENCES projects(id),
    business_id UUID NOT NULL REFERENCES business(id),
    business_name_snapshot TEXT NOT NULL DEFAULT '',
    roles JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(roles) = 'array'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, business_id)
);

ALTER TABLE project_collaboration_businesses
    ADD COLUMN IF NOT EXISTS business_name_snapshot TEXT NOT NULL DEFAULT '';

UPDATE project_collaboration_businesses AS pcb
SET business_name_snapshot = b.name
FROM business AS b
WHERE pcb.business_id = b.id
  AND pcb.business_name_snapshot = ''
  AND b.name IS NOT NULL;
