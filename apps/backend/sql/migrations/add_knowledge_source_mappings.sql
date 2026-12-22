-- Nexus 知识源映射表 (knowledge_source_mappings)
-- 代码引用：
--   apps/backend/internal/repo/nexus_knowledge_repo.go (GORM .Table("knowledge_source_mappings"))
--   apps/backend/internal/logic/nexus_wiki_visibility.go (resolve：JOIN project_business)
--   apps/backend/internal/logic/project_logic.go (EnsureProjectNexusWiki 补建映射行)
-- 此前仓库缺少对应迁移（既无 SQL 也无 AutoMigrate），本地库无此表，
-- 导致 GET /api/nexus/wikis?type=business 报
--   relation "knowledge_source_mappings" does not exist (42P01)。
--
-- 类型说明：
--   id          uuid.NewString() 生成，UUID。
--   project_id  可空；与 project_business.project_id (uuid) JOIN，故用 UUID 避免 uuid=text 算子缺失。
--   skill_id    可空；对齐 skills.id (uuid)。project 默认映射行此列为 NULL。
--   wiki_id     Nexus 远端 wiki id，外部字符串（非本地 UUID），用 TEXT。
--   retrieval_policy / material_policy  JSONB，独立可见性把 standalone_business_ids 侧载在 retrieval_policy。

CREATE TABLE IF NOT EXISTS public.knowledge_source_mappings (
    id               UUID PRIMARY KEY,
    project_id       UUID,
    skill_id         UUID,
    wiki_id          TEXT NOT NULL DEFAULT '',
    wiki_name        TEXT NOT NULL DEFAULT '',
    retrieval_policy JSONB NOT NULL DEFAULT '{}'::jsonb,
    material_policy  JSONB NOT NULL DEFAULT '{}'::jsonb,
    enabled          BOOLEAN NOT NULL DEFAULT TRUE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- GetForTask / UpsertProjectDefault：where project_id = ? and skill_id ...
CREATE INDEX IF NOT EXISTS idx_ksm_project
    ON public.knowledge_source_mappings (project_id)
    WHERE enabled = TRUE;

-- resolve / Upsert/DeleteStandaloneWikiVisibility / DeleteWikiMappings：where wiki_id = ?
CREATE INDEX IF NOT EXISTS idx_ksm_wiki
    ON public.knowledge_source_mappings (wiki_id)
    WHERE enabled = TRUE;
