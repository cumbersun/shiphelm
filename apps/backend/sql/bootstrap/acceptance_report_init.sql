-- REQ-5210：验收报告 / Checklist 模板功能的全量初始化脚本。
--
-- 使用前提：public.users、public.requirements、public.work_items、
-- public.task_artifacts、public.bugs 已存在，且执行账号可创建 pgcrypto 扩展。
-- 本文件用于尚未初始化本功能的环境；已上线环境请按 sql/migrations/ 下的增量迁移执行。
-- 脚本可重复执行，不会覆盖已有模板或报告数据。

CREATE EXTENSION IF NOT EXISTS pgcrypto;

BEGIN;

CREATE TABLE IF NOT EXISTS public.acceptance_checklist_templates (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    version INTEGER NOT NULL,
    content JSONB NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'DRAFT',
    published_at TIMESTAMPTZ,
    published_by UUID REFERENCES public.users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID REFERENCES public.users(id),
    updated_by UUID REFERENCES public.users(id),
    CONSTRAINT acceptance_checklist_templates_version_key UNIQUE (version),
    CONSTRAINT acceptance_checklist_templates_status_check
        CHECK (status IN ('DRAFT', 'PUBLISHED', 'RETIRED')),
    CONSTRAINT acceptance_checklist_templates_content_check
        CHECK (jsonb_typeof(content) = 'object')
);

-- 同一时刻只允许一个新报告使用已发布版本；历史版本保留为 RETIRED。
CREATE UNIQUE INDEX IF NOT EXISTS ux_acceptance_checklist_templates_one_published
    ON public.acceptance_checklist_templates (status)
    WHERE status = 'PUBLISHED';

CREATE TABLE IF NOT EXISTS public.work_item_acceptance_reports (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    work_item_id UUID NOT NULL REFERENCES public.work_items(id),
    requirement_id UUID NOT NULL REFERENCES public.requirements(id),
    environment VARCHAR(16) NOT NULL,
    -- 当前草稿；任务未完成时展示并允许继续编辑。
    content JSONB NOT NULL DEFAULT '{}'::jsonb,
    checklist_template_version INTEGER NOT NULL
        REFERENCES public.acceptance_checklist_templates(version),
    -- 最近一次提交的不可变展示快照；任务完成后只展示此字段。
    last_submitted_content JSONB,
    -- 首次初始化时的上游来源，不作为后续自动同步依据。
    source_work_item_id UUID REFERENCES public.work_items(id),
    source_report_version INTEGER,
    initialized_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    report_artifact_id UUID REFERENCES public.task_artifacts(id),
    -- 乐观锁版本；每次保存或提交均递增，不会自动完成 work_item。
    version INTEGER NOT NULL DEFAULT 1,
    last_submitted_at TIMESTAMPTZ,
    last_submitted_by UUID REFERENCES public.users(id),
    submission_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID REFERENCES public.users(id),
    updated_by UUID REFERENCES public.users(id),
    CONSTRAINT work_item_acceptance_reports_work_item_key UNIQUE (work_item_id),
    CONSTRAINT work_item_acceptance_reports_environment_check
        CHECK (environment IN ('test', 'pre_release', 'production')),
    CONSTRAINT work_item_acceptance_reports_content_check
        CHECK (jsonb_typeof(content) = 'object'),
    CONSTRAINT work_item_acceptance_reports_last_submitted_content_check
        CHECK (last_submitted_content IS NULL OR jsonb_typeof(last_submitted_content) = 'object'),
    CONSTRAINT work_item_acceptance_reports_version_check CHECK (version > 0),
    CONSTRAINT work_item_acceptance_reports_submission_count_check CHECK (submission_count >= 0),
    CONSTRAINT work_item_acceptance_reports_source_check CHECK (
        (environment = 'test' AND source_work_item_id IS NULL AND source_report_version IS NULL)
        OR (
            environment IN ('pre_release', 'production')
            AND (
                (source_work_item_id IS NULL AND source_report_version IS NULL)
                OR (source_work_item_id IS NOT NULL AND source_report_version IS NOT NULL)
            )
        )
    )
);

CREATE INDEX IF NOT EXISTS idx_work_item_acceptance_reports_requirement_environment
    ON public.work_item_acceptance_reports (requirement_id, environment, updated_at DESC);

CREATE INDEX IF NOT EXISTS idx_work_item_acceptance_reports_source_work_item
    ON public.work_item_acceptance_reports (source_work_item_id)
    WHERE source_work_item_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.work_item_acceptance_report_bugs (
    report_id UUID NOT NULL REFERENCES public.work_item_acceptance_reports(id),
    bug_id UUID NOT NULL REFERENCES public.bugs(id),
    sort_order INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID REFERENCES public.users(id),
    PRIMARY KEY (report_id, bug_id),
    CONSTRAINT work_item_acceptance_report_bugs_sort_order_check CHECK (sort_order > 0)
);

CREATE INDEX IF NOT EXISTS idx_work_item_acceptance_report_bugs_bug
    ON public.work_item_acceptance_report_bugs (bug_id, report_id);

-- 首个已发布 Checklist 模板。新建报告会深拷贝它，后续模板调整不会修改已有报告。
INSERT INTO public.acceptance_checklist_templates (version, content, status, published_at)
VALUES (
    1,
    $$
    {
      "schemaVersion": 1,
      "groups": [
        {
          "id": "flow-and-status",
          "title": "流程和状态",
          "items": [
            {"id": "flow-entry", "text": "入口展示与进入条件符合需求；点击后进入指定页面；无权限用户不可绕过限制。", "sortOrder": 1},
            {"id": "flow-branch", "text": "核心流程及关键分支可完整完成；步骤、跳转与分支规则正确；无断点。", "sortOrder": 2},
            {"id": "flow-state", "text": "页面信息、可执行操作与状态与当前用户及业务条件一致；状态变更后页面与数据同步更新。", "sortOrder": 3},
            {"id": "flow-feedback", "text": "操作反馈与最终结果正确；返回、刷新或重复操作不产生错误态或重复结果。", "sortOrder": 4},
            {"id": "flow-compatibility", "text": "新旧版本、移动端浏览器与 App 的兼容处理妥当。", "sortOrder": 5}
          ]
        },
        {
          "id": "page-presentation",
          "title": "页面展现",
          "items": [
            {"id": "page-layout", "text": "页面布局、信息层级与视觉风格与设计稿一致；核心信息与主操作清晰完整。", "sortOrder": 1},
            {"id": "page-visual", "text": "图标、图片等视觉元素展示正确、清晰、风格统一；Light / Dark 模式下无展示异常。", "sortOrder": 2},
            {"id": "page-boundary", "text": "长文案、极端数据与目标分辨率下无错位、重叠、遮挡或非预期截断；省略与展开方式符合规范。", "sortOrder": 3}
          ]
        },
        {
          "id": "copywriting",
          "title": "文案",
          "items": [
            {"id": "copy-accuracy", "text": "文案准确、清晰，无遗漏或歧义。", "sortOrder": 1},
            {"id": "copy-format", "text": "业务术语一致；日期、时间、金额、数量、币种与单位格式符合规范。", "sortOrder": 2}
          ]
        },
        {
          "id": "i18n",
          "title": "多语言",
          "items": [
            {"id": "i18n-display", "text": "各语言翻译与展示正确，无漏译/错译、溢出或中英混排；阿拉伯语遵循从右到左展示规则。", "sortOrder": 1}
          ]
        },
        {
          "id": "data-and-display",
          "title": "数据与展示",
          "items": [
            {"id": "data-calculation", "text": "数据计算公式与结果正确。", "sortOrder": 1},
            {"id": "data-precision", "text": "精度与截断方式正确并符合规范。", "sortOrder": 2},
            {"id": "data-empty", "text": "空数据、缺失数据与极端数据的展示、提示与默认态符合规范。", "sortOrder": 3}
          ]
        }
      ]
    }
    $$::jsonb,
    'PUBLISHED',
    now()
)
ON CONFLICT (version) DO NOTHING;

COMMIT;
