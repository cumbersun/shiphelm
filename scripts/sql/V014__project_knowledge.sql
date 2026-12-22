-- 知识源配置表：每个项目至多一条
CREATE TABLE project_knowledge_sources (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id     UUID NOT NULL REFERENCES projects(id),
    repo_url       TEXT NOT NULL,
    branch         VARCHAR(255) NOT NULL DEFAULT 'main',
    provider       VARCHAR(50)  NOT NULL DEFAULT 'gitlab',
    sync_status    VARCHAR(50)  NOT NULL DEFAULT 'idle',
    last_synced_at TIMESTAMPTZ,
    last_commit    VARCHAR(255),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(project_id)
);

-- 文档索引表
CREATE TABLE project_knowledge_documents (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id       UUID NOT NULL REFERENCES projects(id),
    source_id        UUID NOT NULL REFERENCES project_knowledge_sources(id),
    doc_type         VARCHAR(100) NOT NULL,
    trace_id         VARCHAR(255),
    path             TEXT NOT NULL,
    title            TEXT NOT NULL DEFAULT '',
    summary          TEXT NOT NULL DEFAULT '',
    tags_json        JSONB NOT NULL DEFAULT '[]',
    content_raw      TEXT NOT NULL DEFAULT '',
    content_rendered TEXT NOT NULL DEFAULT '',
    source_commit    VARCHAR(255),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(source_id, path)
);
CREATE INDEX idx_knowledge_docs_project_type    ON project_knowledge_documents (project_id, doc_type);
CREATE INDEX idx_knowledge_docs_project_trace   ON project_knowledge_documents (project_id, trace_id);
CREATE INDEX idx_knowledge_docs_project_updated ON project_knowledge_documents (project_id, updated_at DESC);

-- Trace 索引表
CREATE TABLE project_knowledge_traces (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  UUID NOT NULL REFERENCES projects(id),
    source_id   UUID NOT NULL REFERENCES project_knowledge_sources(id),
    trace_id    VARCHAR(255) NOT NULL,
    title       TEXT NOT NULL DEFAULT '',
    status      VARCHAR(100) NOT NULL DEFAULT '',
    roles_json  JSONB NOT NULL DEFAULT '[]',
    trace_path  TEXT NOT NULL DEFAULT '',
    state_json  JSONB NOT NULL DEFAULT '{}',
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(source_id, trace_id)
);
CREATE INDEX idx_knowledge_traces_project_status ON project_knowledge_traces (project_id, status);
