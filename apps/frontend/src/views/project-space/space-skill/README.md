# Views / Project Space / Space Skill

## 核心职责

项目空间 Skill 管理 Tab：Skill 上传、版本、可见性、批量编辑、Hub 筛选与 Markdown  frontmatter 解析。

## 关键文件与入口

- `SpaceSkillManagementTab.tsx` — 空间 Skill 管理 Tab 主入口（`ProjectSpaceSkillsPage` 嵌入）。
- `UploadSkillModal.tsx` / `EditSkillModal.tsx` / `BatchEditSkillsModal.tsx` — 上传与编辑弹窗。
- `SkillVisibilityModal.tsx` — 可见性配置。
- `CardCascader.tsx` — 卡片级联选择。
- `skillUploader.ts` / `skillUploadDrop.ts` — 上传与拖拽处理。
- `skillHubFilters.ts` / `skillCategory.ts` / `skillVersion.ts` — 筛选、分类与版本工具。
- `skillMarkdownContent.ts` / `skillFrontmatter.ts` — Markdown 解析。

## 典型业务调用链

```text
ProjectSpaceSkillsPage
  → SpaceSkillManagementTab
  → skillManagementApi / projectMaterialsApi
  → backend Skill 管理 Outer API
```

上级：[`../README.md`](../README.md)
