BEGIN;

-- 0.4.1 是旧版本地代理使用的单 Skill Prompt 合约。
-- 从 0.4.0 保留各平台 Prompt 主体，并兼容修复曾被错误覆盖为 .TaskSkills 的存量数据。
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
  '0.4.1',
  1,
  'Codrive 平台任务执行 Prompt v0.4.1（兼容旧版单 Skill 代理）',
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
