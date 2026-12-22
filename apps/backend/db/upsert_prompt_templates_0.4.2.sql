BEGIN;

-- Prompt 模板字段是本地代理的数据合约：
--   < 0.4.2 仅支持 .SkillKey/.SkillName
--   >= 0.4.2 支持 .TaskSkills
-- 保留两个活跃版本，由后端按 gateway version 选择不高于客户端的最高版本。

-- 已经执行过早期多 Skill SQL 的环境，先把 0.4.0 恢复为旧代理可渲染的模板。
UPDATE prompt_templates
SET
  template_content = replace(
    replace(
      replace(
        template_content,
        $current_multi${{- else if .TaskSkills }}

### 任务 Skills
{{range .TaskSkills}}- skill_key：`{{.SkillKey}}`；Skill 名称：{{if .Name}}{{.Name}}{{else}}{{.SkillKey}}{{end}}
{{end}}{{- end }}$current_multi$,
        $current_single${{- else if .SkillKey }}

### 任务 Skill
- skill_key：`{{.SkillKey}}`
- Skill 名称：{{if .SkillName}}{{.SkillName}}{{else}}{{.SkillKey}}{{end}}
{{- end }}$current_single$
      ),
      $legacy_multi_spaced${{else if .TaskSkills}}
### 本次需执行 Skills
{{range .TaskSkills}}- `{{.SkillKey}}`（{{.Name}}）
{{end}}
- 如本地没有匹配 Skill，使用 `skill_download_url` 下载并读取 Skill 后执行。
{{end}}$legacy_multi_spaced$,
      $legacy_single${{else if .SkillKey}}
- 本次需执行 Skill：`{{.SkillKey}}`（{{.SkillName}}）。
- 如本地没有匹配 Skill，使用 `skill_download_url` 下载并读取 Skill 后执行。
{{end}}$legacy_single$
    ),
    $legacy_multi${{else if .TaskSkills}}
### 本次需执行 Skills
{{range .TaskSkills}}- `{{.SkillKey}}`（{{.Name}}）
{{end}}- 如本地没有匹配 Skill，使用 `skill_download_url` 下载并读取 Skill 后执行。
{{end}}$legacy_multi$,
    $legacy_single${{else if .SkillKey}}
- 本次需执行 Skill：`{{.SkillKey}}`（{{.SkillName}}）。
- 如本地没有匹配 Skill，使用 `skill_download_url` 下载并读取 Skill 后执行。
{{end}}$legacy_single$
  ),
  description = 'Codrive 平台任务执行 Prompt v0.4.0（兼容旧版单 Skill 代理）',
  updated_at = CURRENT_TIMESTAMP
WHERE version = '0.4.0' AND is_active = 1;

-- 从已恢复的 0.4.0 模板派生 0.4.2；保留各平台原有 Prompt 主体，只升级 Skill 字段合约。
INSERT INTO prompt_templates (
  id,
  platform,
  template_content,
  version,
  is_active,
  description,
  created_at,
  updated_at
)
SELECT
  gen_random_uuid()::text,
  platform,
  replace(
    replace(
      template_content,
      $current_single${{- else if .SkillKey }}

### 任务 Skill
- skill_key：`{{.SkillKey}}`
- Skill 名称：{{if .SkillName}}{{.SkillName}}{{else}}{{.SkillKey}}{{end}}
{{- end }}$current_single$,
      $current_multi${{- else if .TaskSkills }}

### 任务 Skills
{{range .TaskSkills}}- skill_key：`{{.SkillKey}}`；Skill 名称：{{if .Name}}{{.Name}}{{else}}{{.SkillKey}}{{end}}
{{end}}{{- end }}$current_multi$
    ),
    $legacy_single${{else if .SkillKey}}
- 本次需执行 Skill：`{{.SkillKey}}`（{{.SkillName}}）。
- 如本地没有匹配 Skill，使用 `skill_download_url` 下载并读取 Skill 后执行。
{{end}}$legacy_single$,
    $legacy_multi${{else if .TaskSkills}}
### 本次需执行 Skills
{{range .TaskSkills}}- `{{.SkillKey}}`（{{.Name}}）
{{end}}- 如本地没有匹配 Skill，使用 `skill_download_url` 下载并读取 Skill 后执行。
{{end}}$legacy_multi$
  ),
  '0.4.2',
  1,
  'Codrive 平台任务执行 Prompt v0.4.2（支持多选 Skill）',
  CURRENT_TIMESTAMP,
  CURRENT_TIMESTAMP
FROM prompt_templates
WHERE version = '0.4.0' AND is_active = 1
ON CONFLICT (platform, version) DO UPDATE
SET
  template_content = EXCLUDED.template_content,
  is_active = EXCLUDED.is_active,
  description = EXCLUDED.description,
  updated_at = CURRENT_TIMESTAMP;

COMMIT;
