-- 业务线关联 GitLab 仓库：二级业务线，或没有二级业务线的一级业务线。
CREATE TABLE IF NOT EXISTS business_repositories (
    id uuid PRIMARY KEY,
    business_id uuid NOT NULL REFERENCES business(id),
    repo_name varchar(255) NOT NULL,
    repo_url text NOT NULL,
    dev_tags jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_by uuid NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_business_repositories_business_url_active
    ON business_repositories (business_id, repo_url)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_business_repositories_business_active
    ON business_repositories (business_id, created_at DESC)
    WHERE deleted_at IS NULL;
