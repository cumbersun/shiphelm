# Views / Requirement Lifecycle / Execution Panel

## 核心职责

旧版卡片执行页和独立 Bug 执行页已删除。这里留下仍被现行页面使用的产物编辑判断和 Skill 推荐规则。

## 关键文件与入口

- `skillRecommendationModel.ts` — Skill 推荐选中态与默认 Skill 规则，工作项执行和 Skill 列表复用。
- `utils.ts` — 产物预览格式、正文是否可编辑等判断。
- `types.ts` — 历史产出项等共享类型。

上级：[`../README.md`](../README.md)
